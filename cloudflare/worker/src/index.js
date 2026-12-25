import {panel,dockerAPI} from "./docker-panel.mjs";
import { storageAPI, providerStorageAPI } from "./storage.js";
import { cxviCloudLinuxAPI } from "./cxvi-cloud-linux.js";
export { CXVILinuxTower } from "./cxvi-cloud-linux.js";

const corsHeaders = {
  "access-control-allow-origin": "*",
  "access-control-allow-methods": "GET,POST,PUT,OPTIONS",
  "access-control-allow-headers": "Authorization,Content-Type",
  "access-control-max-age": "86400"
};

const services = [
  { id: "containers", name: "CheeseX Containers", description: "On-demand cloud Linux containers with optional distributed provider nodes.", resources: ["cpu", "memory", "network"], stage: "foundation" },
  { id: "compute", name: "CheeseX Compute", description: "CPU and memory capacity allocation for server workloads.", resources: ["cpu", "memory"], stage: "foundation" },
  { id: "storage", name: "CheeseX Storage", description: "Opt-in Garage storage pools with trusted providers, zone-aware replication and operator-reviewed layouts.", resources: ["disk", "network"], stage: "foundation" },
  { id: "databases", name: "CheeseX Database", description: "Managed database services placed near compute workloads.", resources: ["cpu", "memory", "disk"], stage: "planned" },
  { id: "hosting", name: "CheeseX Hosting", description: "Static sites served from provider-owned disks; Docker application deployments are queued for execution.", resources: ["cpu", "memory", "disk", "network"], stage: "foundation" },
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


async function hostingAuthorized(request, env) {
  const supplied = bearer(request);
  return Boolean(env.HOSTING_TOKEN && supplied &&
    constantTimeEqual(await sha256(supplied), await sha256(env.HOSTING_TOKEN)));
}

async function providerAuthorized(request, env, id) {
  const token = bearer(request);
  if (!token) return false;
  const row = await env.DB.prepare("SELECT token_hash FROM providers WHERE id = ?").bind(id).first();
  return Boolean(row && constantTimeEqual(await sha256(token), row.token_hash));
}

function validSlug(value) {
  return typeof value === "string" && /^[a-z0-9](?:[a-z0-9-]{1,38}[a-z0-9])?$/.test(value);
}

async function hostingAPI(request, env, url) {
  const path = url.pathname;
  if (request.method === "POST" && path === "/v1/hosting/sites") {
    if (!(await hostingAuthorized(request, env))) return json({ error: "hosting authorization required" }, 401);
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid site request" }, 400); }
    const slug = typeof input.slug === "string" ? input.slug.trim().toLowerCase() : "";
    const name = typeof input.name === "string" ? input.name.trim().slice(0, 100) : "";
    if (!validSlug(slug) || !name) return json({ error: "a valid slug and site name are required" }, 422);
    const id = crypto.randomUUID();
    const now = new Date().toISOString();
    try {
      await env.DB.prepare("INSERT INTO hosting_sites (id, slug, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?)")
        .bind(id, slug, name, now, now).run();
    } catch {
      return json({ error: "site slug is already in use" }, 409);
    }
    return json({ site: { id, slug, name, status: "created", created_at: now } }, 201);
  }

  if (request.method === "PUT" && path.startsWith("/v1/hosting/sites/")) {
    return json({
      error: "Static assets are stored directly on CheeseX provider nodes. Upload to the node's /v1/storage/sites/<slug>/versions/<version>/<file> endpoint.",
      code: "NODE_STORAGE_REQUIRED"
    }, 410);
  }

  const deployMatch = path.match(/^\/v1\/hosting\/sites\/([0-9a-f-]+)\/deployments$/i);
  if (request.method === "POST" && deployMatch) {
    if (!(await hostingAuthorized(request, env))) return json({ error: "hosting authorization required" }, 401);
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid deployment request" }, 400); }
    const site = await env.DB.prepare("SELECT id, slug FROM hosting_sites WHERE id = ?").bind(deployMatch[1]).first();
    if (!site) return json({ error: "site not found" }, 404);
    const kind = input.kind;
    const id = crypto.randomUUID();
    const now = new Date().toISOString();
    if (kind === "static") {
      return json({
        error: "Static deployments are stored and served by CheeseX Node Storage. Upload files to the provider node, then publish with POST /v1/storage/sites/<slug>/versions/<version>/publish.",
        code: "NODE_STORAGE_REQUIRED",
        site: { id: site.id, slug: site.slug }
      }, 409);
    }
    if (kind === "docker") {
      const image = typeof input.image === "string" ? input.image.trim() : "";
      const cpu = input.cpu_cores === undefined ? 1 : input.cpu_cores;
      const memory = input.memory_mb === undefined ? 512 : input.memory_mb;
      const port = input.container_port === undefined ? 3000 : input.container_port;
      if (!/^[a-zA-Z0-9][a-zA-Z0-9._/:@-]{1,180}$/.test(image) || image.includes("..") ||
          !Number.isInteger(cpu) || cpu < 1 || cpu > 8 ||
          !Number.isInteger(memory) || memory < 128 || memory > 16384 ||
          !Number.isInteger(port) || port < 1 || port > 65535) {
        return json({ error: "Docker deployment requires a valid image, CPU (1-8), memory (128-16384 MiB), and container_port" }, 422);
      }
      const config = { image, cpu_cores: cpu, memory_mb: memory, container_port: port };
      await env.DB.prepare("INSERT INTO hosting_deployments (id, site_id, kind, status, config_json, created_at, updated_at) VALUES (?, ?, 'docker', 'queued', ?, ?, ?)")
        .bind(id, site.id, JSON.stringify(config), now, now).run();
      await env.DB.prepare("INSERT INTO provider_jobs (id, deployment_id, workload_kind, payload_json, status, created_at, updated_at) VALUES (?, ?, 'docker', ?, 'queued', ?, ?)")
        .bind(crypto.randomUUID(), id, JSON.stringify({ type: "hosting.docker", site_id: site.id, deployment_id: id, ...config }), now, now).run();
      await env.DB.prepare("UPDATE hosting_sites SET status = 'deploying', updated_at = ? WHERE id = ?").bind(now, site.id).run();
      return json({ deployment: { id, site_id: site.id, kind, status: "queued", created_at: now } }, 202);
    }
    return json({ error: "kind must be static or docker" }, 422);
  }

  if (request.method === "GET" && path === "/v1/hosting/sites") {
    if (!(await hostingAuthorized(request, env))) return json({ error: "hosting authorization required" }, 401);
    const rows = await env.DB.prepare("SELECT id, slug, name, status, active_version, active_deployment_id, created_at, updated_at FROM hosting_sites ORDER BY created_at DESC LIMIT 200").all();
    return json({ sites: rows.results || [] });
  }

  const claimMatch = path.match(/^\/v1\/providers\/([0-9a-f-]+)\/jobs\/claim$/i);
  if (request.method === "POST" && claimMatch) {
    const providerId = claimMatch[1];
    if (!(await providerAuthorized(request, env, providerId))) return json({ error: "invalid provider credentials" }, 401);
    const provider = await env.DB.prepare("SELECT platform, updated_at FROM providers WHERE id = ?").bind(providerId).first();
    if (!provider || !["linux", "windows", "darwin"].includes(provider.platform) || Date.now() - Date.parse(provider.updated_at) > 90000) {
      return json({ error: "provider is not eligible for Docker workloads" }, 409);
    }
    const job = await env.DB.prepare("SELECT id, deployment_id, workload_kind, payload_json FROM provider_jobs WHERE status = 'queued' ORDER BY created_at ASC LIMIT 1").first();
    if (!job) return json({ job: null });
    const now = new Date().toISOString();
    const claimed = await env.DB.prepare("UPDATE provider_jobs SET provider_id = ?, status = 'claimed', claimed_at = ?, updated_at = ? WHERE id = ? AND status = 'queued'")
      .bind(providerId, now, now, job.id).run();
    if (!claimed.meta || claimed.meta.changes !== 1) return json({ job: null });
    return json({ job: { id: job.id, deployment_id: job.deployment_id, kind: job.workload_kind, payload: JSON.parse(job.payload_json), claimed_at: now } });
  }

  const jobStatusMatch = path.match(/^\/v1\/providers\/([0-9a-f-]+)\/jobs\/([0-9a-f-]+)\/status$/i);
  if (request.method === "POST" && jobStatusMatch) {
    const providerId = jobStatusMatch[1], jobId = jobStatusMatch[2];
    if (!(await providerAuthorized(request, env, providerId))) return json({ error: "invalid provider credentials" }, 401);
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid job status payload" }, 400); }
    if (!["running", "succeeded", "failed"].includes(input.status) || (input.message !== undefined && (typeof input.message !== "string" || input.message.length > 500))) {
      return json({ error: "status must be running, succeeded or failed; message is limited to 500 characters" }, 422);
    }
    const now = new Date().toISOString();
    const result = await env.DB.prepare("UPDATE provider_jobs SET status = ?, message = ?, updated_at = ? WHERE id = ? AND provider_id = ? AND status IN ('claimed', 'running')")
      .bind(input.status, input.message || null, now, jobId, providerId).run();
    if (!result.meta || result.meta.changes !== 1) return json({ error: "claimed job not found" }, 404);
    await env.DB.prepare("UPDATE hosting_deployments SET status = ?, error_message = ?, updated_at = ? WHERE id = (SELECT deployment_id FROM provider_jobs WHERE id = ?)")
      .bind(input.status === "succeeded" ? "active" : input.status === "failed" ? "failed" : "deploying", input.status === "failed" ? (input.message || "provider deployment failed") : null, now, jobId).run();
    return json({ job_id: jobId, status: input.status, updated_at: now });
  }

  return null;
}


const cxviLinuxImages = {
  ubuntu: { version: "24.04", image: "docker.io/library/ubuntu:24.04" },
  debian: { version: "13", image: "docker.io/library/debian:trixie-slim" },
  alpine: { version: "3.25", image: "docker.io/library/alpine:3.25" },
  fedora: { version: "45", image: "docker.io/library/fedora:45" },
  arch: { version: "rolling", image: "docker.io/library/archlinux:latest" }
};

async function cxviLinuxAPI(request, env, url) {
  const path = url.pathname;
  if (request.method === "POST" && path === "/v1/cxvi/linux/jobs") {
    const supplied = bearer(request);
    if (!env.CXVI_TOKEN || !supplied || !constantTimeEqual(await sha256(supplied), await sha256(env.CXVI_TOKEN))) {
      return json({ error: "CXVI authorization required" }, 401);
    }
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid Linux tower job" }, 400); }
    const towerId = typeof input.tower_id === "string" ? input.tower_id.trim() : "";
    const distro = typeof input.distro === "string" ? input.distro.trim().toLowerCase() : "";
    const cpuMilli = input.cpu_milli;
    const memoryMiB = input.memory_mib;
    if (!/^[0-9a-f-]{36}$/i.test(towerId) || !cxviLinuxImages[distro] ||
        !Number.isInteger(cpuMilli) || cpuMilli < 100 || cpuMilli > 64000 ||
        !Number.isInteger(memoryMiB) || memoryMiB < 64 || memoryMiB > 262144) {
      return json({ error: "tower_id, supported distro, cpu_milli (100-64000), and memory_mib (64-262144) are required" }, 422);
    }
    const cpuCores = Math.ceil(cpuMilli / 1000);
    const provider = await env.DB.prepare(
      "SELECT p.id FROM providers p WHERE p.platform='linux' AND datetime(p.updated_at) >= datetime('now','-90 seconds') AND p.cpu_available - COALESCE((SELECT SUM(r.cpu_cores) FROM reservations r WHERE r.provider_id=p.id AND r.status='reserved' AND datetime(r.expires_at)>datetime('now')),0) - COALESCE((SELECT SUM(CAST((j.cpu_milli+999)/1000 AS INTEGER)) FROM cxvi_linux_jobs j WHERE j.provider_id=p.id AND j.status IN ('queued','claimed','running')),0) >= ? AND p.memory_available_mb - COALESCE((SELECT SUM(r.memory_mb) FROM reservations r WHERE r.provider_id=p.id AND r.status='reserved' AND datetime(r.expires_at)>datetime('now')),0) - COALESCE((SELECT SUM(j.memory_mib) FROM cxvi_linux_jobs j WHERE j.provider_id=p.id AND j.status IN ('queued','claimed','running')),0) >= ? ORDER BY (p.cpu_available * p.memory_available_mb) ASC LIMIT 1"
    ).bind(cpuCores, memoryMiB).first();
    if (!provider) return json({ error: "no online Linux provider has enough available capacity" }, 409);
    const id = crypto.randomUUID();
    const now = new Date().toISOString();
    const profile = cxviLinuxImages[distro];
    try {
      await env.DB.prepare(
        "INSERT INTO cxvi_linux_jobs (id,provider_id,tower_id,distro,image,cpu_milli,memory_mib,status,created_at,updated_at) VALUES (?,?,?,?,?,?,?,'queued',?,?)"
      ).bind(id, provider.id, towerId, distro, profile.image, cpuMilli, memoryMiB, now, now).run();
    } catch {
      return json({ error: "this tower already has an active Linux execution job" }, 409);
    }
    return json({ job: { id, provider_id: provider.id, tower_id: towerId, distro, version: profile.version, image: profile.image, cpu_milli: cpuMilli, memory_mib: memoryMiB, status: "queued", created_at: now } }, 202);
  }

  const jobLookup = path.match(/^\/v1\/cxvi\/linux\/jobs\/([0-9a-f-]+)$/i);
  if (request.method === "GET" && jobLookup) {
    const supplied = bearer(request);
    if (!env.CXVI_TOKEN || !supplied || !constantTimeEqual(await sha256(supplied), await sha256(env.CXVI_TOKEN))) return json({ error: "CXVI authorization required" }, 401);
    const job = await env.DB.prepare("SELECT id,provider_id,tower_id,distro,image,cpu_milli,memory_mib,status,message,container_id,claimed_at,created_at,updated_at FROM cxvi_linux_jobs WHERE id=?").bind(jobLookup[1]).first();
    return job ? json({ job }) : json({ error: "Linux tower job not found" }, 404);
  }

  const claim = path.match(/^\/v1\/providers\/([0-9a-f-]+)\/cxvi\/linux-jobs\/claim$/i);
  if (request.method === "POST" && claim) {
    const providerId = claim[1];
    if (!(await providerAuthorized(request, env, providerId))) return json({ error: "invalid provider credentials" }, 401);
    const provider = await env.DB.prepare("SELECT platform,updated_at FROM providers WHERE id=?").bind(providerId).first();
    if (!provider || provider.platform !== "linux" || Date.now() - Date.parse(provider.updated_at) > 90000) return json({ error: "provider is not an online Linux node" }, 409);
    await env.DB.prepare("UPDATE cxvi_linux_jobs SET status='queued',claimed_at=NULL,updated_at=? WHERE provider_id=? AND status='claimed' AND datetime(claimed_at) < datetime('now','-5 minutes')").bind(new Date().toISOString(),providerId).run();
    const job = await env.DB.prepare("SELECT id,tower_id,distro,image,cpu_milli,memory_mib FROM cxvi_linux_jobs WHERE provider_id=? AND status='queued' ORDER BY created_at LIMIT 1").bind(providerId).first();
    if (!job) return json({ job: null });
    const now = new Date().toISOString();
    const claimed = await env.DB.prepare("UPDATE cxvi_linux_jobs SET status='claimed',claimed_at=?,updated_at=? WHERE id=? AND provider_id=? AND status='queued'").bind(now,now,job.id,providerId).run();
    if (!claimed.meta || claimed.meta.changes !== 1) return json({ job: null });
    return json({ job: { ...job, status: "claimed", claimed_at: now } });
  }

  const statusMatch = path.match(/^\/v1\/providers\/([0-9a-f-]+)\/cxvi\/linux-jobs\/([0-9a-f-]+)\/status$/i);
  if (request.method === "POST" && statusMatch) {
    const providerId = statusMatch[1], jobId = statusMatch[2];
    if (!(await providerAuthorized(request, env, providerId))) return json({ error: "invalid provider credentials" }, 401);
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid job status" }, 400); }
    if (!["running","succeeded","failed"].includes(input.status) ||
        (input.message !== undefined && (typeof input.message !== "string" || input.message.length > 500)) ||
        (input.container_id !== undefined && (typeof input.container_id !== "string" || input.container_id.length > 128))) {
      return json({ error: "invalid job status, message, or container_id" }, 422);
    }
    const now = new Date().toISOString();
    const result = await env.DB.prepare("UPDATE cxvi_linux_jobs SET status=?,message=?,container_id=COALESCE(?,container_id),updated_at=? WHERE id=? AND provider_id=? AND status IN ('claimed','running')")
      .bind(input.status,input.message || null,input.container_id || null,now,jobId,providerId).run();
    if (!result.meta || result.meta.changes !== 1) return json({ error: "claimed Linux tower job not found" }, 404);
    return json({ job_id: jobId, status: input.status, updated_at: now });
  }
  return null;
}

async function serveStaticSite(request, env, url) {
  if (!url.pathname.startsWith("/sites/")) return null;
  return new Response(
    "This site is not served by the Control Plane. Static content is served directly from the provider's CheeseX Node Storage endpoint.",
    { status: 410, headers: { "content-type": "text/plain; charset=utf-8", "cache-control": "no-store" } }
  );
}

async function api(request, env, url) {
  if(url.pathname==="/v1/docker")return dockerAPI(request,env,json,hostingAuthorized,providerAuthorized,readJSON);
  const path = url.pathname;
  if (path.startsWith("/v1/cxvi/linux/cloud-towers")) {
    const result = await cxviCloudLinuxAPI(request, env, url);
    if (result) return result;
  }
  if (path.startsWith("/v1/cxvi/") || /\/cxvi\/linux-jobs\//.test(path)) {
    const result = await cxviLinuxAPI(request, env, url);
    if (result) return result;
  }
  if (path.startsWith("/v1/storage/")) {
    const result = await storageAPI(request, env, url);
    if (result) return result;
  }
  if (/^\/v1\/providers\/[^/]+\/storage\//.test(path)) {
    const result = await providerStorageAPI(request, env, url);
    if (result) return result;
  }
  if (path.startsWith("/v1/hosting/") || /\/jobs\//.test(path)) {
    const result = await hostingAPI(request, env, url);
    if (result) return result;
  }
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
    if(url.pathname==="/docker")return new Response(panel,{headers:{"content-type":"text/html; charset=utf-8","cache-control":"no-store","content-security-policy":"default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'"}});
    if (request.method === "OPTIONS") return new Response(null, { status: 204, headers: corsHeaders });
    if (url.pathname.startsWith("/sites/") && (request.method === "GET" || request.method === "HEAD")) {
      try { return await serveStaticSite(request, env, url); }
      catch (error) { return new Response("Static hosting error", { status: 500 }); }
    }
    if (url.pathname === "/" || url.pathname === "/index.html") {
      return new Response(DASHBOARD.replace('</header>','<a href="/docker">Docker</a></header>'), { headers: { "content-type": "text/html; charset=utf-8", "cache-control": "public, max-age=60" } });
    }
    if (url.pathname === "/favicon.ico") return new Response(null, { status: 204 });
    if (url.pathname === "/health" || url.pathname.startsWith("/v1/")) {
      try { return await api(request, env, url); }
      catch (error) { return json({ error: "internal control-plane error", detail: error instanceof Error ? error.message : "unknown error" }, 500); }
    }
    return json({ error: "not found" }, 404);
  }
};

