const corsHeaders = {
  "access-control-allow-origin": "*",
  "access-control-allow-methods": "GET,POST,OPTIONS",
  "access-control-allow-headers": "Authorization,Content-Type",
  "access-control-max-age": "86400"
};

const services = [
  { id: "containers", name: "CheeseX Containers", description: "Docker-based container workloads across enrolled provider nodes.", resources: ["cpu", "memory", "network"], stage: "foundation" },
  { id: "compute", name: "CheeseX Compute", description: "CPU and memory capacity allocation for server workloads.", resources: ["cpu", "memory"], stage: "foundation" },
  { id: "storage", name: "CheeseX Storage", description: "Distributed persistent storage with replication policies.", resources: ["disk", "network"], stage: "planned" },
  { id: "databases", name: "CheeseX Database", description: "Managed database services placed near compute workloads.", resources: ["cpu", "memory", "disk"], stage: "planned" },
  { id: "hosting", name: "CheeseX Hosting", description: "Web applications and websites on the distributed node network.", resources: ["cpu", "memory", "disk", "network"], stage: "planned" },
  { id: "networks", name: "CheeseX Networks", description: "Private service networks and secure service-to-service connectivity.", resources: ["network"], stage: "planned" },
  { id: "clusters", name: "CheeseX Clusters", description: "Multi-node distributed applications and resilient services.", resources: ["cpu", "memory", "network"], stage: "planned" }
];

function json(data, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { ...corsHeaders, "content-type": "application/json; charset=utf-8", "cache-control": "no-store" }
  });
}

function bearer(request) {
  const value = request.headers.get("authorization") || "";
  return value.startsWith("Bearer ") ? value.slice(7).trim() : "";
}

async function sha256(value) {
  const bytes = new TextEncoder().encode(value);
  const digest = await crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(digest)).map((b) => b.toString(16).padStart(2, "0")).join("");
}

function constantTimeEqual(left, right) {
  if (left.length !== right.length) return false;
  let difference = 0;
  for (let i = 0; i < left.length; i++) difference |= left.charCodeAt(i) ^ right.charCodeAt(i);
  return difference === 0;
}

function randomToken(bytes = 32) {
  const data = new Uint8Array(bytes);
  crypto.getRandomValues(data);
  return Array.from(data).map((b) => b.toString(16).padStart(2, "0")).join("");
}

function validCapacity(input) {
  return input && Number.isInteger(input.cpu_total) && Number.isInteger(input.cpu_available) &&
    input.cpu_total > 0 && input.cpu_available > 0 && input.cpu_available <= input.cpu_total &&
    Number.isInteger(input.memory_total_mb) && Number.isInteger(input.memory_available_mb) &&
    input.memory_total_mb > 0 && input.memory_available_mb > 0 &&
    input.memory_available_mb <= input.memory_total_mb;
}

async function readJSON(request) {
  const length = Number(request.headers.get("content-length") || "0");
  if (length > 16384) throw new Error("request body too large");
  return await request.json();
}

async function listProviders(env) {
  const result = await env.DB.prepare(
    "SELECT id, name, platform, cpu_total, cpu_available, memory_total_mb, memory_available_mb, created_at, updated_at FROM providers ORDER BY created_at ASC"
  ).all();
  const now = Date.now();
  return (result.results || []).map((p) => {
    const updated = Date.parse(p.updated_at);
    const online = Number.isFinite(updated) && now - updated <= 90000;
    return { ...p, online, state: online ? "online" : "offline", enrolled: true };
  });
}

