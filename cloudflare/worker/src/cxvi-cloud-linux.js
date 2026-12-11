import { DurableObject } from "cloudflare:workers";

const IMAGE = "cloudflare/debian-trixie";
const IDLE_MS = 5 * 60 * 1000;
const OUTPUT_LIMIT = 32768;
const SIZES = {
  basic: { cpu_milli: 250, memory_mib: 1024 },
  "standard-1": { cpu_milli: 500, memory_mib: 4096 },
  "standard-2": { cpu_milli: 1000, memory_mib: 6144 },
  "standard-3": { cpu_milli: 2000, memory_mib: 8192 },
  "standard-4": { cpu_milli: 4000, memory_mib: 12288 }
};
const json = (data, status = 200) => new Response(JSON.stringify(data), {
  status, headers: { "access-control-allow-origin": "*", "content-type": "application/json; charset=utf-8", "cache-control": "no-store" }
});
const bearer = r => (r.headers.get("authorization") || "").replace(/^Bearer\s+/i, "").trim();
async function sha(value) {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(digest), b => b.toString(16).padStart(2, "0")).join("");
}
function safeEqual(a, b) {
  if (a.length !== b.length) return false;
  let diff = 0;
  for (let i = 0; i < a.length; i++) diff |= a.charCodeAt(i) ^ b.charCodeAt(i);
  return diff === 0;
}
async function auth(request, env) {
  if (!env.CXVI_TOKEN) return json({ error: "CXVI cloud runtime disabled; configure CXVI_TOKEN" }, 503);
  const token = bearer(request);
  if (!token || !safeEqual(await sha(token), await sha(env.CXVI_TOKEN))) return json({ error: "CXVI authorization required" }, 401);
  if (!env.CXVI_LINUX_TOWERS) return json({ error: "Cloud Linux Durable Object binding is not deployed" }, 503);
  return null;
}
function selectSize(cpu, memory) {
  for (const [name, size] of Object.entries(SIZES)) if (cpu <= size.cpu_milli && memory <= size.memory_mib) return { name, ...size };
  return null;
}
async function readJSON(request) {
  if (Number(request.headers.get("content-length") || 0) > 16384) throw new Error("request body too large");
  return request.json();
}
async function readLimited(stream) {
  if (!stream) return { text: "", truncated: false };
  const reader = stream.getReader(), chunks = [];
  let total = 0, truncated = false;
  try {
    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      const take = Math.min(value.byteLength, OUTPUT_LIMIT - total);
      if (take > 0) { chunks.push(value.slice(0, take)); total += take; }
      if (take < value.byteLength || total >= OUTPUT_LIMIT) { truncated = true; await reader.cancel(); break; }
    }
  } finally { reader.releaseLock(); }
  const bytes = new Uint8Array(total);
  let offset = 0;
  for (const chunk of chunks) { bytes.set(chunk, offset); offset += chunk.byteLength; }
  return { text: new TextDecoder().decode(bytes), truncated };
}

export class CXVILinuxTower extends DurableObject {
  constructor(ctx, env) {
    super(ctx, env);
    if (ctx.container?.running) void ctx.blockConcurrencyWhile(() => ctx.container.setInactivityTimeout(IDLE_MS));
  }

  async start(config) {
    if (!config || !SIZES[config.instanceType] || !/^[0-9a-f-]{36}$/i.test(config.towerId || "")) throw new Error("invalid cloud tower configuration");
    await this.ctx.storage.put("config", config);
    const container = this.ctx.container;
    if (!container) throw new Error("Cloudflare Container binding is unavailable");
    let restored = false;
    if (!container.running) {
      const snapshot = await this.ctx.storage.get("snapshot");
      container.start({
        ...(snapshot ? { containerSnapshot: snapshot } : { image: IMAGE }),
        instance: config.instanceType,
        entrypoint: ["sleep", "infinity"],
        enableInternet: true
      });
      restored = Boolean(snapshot);
    }
    await container.setInactivityTimeout(IDLE_MS);
    const ready = await container.exec(["true"]);
    if ((await ready.output()).exitCode !== 0) throw new Error("container readiness check failed");
    await this.ctx.storage.put("lastStartedAt", Date.now());
    return { status: "running", restored, image: IMAGE, instance_type: config.instanceType };
  }

