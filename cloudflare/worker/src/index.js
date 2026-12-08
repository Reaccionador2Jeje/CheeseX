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
    "SELECT p.id, p.name, p.platform, p.cpu_total, p.cpu_available, p.memory_total_mb, p.memory_available_mb, p.created_at, p.updated_at, COALESCE((SELECT SUM(r.cpu_cores) FROM reservations r WHERE r.provider_id = p.id AND r.status = 'reserved' AND datetime(r.expires_at) > datetime('now')), 0) AS reserved_cpu_cores, COALESCE((SELECT SUM(r.memory_mb) FROM reservations r WHERE r.provider_id = p.id AND r.status = 'reserved' AND datetime(r.expires_at) > datetime('now')), 0) AS reserved_memory_mb FROM providers p ORDER BY p.created_at ASC"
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
  if (path === "/v1/scheduler/reservations" && (request.method === "GET" || request.method === "POST")) {
    if (!env.SCHEDULER_TOKEN || !constantTimeEqual(await sha256(bearer(request)), await sha256(env.SCHEDULER_TOKEN))) {
      return json({ error: "scheduler authorization required" }, 401);
    }
    if (request.method === "GET") {
      const requestedLimit = Number(url.searchParams.get("limit") || "100");
      const limit = Number.isInteger(requestedLimit) ? Math.max(1, Math.min(requestedLimit, 250)) : 100;
      const rows = await env.DB.prepare(
        "SELECT r.id, r.provider_id, p.name AS provider_name, p.platform, r.service_id, r.cpu_cores, r.memory_mb, r.status, r.created_at, r.expires_at FROM reservations r JOIN providers p ON p.id = r.provider_id ORDER BY r.created_at DESC LIMIT ?"
      ).bind(limit).all();
      const reservations = (rows.results || []).map((r) => ({
        ...r,
        status: r.status === "reserved" && Date.parse(r.expires_at) <= Date.now() ? "expired" : r.status
      }));
      return json({ reservations, count: reservations.length, limit });
    }
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid reservation request" }, 400); }
    const serviceId = typeof input.service_id === "string" ? input.service_id.trim().slice(0, 80) : "";
    const cpu = input.cpu_cores;
    const memory = input.memory_mb;
    const ttl = input.ttl_seconds === undefined ? 1800 : input.ttl_seconds;
    if (!serviceId || !Number.isInteger(cpu) || cpu < 1 || cpu > 256 || !Number.isInteger(memory) || memory < 1 || memory > 1048576 || !Number.isInteger(ttl) || ttl < 60 || ttl > 86400) {
      return json({ error: "service_id, cpu_cores, memory_mb and ttl_seconds must be valid positive values (TTL 60-86400 seconds)" }, 422);
    }
    const providers = await listProviders(env);
    const eligible = providers.filter((p) => p.online && ["linux", "windows", "darwin"].includes(p.platform) && p.cpu_available - p.reserved_cpu_cores >= cpu && p.memory_available_mb - p.reserved_memory_mb >= memory);
    eligible.sort((a, b) => (a.cpu_available - a.reserved_cpu_cores) * (a.memory_available_mb - a.reserved_memory_mb) - (b.cpu_available - b.reserved_cpu_cores) * (b.memory_available_mb - b.reserved_memory_mb));
    if (!eligible.length) return json({ error: "no online workload-capable provider has enough unreserved capacity" }, 409);
    const reservationId = crypto.randomUUID();
    const now = new Date();
    const expiresAt = new Date(now.getTime() + ttl * 1000).toISOString();
    const createdAt = now.toISOString();
    const result = await env.DB.prepare(
      "INSERT INTO reservations (id, provider_id, service_id, cpu_cores, memory_mb, status, created_at, expires_at) SELECT ?, p.id, ?, ?, ?, 'reserved', ?, ? FROM providers p WHERE p.id = ? AND p.platform IN ('linux', 'windows', 'darwin') AND datetime(p.updated_at) >= datetime('now', '-90 seconds') AND p.cpu_available - COALESCE((SELECT SUM(r.cpu_cores) FROM reservations r WHERE r.provider_id = p.id AND r.status = 'reserved' AND datetime(r.expires_at) > datetime('now')), 0) >= ? AND p.memory_available_mb - COALESCE((SELECT SUM(r.memory_mb) FROM reservations r WHERE r.provider_id = p.id AND r.status = 'reserved' AND datetime(r.expires_at) > datetime('now')), 0) >= ?"
    ).bind(reservationId, serviceId, cpu, memory, createdAt, expiresAt, eligible[0].id, cpu, memory).run();
    if (!result.meta || result.meta.changes !== 1) return json({ error: "capacity changed during reservation; request a new placement" }, 409);
    return json({ reservation: { id: reservationId, provider_id: eligible[0].id, service_id: serviceId, cpu_cores: cpu, memory_mb: memory, status: "reserved", created_at: createdAt, expires_at: expiresAt } }, 201);
  }
  const reservationMatch = path.match(/^\/v1\/scheduler\/reservations\/([0-9a-f-]+)$/i);
  if (reservationMatch && (request.method === "GET" || request.method === "DELETE")) {
    if (!env.SCHEDULER_TOKEN || !constantTimeEqual(await sha256(bearer(request)), await sha256(env.SCHEDULER_TOKEN))) {
      return json({ error: "scheduler authorization required" }, 401);
    }
    const id = reservationMatch[1];
    if (request.method === "DELETE") {
      const released = await env.DB.prepare("UPDATE reservations SET status = 'released' WHERE id = ? AND status = 'reserved'").bind(id).run();
      if (!released.meta || released.meta.changes !== 1) return json({ error: "active reservation not found" }, 404);
      return json({ id, status: "released" });
    }
    const reservation = await env.DB.prepare("SELECT id, provider_id, service_id, cpu_cores, memory_mb, status, created_at, expires_at FROM reservations WHERE id = ?").bind(id).first();
    if (!reservation) return json({ error: "reservation not found" }, 404);
    const expired = reservation.status === "reserved" && Date.parse(reservation.expires_at) <= Date.now();
    return json({ reservation: { ...reservation, status: expired ? "expired" : reservation.status } });
  }
  if (request.method === "POST" && path === "/v1/scheduler/plan") {
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid scheduler request" }, 400); }
    if (typeof input.service_id !== "string" || !input.service_id || !Number.isInteger(input.cpu_cores) || input.cpu_cores < 1 || !Number.isInteger(input.memory_mb) || input.memory_mb < 1) {
      return json({ error: "service_id, cpu_cores and memory_mb must be provided with positive resource values" }, 422);
    }
    const providers = await listProviders(env);
    const now = Date.now();
    const candidates = providers.filter((p) =>
      p.online &&
      ["linux", "windows", "darwin"].includes(p.platform) &&
      (p.cpu_available - p.reserved_cpu_cores) >= input.cpu_cores &&
      (p.memory_available_mb - p.reserved_memory_mb) >= input.memory_mb
    );
    const remainingScore = (p) => {
      const cpuFree = p.cpu_available - p.reserved_cpu_cores - input.cpu_cores;
      const memoryFree = p.memory_available_mb - p.reserved_memory_mb - input.memory_mb;
      return (cpuFree / Math.max(1, p.cpu_total)) + (memoryFree / Math.max(1, p.memory_total_mb));
    };
    candidates.sort((a, b) => remainingScore(a) - remainingScore(b));
    if (!candidates.length) return json({ error: "no online Linux, Windows or macOS provider has enough unreserved capacity" }, 409);
    const selected = candidates[0];
    return json({
      node_id: selected.id,
      provider: { id: selected.id, name: selected.name, platform: selected.platform },
      service_id: input.service_id,
      cpu_cores: input.cpu_cores,
      memory_mb: input.memory_mb,
      available_after_plan: {
        cpu_cores: selected.cpu_available - selected.reserved_cpu_cores - input.cpu_cores,
        memory_mb: selected.memory_available_mb - selected.reserved_memory_mb - input.memory_mb
      },
      created_at: new Date(now).toISOString(),
      plan_only: true,
      note: "Placement preview only. Use POST /v1/scheduler/reservations with SCHEDULER_TOKEN to reserve capacity."
    });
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