async function api(request, env, url) {
  const path = url.pathname;
  if (request.method === "GET" && path === "/health") {
    return json({ status: "ok", service: "cheesex-control-plane", storage: "d1", timestamp: new Date().toISOString() });
  }
  if (request.method === "GET" && path === "/v1/platform/services") {
    return json({ services });
  }
  if (request.method === "GET" && path === "/v1/node/capacity") {
    const providers = await listProviders(env);
    return json({
      role: "control-plane",
      message: "This endpoint reports control-plane status. Provider capacity is reported by enrolled CheeseX Nodes.",
      providers_total: providers.length,
      providers_online: providers.filter((p) => p.online).length
    });
  }
  if (request.method === "GET" && path === "/v1/providers") {
    const providers = await listProviders(env);
    return json({ providers });
  }
  if (request.method === "POST" && path === "/v1/providers/enroll") {
    if (!env.ENROLLMENT_TOKEN) return json({ error: "provider enrollment is disabled; configure the ENROLLMENT_TOKEN Worker secret" }, 503);
    const supplied = bearer(request);
    if (!supplied || !constantTimeEqual(await sha256(supplied), await sha256(env.ENROLLMENT_TOKEN))) {
      return json({ error: "invalid enrollment credentials" }, 401);
    }
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid JSON payload" }, 400); }
    const name = typeof input.name === "string" ? input.name.trim().slice(0, 80) : "";
    const platform = ["linux", "windows", "darwin", "android"].includes(input.platform) ? input.platform : "unknown";
    if (!name || !validCapacity(input)) return json({ error: "provider name and valid positive CPU/memory capacity are required" }, 422);
    const id = crypto.randomUUID();
    const token = randomToken(32);
    const now = new Date().toISOString();
    await env.DB.prepare(
      "INSERT INTO providers (id, name, platform, token_hash, cpu_total, cpu_available, memory_total_mb, memory_available_mb, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"
    ).bind(id, name, ["linux", "windows", "darwin", "android"].includes(input.platform) ? input.platform : "unknown", await sha256(token), input.cpu_total, input.cpu_available, input.memory_total_mb, input.memory_available_mb, now, now).run();
    return json({ provider: { id, name, platform, online: true, state: "online", enrolled: true, cpu_total: input.cpu_total, cpu_available: input.cpu_available, memory_total_mb: input.memory_total_mb, memory_available_mb: input.memory_available_mb, created_at: now, updated_at: now }, provider_token: token }, 201);
  }
  const heartbeatMatch = path.match(/^\/v1\/providers\/([0-9a-f-]+)\/heartbeat$/i);
  if (request.method === "POST" && heartbeatMatch) {
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid JSON payload" }, 400); }
    if (!validCapacity(input)) return json({ error: "invalid provider capacity" }, 422);
    const id = heartbeatMatch[1];
    const tokenHash = await sha256(bearer(request));
    const now = new Date().toISOString();
    const updated = await env.DB.prepare(
      "UPDATE providers SET cpu_total = ?, cpu_available = ?, memory_total_mb = ?, memory_available_mb = ?, platform = ?, updated_at = ? WHERE id = ? AND token_hash = ?"
    ).bind(input.cpu_total, input.cpu_available, input.memory_total_mb, input.memory_available_mb, ["linux", "windows", "darwin", "android"].includes(input.platform) ? input.platform : "unknown", now, id, tokenHash).run();
    if (!updated.meta || updated.meta.changes !== 1) {
      const exists = await env.DB.prepare("SELECT id FROM providers WHERE id = ?").bind(id).first();
      return exists ? json({ error: "invalid provider token" }, 401) : json({ error: "provider not found" }, 404);
    }
    return json({ id, online: true, updated_at: now });
  }
  if (request.method === "POST" && path === "/v1/scheduler/plan") {
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid scheduler request" }, 400); }
    if (typeof input.service_id !== "string" || !input.service_id || !Number.isInteger(input.cpu_cores) || input.cpu_cores < 1 || !Number.isInteger(input.memory_mb) || input.memory_mb < 1) {
      return json({ error: "service_id, cpu_cores and memory_mb must be provided with positive resource values" }, 422);
    }
    const providers = await listProviders(env);
    const now = Date.now();
    const candidates = providers.filter((p) => p.online && p.cpu_available >= input.cpu_cores && p.memory_available_mb >= input.memory_mb);
    candidates.sort((a, b) => (a.cpu_available * a.memory_available_mb) - (b.cpu_available * b.memory_available_mb));
    if (!candidates.length) return json({ error: "no eligible provider node has enough available capacity" }, 409);
    return json({ node_id: candidates[0].id, service_id: input.service_id, cpu_cores: input.cpu_cores, memory_mb: input.memory_mb, created_at: new Date(now).toISOString(), plan_only: true });
  }
  return json({ error: "not found" }, 404);
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (request.method === "OPTIONS") return new Response(null, { status: 204, headers: corsHeaders });
    if (url.pathname === "/" || url.pathname === "/index.html") {
      return new Response(DASHBOARD, { headers: { "content-type": "text/html; charset=utf-8", "cache-control": "public, max-age=60" } });
    }
    if (url.pathname === "/favicon.ico") return new Response(null, { status: 204 });
    if (url.pathname === "/health" || url.pathname.startsWith("/v1/")) {
      try { return await api(request, env, url); }
      catch (error) { return json({ error: "internal control-plane error", detail: error instanceof Error ? error.message : "unknown error" }, 500); }
    }
    return json({ error: "not found" }, 404);
  }
};