const DASHBOARD = "<!doctype html>\n<html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><meta name=\"theme-color\" content=\"#10130f\"><title>CheeseX Cloud</title><style>\n:root{color-scheme:dark;font-family:Inter,ui-sans-serif,system-ui,sans-serif;background:#10130f;color:#f4f5ef}*{box-sizing:border-box}body{margin:0;background:radial-gradient(ellipse at 15% 0%,#29351f 0,transparent 42%),#10130f;min-height:100vh}.wrap{max-width:1100px;margin:auto;padding:48px 24px}.top{display:flex;justify-content:space-between;align-items:center;gap:20px}.brand{font-weight:800;font-size:24px;letter-spacing:-1px}.brand span{color:#c7ed68}.pill{border:1px solid #43513a;border-radius:99px;padding:8px 12px;color:#c7ed68;font-size:12px}.hero{padding:76px 0 48px;max-width:760px}.eyebrow{color:#c7ed68;text-transform:uppercase;letter-spacing:2px;font-size:12px;font-weight:700}.hero h1{font-size:clamp(42px,7vw,76px);line-height:1.02;letter-spacing:-4px;margin:16px 0}.hero p{color:#b5bbaa;font-size:18px;line-height:1.6;max-width:650px}.stats{display:grid;grid-template-columns:repeat(3,1fr);gap:14px}.stat,.panel,.service{background:#191e17;border:1px solid #30392b;border-radius:16px;padding:22px}.stat small,.muted{color:#9da695}.stat strong{display:block;font-size:30px;margin-top:8px}.section{margin-top:44px}.section h2{font-size:22px;letter-spacing:-.5px}.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(230px,1fr));gap:14px}.service h3{margin:0 0 8px}.service p{color:#aeb6a6;line-height:1.5;font-size:14px}.tag{display:inline-block;color:#c7ed68;background:#28331f;border-radius:99px;padding:5px 9px;font-size:11px;text-transform:uppercase}.footer{margin-top:50px;padding-top:20px;border-top:1px solid #30392b;color:#899282;font-size:13px;display:flex;justify-content:space-between;gap:16px;flex-wrap:wrap}a{color:#c7ed68;text-decoration:none}.status{font-size:13px;color:#aeb6a6}.nodes{display:grid;gap:10px}.node{display:flex;justify-content:space-between;gap:16px;padding:14px;border:1px solid #30392b;border-radius:12px;color:#c6ccbf;font-size:14px}.online{color:#c7ed68}.empty{color:#9da695;padding:12px 0}@media(max-width:600px){.wrap{padding:28px 18px}.hero{padding:58px 0 34px}.stats{grid-template-columns:1fr}.hero h1{letter-spacing:-2px}}\n</style></head><body><main class=\"wrap\"><header class=\"top\"><div class=\"brand\">🧀 Cheese<span>X</span></div><div class=\"pill\">DISTRIBUTED CLOUD</div></header><section class=\"hero\"><div class=\"eyebrow\">A different kind of cloud</div><h1>Server capacity.<br>Without the server towers.</h1><p>CheeseX orchestrates on-demand cloud compute and optional independently operated providers for containers, hosting and more. Your phone is a control client, not a server.</p></section><section class=\"stats\"><div class=\"stat\"><small>Control plane</small><strong id=\"health\">Checking…</strong></div><div class=\"stat\"><small>Registered providers</small><strong id=\"providers\">—</strong></div><div class=\"stat\"><small>Online providers</small><strong id=\"online\">—</strong></div></section><section class=\"section\"><h2>Cloud services</h2><div class=\"grid\" id=\"services\"><div class=\"service muted\">Loading services…</div></div></section><section class=\"section\"><h2>Provider network</h2><div class=\"panel\"><div class=\"status\" id=\"updated\">Loading provider registry…</div><div class=\"nodes\" id=\"nodes\"></div></div></section><footer class=\"footer\"><span>CheeseX open infrastructure · API v1</span><span><a href=\"https://github.com/Reaccionador2Jeje/CheeseX\">GitHub</a> · <a href=\"https://www.npmjs.com/package/cheesex-cli\">CLI on NPM</a></span></footer></main><script>\nasync function load(){try{const [h,p,s]=await Promise.all([fetch('/health').then(r=>r.json()),fetch('/v1/providers').then(r=>r.json()),fetch('/v1/platform/services').then(r=>r.json())]);document.getElementById('health').textContent=h.status==='ok'?'Operational':'Unavailable';const list=p.providers||[];document.getElementById('providers').textContent=list.length;document.getElementById('online').textContent=list.filter(x=>x.online).length;document.getElementById('services').innerHTML=(s.services||[]).map(x=>'<article class=\"service\"><span class=\"tag\">'+x.stage+'</span><h3>'+x.name+'</h3><p>'+x.description+'</p></article>').join('');document.getElementById('nodes').innerHTML=list.length?list.map(x=>'<div class=\"node\"><span>'+safe(x.name)+' · '+safe(x.platform||'unknown')+'</span><span class=\"'+(x.online?'online':'muted')+'\">'+(x.online?'● Online':'○ Offline')+'</span></div>').join(''):'<div class=\"empty\">No providers enrolled yet. The network is waiting for its first provider.</div>';document.getElementById('updated').textContent='Registry refreshed '+new Date().toLocaleTimeString()}catch(e){document.getElementById('health').textContent='Unavailable';document.getElementById('updated').textContent='Could not load control-plane data'}}function safe(s){return String(s).replace(/[&<>\"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','\"':'&quot;',\"'\":'&#39;'}[c]))}load();setInterval(load,15000);\n</script></body></html>";