  async runCommand(command) {
    if (!Array.isArray(command) || command.length < 1 || command.length > 16 ||
        command.some(arg => typeof arg !== "string" || !arg.length || arg.length > 1024 || arg.includes("\u0000"))) {
      throw new Error("command must be an argv array with 1-16 arguments, each 1-1024 characters");
    }
    const config = await this.ctx.storage.get("config");
    if (!config) throw new Error("cloud Linux tower has not been created");
    if (!this.ctx.container.running) await this.start(config);
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort("command timeout after 60 seconds"), 60000);
    try {
      const process = await this.ctx.container.exec(command, { signal: controller.signal });
      const [stdout, stderr, exitCode] = await Promise.all([
        readLimited(process.stdout), readLimited(process.stderr), process.exitCode
      ]);
      let snapshot = null, snapshotError = null;
      try {
        snapshot = await this.ctx.container.snapshotContainer({ name: "cheesex-" + config.towerId });
        await this.ctx.storage.put("snapshot", snapshot);
      } catch (error) { snapshotError = error instanceof Error ? error.message : "snapshot failed"; }
      return {
        exit_code: exitCode, stdout: stdout.text, stderr: stderr.text,
        output_truncated: stdout.truncated || stderr.truncated,
        snapshot_saved: Boolean(snapshot), snapshot_id: snapshot?.id || null,
        snapshot_size_bytes: snapshot?.size || null, snapshot_error: snapshotError
      };
    } finally { clearTimeout(timer); }
  }

  async stop() {
    let snapshot = await this.ctx.storage.get("snapshot");
    if (this.ctx.container?.running) {
      snapshot = await this.ctx.container.snapshotContainer({ name: "cheesex-manual-stop" });
      await this.ctx.storage.put("snapshot", snapshot);
      await this.ctx.container.destroy();
    }
    return { status: "stopped", snapshot_id: snapshot?.id || null, snapshot_size_bytes: snapshot?.size || null };
  }

  async status() {
    const snapshot = await this.ctx.storage.get("snapshot");
    return {
      status: this.ctx.container?.running ? "running" : "stopped",
      running: Boolean(this.ctx.container?.running),
      snapshot_id: snapshot?.id || null,
      snapshot_size_bytes: snapshot?.size || null,
      last_started_at: await this.ctx.storage.get("lastStartedAt") || null
    };
  }
}