const DASHBOARD = "<!doctype html>\n<html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><meta name=\"theme-color\" content=\"#10130f\"><title>CheeseX Cloud</title><style>\n:root{color-scheme:dark;font-family:Inter,ui-sans-serif,system-ui,sans-serif;background:#10130f;color:#f4f5ef}*{box-sizing:border-box}body{margin:0;background:radial-gradient(ellipse at 15% 0%,#29351f 0,transparent 42%),#10130f;min-height:100vh}.wrap{max-width:1100px;margin:auto;padding:48px 24px}.top{display:flex;justify-content:space-between;align-items:center;gap:20px}.brand{font-weight:800;font-size:24px;letter-spacing:-1px}.brand span{color:#c7ed68}.pill{border:1px solid #43513a;border-radius:99px;padding:8px 12px;color:#c7ed68;font-size:12px}.hero{padding:76px 0 48px;max-width:760px}.eyebrow{color:#c7ed68;text-transform:uppercase;letter-spacing:2px;font-size:12px;font-weight:700}.hero h1{font-size:clamp(42px,7vw,76px);line-height:1.02;letter-spacing:-4px;margin:16px 0}.hero p{color:#b5bbaa;font-size:18px;line-height:1.6;max-width:650px}.stats{display:grid;grid-template-columns:repeat(3,1fr);gap:14px}.stat,.panel,.service{background:#191e17;border:1px solid #30392b;border-radius:16px;padding:22px}.stat small,.muted{color:#9da695}.stat strong{display:block;font-size:30px;margin-top:8px}.section{margin-top:44px}.section h2{font-size:22px;letter-spacing:-.5px}.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(230px,1fr));gap:14px}.service h3{margin:0 0 8px}.service p{color:#aeb6a6;line-height:1.5;font-size:14px}.tag{display:inline-block;color:#c7ed68;background:#28331f;border-radius:99px;padding:5px 9px;font-size:11px;text-transform:uppercase}.footer{margin-top:50px;padding-top:20px;border-top:1px solid #30392b;color:#899282;font-size:13px;display:flex;justify-content:space-between;gap:16px;flex-wrap:wrap}a{color:#c7ed68;text-decoration:none}.status{font-size:13px;color:#aeb6a6}.nodes{display:grid;gap:10px}.node{display:flex;justify-content:space-between;gap:16px;padding:14px;border:1px solid #30392b;border-radius:12px;color:#c6ccbf;font-size:14px}.online{color:#c7ed68}.empty{color:#9da695;padding:12px 0}@media(max-width:600px){.wrap{padding:28px 18px}.hero{padding:58px 0 34px}.stats{grid-template-columns:1fr}.hero h1{letter-spacing:-2px}}\n</style></head><body><main class=\"wrap\"><header class=\"top\"><div class=\"brand\">🧀 Cheese<span>X</span></div><div class=\"pill\">DISTRIBUTED CLOUD</div></header><section class=\"hero\"><div class=\"eyebrow\">A different kind of cloud</div><h1>Server capacity.<br>Without the server towers.</h1><p>CheeseX connects independently operated computers into a distributed infrastructure for compute, containers, hosting and more. Providers stay in control of their own machines.</p></section><section class=\"stats\"><div class=\"stat\"><small>Control plane</small><strong id=\"health\">Checking…</strong></div><div class=\"stat\"><small>Registered providers</small><strong id=\"providers\">—</strong></div><div class=\"stat\"><small>Online providers</small><strong id=\"online\">—</strong></div></section><section class=\"section\"><h2>Cloud services</h2><div class=\"grid\" id=\"services\"><div class=\"service muted\">Loading services…</div></div></section><section class=\"section\"><h2>Provider network</h2><div class=\"panel\"><div class=\"status\" id=\"updated\">Loading provider registry…</div><div class=\"nodes\" id=\"nodes\"></div></div></section><footer class=\"footer\"><span>CheeseX open infrastructure · API v1</span><span><a href=\"https://github.com/Reaccionador2Jeje/CheeseX\">GitHub</a> · <a href=\"https://www.npmjs.com/package/cheesex-cli\">CLI on NPM</a></span></footer></main><script>\nasync function load(){try{const [h,p,s]=await Promise.all([fetch('/health').then(r=>r.json()),fetch('/v1/providers').then(r=>r.json()),fetch('/v1/platform/services').then(r=>r.json())]);document.getElementById('health').textContent=h.status==='ok'?'Operational':'Unavailable';const list=p.providers||[];document.getElementById('providers').textContent=list.length;document.getElementById('online').textContent=list.filter(x=>x.online).length;document.getElementById('services').innerHTML=(s.services||[]).map(x=>'<article class=\"service\"><span class=\"tag\">'+x.stage+'</span><h3>'+x.name+'</h3><p>'+x.description+'</p></article>').join('');document.getElementById('nodes').innerHTML=list.length?list.map(x=>'<div class=\"node\"><span>'+safe(x.name)+' · '+safe(x.platform||'unknown')+'</span><span class=\"'+(x.online?'online':'muted')+'\">'+(x.online?'● Online':'○ Offline')+'</span></div>').join(''):'<div class=\"empty\">No providers enrolled yet. The network is waiting for its first provider.</div>';document.getElementById('updated').textContent='Registry refreshed '+new Date().toLocaleTimeString()}catch(e){document.getElementById('health').textContent='Unavailable';document.getElementById('updated').textContent='Could not load control-plane data'}}function safe(s){return String(s).replace(/[&<>\"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','\"':'&quot;',\"'\":'&#39;'}[c]))}load();setInterval(load,15000);\n</script></body></html>";