export async function cxviCloudLinuxAPI(request, env, url) {
  const base = "/v1/cxvi/linux/cloud-towers";
  if (url.pathname !== base && !url.pathname.startsWith(base + "/")) return null;
  const denied = await auth(request, env);
  if (denied) return denied;

  if (request.method === "POST" && url.pathname === base) {
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid cloud Linux tower request" }, 400); }
    const id = typeof input.tower_id === "string" ? input.tower_id.trim() : "";
    const distro = typeof input.distro === "string" ? input.distro.trim().toLowerCase() : "";
    const cpu = input.cpu_milli, memory = input.memory_mib;
    if (!/^[0-9a-f-]{36}$/i.test(id) || distro !== "debian" ||
        !Number.isInteger(cpu) || cpu < 50 || cpu > 4000 ||
        !Number.isInteger(memory) || memory < 128 || memory > 12288) {
      return json({ error: "tower_id, distro=debian, cpu_milli (50-4000), and memory_mib (128-12288) are required" }, 422);
    }
    const size = selectSize(cpu, memory);
    if (!size) return json({ error: "requested resources exceed Cloudflare Container limits" }, 422);
    const existing = await env.DB.prepare("SELECT distro,cpu_milli,memory_mib,instance_type FROM cxvi_cloud_linux_towers WHERE tower_id=?").bind(id).first();
    if (existing && (existing.distro !== distro || existing.cpu_milli !== cpu || existing.memory_mib !== memory)) return json({ error: "tower already exists with a different cloud runtime profile" }, 409);
    const now = new Date().toISOString();
    if (!existing) {
      try {
        await env.DB.prepare("INSERT INTO cxvi_cloud_linux_towers (tower_id,distro,cpu_milli,memory_mib,instance_type,status,created_at,updated_at) VALUES (?,?,?,?,?,'starting',?,?)")
          .bind(id,distro,cpu,memory,size.name,now,now).run();
      } catch { return json({ error: "cloud tower already exists or could not be registered" }, 409); }
    } else {
      await env.DB.prepare("UPDATE cxvi_cloud_linux_towers SET status='starting',last_error=NULL,updated_at=? WHERE tower_id=?").bind(now,id).run();
    }
    try {
      const runtime = await env.CXVI_LINUX_TOWERS.getByName(id).start({ towerId: id, instanceType: size.name, cpuMilli: cpu, memoryMiB: memory });
      await env.DB.prepare("UPDATE cxvi_cloud_linux_towers SET status='running',last_error=NULL,updated_at=? WHERE tower_id=?").bind(new Date().toISOString(),id).run();
      return json({ tower_id: id, distro, version: "13 (Trixie)", image: IMAGE, requested: { cpu_milli: cpu, memory_mib: memory }, provisioned: size, runtime }, existing ? 200 : 201);
    } catch (error) {
      const detail = error instanceof Error ? error.message.slice(0,500) : "container startup failed";
      await env.DB.prepare("UPDATE cxvi_cloud_linux_towers SET status='failed',last_error=?,updated_at=? WHERE tower_id=?").bind(detail,new Date().toISOString(),id).run();
      return json({ error: "Cloud Linux tower could not start", detail }, 502);
    }
  }

  const match = url.pathname.match(/^\/v1\/cxvi\/linux\/cloud-towers\/([0-9a-f-]{36})(?:\/(start|stop|exec))?$/i);
  if (!match) return json({ error: "not found" }, 404);
  const id = match[1], action = match[2] || "status";
  const row = await env.DB.prepare("SELECT tower_id,distro,cpu_milli,memory_mib,instance_type,status,snapshot_id,snapshot_size_bytes,last_error,created_at,updated_at FROM cxvi_cloud_linux_towers WHERE tower_id=?").bind(id).first();
  if (!row) return json({ error: "cloud Linux tower not found" }, 404);
  const stub = env.CXVI_LINUX_TOWERS.getByName(id);

  if (request.method === "GET" && action === "status") {
    const runtime = await stub.status();
    const status = runtime.running ? "running" : (runtime.snapshot_id ? "stopped" : row.status);
    await env.DB.prepare("UPDATE cxvi_cloud_linux_towers SET status=?,snapshot_id=COALESCE(?,snapshot_id),snapshot_size_bytes=COALESCE(?,snapshot_size_bytes),updated_at=? WHERE tower_id=?")
      .bind(status,runtime.snapshot_id,runtime.snapshot_size_bytes,new Date().toISOString(),id).run();
    return json({ tower: { ...row, status, snapshot_id: runtime.snapshot_id || row.snapshot_id, snapshot_size_bytes: runtime.snapshot_size_bytes || row.snapshot_size_bytes }, runtime });
  }

  if (request.method === "POST" && action === "start") {
    try {
      const runtime = await stub.start({ towerId: id, instanceType: row.instance_type, cpuMilli: row.cpu_milli, memoryMiB: row.memory_mib });
      await env.DB.prepare("UPDATE cxvi_cloud_linux_towers SET status='running',last_error=NULL,updated_at=? WHERE tower_id=?").bind(new Date().toISOString(),id).run();
      return json({ tower_id: id, runtime });
    } catch (error) {
      const detail = error instanceof Error ? error.message.slice(0,500) : "container startup failed";
      await env.DB.prepare("UPDATE cxvi_cloud_linux_towers SET status='failed',last_error=?,updated_at=? WHERE tower_id=?").bind(detail,new Date().toISOString(),id).run();
      return json({ error: "Cloud Linux tower could not start", detail }, 502);
    }
  }

  if (request.method === "POST" && action === "stop") {
    try {
      const runtime = await stub.stop();
      await env.DB.prepare("UPDATE cxvi_cloud_linux_towers SET status='stopped',snapshot_id=COALESCE(?,snapshot_id),snapshot_size_bytes=COALESCE(?,snapshot_size_bytes),last_error=NULL,updated_at=? WHERE tower_id=?")
        .bind(runtime.snapshot_id,runtime.snapshot_size_bytes,new Date().toISOString(),id).run();
      return json({ tower_id: id, runtime });
    } catch (error) {
      const detail = error instanceof Error ? error.message.slice(0,500) : "snapshot/stop failed";
      await env.DB.prepare("UPDATE cxvi_cloud_linux_towers SET last_error=?,updated_at=? WHERE tower_id=?").bind(detail,new Date().toISOString(),id).run();
      return json({ error: "tower was not stopped because its filesystem snapshot could not be saved", detail }, 502);
    }
  }

  if (request.method === "POST" && action === "exec") {
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid command request" }, 400); }
    if (!Array.isArray(input.command) || input.command.length < 1 || input.command.length > 16 ||
        input.command.some(arg => typeof arg !== "string" || !arg.length || arg.length > 1024 || arg.includes("\u0000"))) {
      return json({ error: "command must be an argv array with 1-16 arguments, each 1-1024 characters" }, 422);
    }
    try {
      const result = await stub.runCommand(input.command);
      await env.DB.prepare("UPDATE cxvi_cloud_linux_towers SET status='running',snapshot_id=COALESCE(?,snapshot_id),snapshot_size_bytes=COALESCE(?,snapshot_size_bytes),last_error=?,updated_at=? WHERE tower_id=?")
        .bind(result.snapshot_id,result.snapshot_size_bytes,result.snapshot_error,new Date().toISOString(),id).run();
      return json({ tower_id: id, ...result });
    } catch (error) {
      const detail = error instanceof Error ? error.message.slice(0,500) : "command execution failed";
      await env.DB.prepare("UPDATE cxvi_cloud_linux_towers SET last_error=?,updated_at=? WHERE tower_id=?").bind(detail,new Date().toISOString(),id).run();
      return json({ error: "cloud Linux command failed", detail }, 502);
    }
  }
  return json({ error: "method not allowed" }, 405);
}
