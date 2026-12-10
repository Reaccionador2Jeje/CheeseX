const json = (data, status = 200) => new Response(JSON.stringify(data), {
  status,
  headers: {
    "access-control-allow-origin": "*",
    "access-control-allow-methods": "GET,POST,PUT,OPTIONS",
    "access-control-allow-headers": "Authorization,Content-Type",
    "content-type": "application/json; charset=utf-8",
    "cache-control": "no-store"
  }
});

const bearer = (request) => {
  const value = request.headers.get("authorization") || "";
  return value.startsWith("Bearer ") ? value.slice(7).trim() : "";
};

async function sha256(value) {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(digest)).map((b) => b.toString(16).padStart(2, "0")).join("");
}

function equal(left, right) {
  if (typeof left !== "string" || typeof right !== "string" || left.length !== right.length) return false;
  let diff = 0;
  for (let i = 0; i < left.length; i++) diff |= left.charCodeAt(i) ^ right.charCodeAt(i);
  return diff === 0;
}

function randomToken(bytes = 32) {
  const data = crypto.getRandomValues(new Uint8Array(bytes));
  return Array.from(data).map((b) => b.toString(16).padStart(2, "0")).join("");
}

async function readJSON(request) {
  const length = Number(request.headers.get("content-length") || "0");
  if (length > 16384) throw new Error("request body too large");
  return request.json();
}

async function adminAuthorized(request, env) {
  const supplied = bearer(request);
  return Boolean(env.STORAGE_TOKEN && supplied &&
    equal(await sha256(supplied), await sha256(env.STORAGE_TOKEN)));
}

async function providerAuthorized(request, env, id) {
  const supplied = bearer(request);
  if (!supplied) return false;
  const provider = await env.DB.prepare("SELECT token_hash FROM providers WHERE id = ?").bind(id).first();
  return Boolean(provider && equal(await sha256(supplied), provider.token_hash));
}

function isLoopbackHost(hostname) {
  const host = String(hostname || "").toLowerCase().replace(/^\[|\]$/g, "");
  return host === "localhost" || host === "127.0.0.1" || host === "::1";
}

function validS3Bucket(value) {
  if (typeof value !== "string" || value.length < 3 || value.length > 63 ||
      value !== value.toLowerCase() || value.startsWith(".") || value.endsWith(".") ||
      value.includes("..") || value.includes(".-") || value.includes("-.")) return false;
  return /^[a-z0-9](?:[a-z0-9.-]{1,61}[a-z0-9])$/.test(value);
}

function validS3Endpoint(value) {
  if (typeof value !== "string" || value.length > 255) return false;
  try {
    const endpoint = new URL(value);
    if (endpoint.username || endpoint.password || endpoint.pathname !== "/" ||
        endpoint.search || endpoint.hash) return false;
    return endpoint.protocol === "https:" ||
      (endpoint.protocol === "http:" && isLoopbackHost(endpoint.hostname));
  } catch {
    return false;
  }
}

function validRPCAddress(value) {
  if (typeof value !== "string" || value.length > 255) return false;
  return /^\[[0-9a-fA-F:]+\]:3901$/.test(value) ||
    /^(?:[a-zA-Z0-9](?:[a-zA-Z0-9.-]{0,251}[a-zA-Z0-9])?|[0-9]{1,3}(?:\.[0-9]{1,3}){3}):3901$/.test(value);
}

function validZone(value) {
  return typeof value === "string" && /^[a-z0-9](?:[a-z0-9-]{0,30}[a-z0-9])?$/.test(value);
}

function fromHex(value) {
  if (typeof value !== "string" || value.length % 2 || !/^[a-f0-9]+$/i.test(value)) {
    throw new Error("invalid hex value");
  }
  const bytes = new Uint8Array(value.length / 2);
  for (let i = 0; i < bytes.length; i++) bytes[i] = parseInt(value.slice(i * 2, i * 2 + 2), 16);
  return bytes;
}

function toHex(value) {
  return Array.from(new Uint8Array(value)).map((b) => b.toString(16).padStart(2, "0")).join("");
}

async function encryptionKey(env) {
  if (!/^[a-f0-9]{64}$/i.test(env.STORAGE_ENCRYPTION_KEY || "")) {
    throw new Error("STORAGE_ENCRYPTION_KEY must be a 32-byte hex secret");
  }
  return crypto.subtle.importKey("raw", fromHex(env.STORAGE_ENCRYPTION_KEY),
    { name: "AES-GCM" }, false, ["encrypt", "decrypt"]);
}

async function encryptSecret(secret, env) {
  const key = await encryptionKey(env);
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const ciphertext = await crypto.subtle.encrypt({ name: "AES-GCM", iv }, key,
    new TextEncoder().encode(secret));
  return { ciphertext: toHex(ciphertext), iv: toHex(iv) };
}

async function decryptSecret(ciphertext, iv, env) {
  const key = await encryptionKey(env);
  const clear = await crypto.subtle.decrypt({ name: "AES-GCM", iv: fromHex(iv) }, key,
    fromHex(ciphertext));
  return new TextDecoder().decode(clear);
}

function publicPool(row) {
  return {
    id: row.id,
    name: row.name,
    replication_factor: row.replication_factor,
    s3_endpoint: row.s3_endpoint,
    s3_bucket: row.s3_bucket,
    s3_region: row.s3_region,
    layout_version: row.layout_version,
    status: row.status,
    created_at: row.created_at,
    updated_at: row.updated_at
  };
}

async function layoutState(env, pool) {
  const result = await env.DB.prepare(
    "SELECT m.id, m.provider_id, p.name AS provider_name, m.garage_node_id, m.rpc_address, m.zone, m.capacity_bytes, m.status, m.last_seen_at FROM storage_members m JOIN providers p ON p.id = m.provider_id WHERE m.pool_id = ? AND m.status IN ('pending_layout', 'active') ORDER BY m.created_at ASC"
  ).bind(pool.id).all();
  const members = (result.results || []).map((member) => {
    const seen = member.last_seen_at ? Date.parse(member.last_seen_at) : NaN;
    return { ...member, online: Number.isFinite(seen) && Date.now() - seen <= 90000 };
  });
  const pending = members.filter((member) => member.status === "pending_layout");
  const zones = [...new Set(members.map((member) => member.zone))];
  const allOnline = members.length > 0 && members.every((member) => member.online);
  const ready = pending.length > 0 && members.length >= pool.replication_factor &&
    zones.length >= pool.replication_factor && allOnline;
  const commands = ready ? [
    ...pending.map((member) =>
      "garage layout assign " + member.garage_node_id.slice(0, 16) +
      " -z " + member.zone + " -c " + member.capacity_bytes +
      " -t cheesex-" + member.provider_id.slice(0, 8)),
    "garage layout show",
    "garage layout apply --version " + (pool.layout_version + 1)
  ] : [];
  return {
    pool: publicPool(pool),
    members,
    pending_members: pending.length,
    distinct_zones: zones.length,
    required_zones: pool.replication_factor,
    all_members_online: allOnline,
    ready_to_apply: ready,
    next_layout_version: pool.layout_version + 1,
    commands,
    warning: ready
      ? "Review garage layout show carefully. Run garage layout apply exactly once, only after every assign command has succeeded."
      : "A layout cannot be applied until enough registered members in distinct zones are online."
  };
}

export async function storageAPI(request, env, url) {
  const path = url.pathname;

  if (request.method === "POST" && path === "/v1/storage/pools") {
    if (!(await adminAuthorized(request, env))) return json({ error: "storage operator authorization required" }, 401);
    if (!env.STORAGE_ENCRYPTION_KEY) return json({ error: "storage pool encryption is not configured" }, 503);
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid storage pool request" }, 400); }
    const name = typeof input.name === "string" ? input.name.trim().toLowerCase() : "";
    const replication = input.replication_factor;
    const endpoint = input.s3_endpoint;
    const bucket = typeof input.s3_bucket === "string" ? input.s3_bucket.trim() : "";
    const region = typeof input.s3_region === "string" && input.s3_region.trim() ? input.s3_region.trim() : "garage";
    const rpcSecret = input.rpc_secret;
    if (!/^[a-z0-9](?:[a-z0-9-]{1,38}[a-z0-9])$/.test(name) ||
        ![1, 3].includes(replication) || !validS3Endpoint(endpoint) || !validS3Bucket(bucket) ||
        !/^[a-z0-9-]{1,32}$/.test(region) ||
        typeof rpcSecret !== "string" || !/^[a-f0-9]{64}$/i.test(rpcSecret)) {
      return json({ error: "name, replication_factor (1 or 3), HTTPS s3_endpoint, valid s3_bucket/s3_region and a 32-byte hex rpc_secret are required" }, 422);
    }
    let encrypted;
    try { encrypted = await encryptSecret(rpcSecret.toLowerCase(), env); }
    catch { return json({ error: "storage encryption key is invalid or unavailable" }, 503); }
    const id = crypto.randomUUID();
    const now = new Date().toISOString();
    try {
      await env.DB.prepare(
        "INSERT INTO storage_pools (id, name, replication_factor, s3_endpoint, s3_bucket, s3_region, rpc_secret_ciphertext, rpc_secret_iv, layout_version, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 'forming', ?, ?)"
      ).bind(id, name, replication, endpoint, bucket, region, encrypted.ciphertext, encrypted.iv, now, now).run();
    } catch {
      return json({ error: "storage pool name is already in use" }, 409);
    }
    return json({
      storage_pool: { id, name, replication_factor: replication, s3_endpoint: endpoint, s3_bucket: bucket, s3_region: region, layout_version: 0, status: "forming", created_at: now },
      security: "Garage RPC secret encrypted at rest; membership is issued only through single-use invitations."
    }, 201);
  }

  if (request.method === "GET" && path === "/v1/storage/pools") {
    if (!(await adminAuthorized(request, env))) return json({ error: "storage operator authorization required" }, 401);
    const rows = await env.DB.prepare(
      "SELECT id, name, replication_factor, s3_endpoint, s3_bucket, s3_region, layout_version, status, created_at, updated_at FROM storage_pools ORDER BY created_at DESC LIMIT 100"
    ).all();
    return json({ storage_pools: rows.results || [] });
  }

  const inviteMatch = path.match(/^\/v1\/storage\/pools\/([0-9a-f-]+)\/invites$/i);
  if (request.method === "POST" && inviteMatch) {
    if (!(await adminAuthorized(request, env))) return json({ error: "storage operator authorization required" }, 401);
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid storage invitation request" }, 400); }
    const providerId = typeof input.provider_id === "string" ? input.provider_id.trim() : "";
    const zone = typeof input.zone === "string" ? input.zone.trim().toLowerCase() : "";
    const rpcAddress = typeof input.rpc_address === "string" ? input.rpc_address.trim() : "";
    const capacityBytes = input.capacity_bytes;
    const expiresMinutes = input.expires_minutes === undefined ? 60 : input.expires_minutes;
    if (!providerId || !validZone(zone) || !validRPCAddress(rpcAddress) ||
        !Number.isSafeInteger(capacityBytes) || capacityBytes <= 0 ||
        !Number.isInteger(expiresMinutes) || expiresMinutes < 5 || expiresMinutes > 1440) {
      return json({ error: "provider_id, zone, rpc_address (port 3901), capacity_bytes and expires_minutes (5-1440) are required" }, 422);
    }
    const pool = await env.DB.prepare("SELECT id, status FROM storage_pools WHERE id = ?").bind(inviteMatch[1]).first();
    if (!pool || pool.status === "disabled") return json({ error: "storage pool not found or disabled" }, 404);
    const provider = await env.DB.prepare("SELECT id, platform FROM providers WHERE id = ?").bind(providerId).first();
    if (!provider) return json({ error: "provider not found" }, 404);
    if (provider.platform !== "linux") return json({ error: "Garage storage members must run a Linux provider node" }, 422);
    const existing = await env.DB.prepare("SELECT id FROM storage_members WHERE provider_id = ?").bind(providerId).first();
    if (existing) return json({ error: "provider already belongs to a storage pool" }, 409);
    const pending = await env.DB.prepare(
      "SELECT id FROM storage_invites WHERE provider_id = ? AND consumed_at IS NULL AND expires_at > ?"
    ).bind(providerId, new Date().toISOString()).first();
    if (pending) return json({ error: "provider already has an active storage invitation" }, 409);
    const id = crypto.randomUUID();
    const invitationCode = randomToken(32);
    const now = new Date();
    const expiresAt = new Date(now.getTime() + expiresMinutes * 60000).toISOString();
    await env.DB.prepare(
      "INSERT INTO storage_invites (id, pool_id, provider_id, token_hash, zone, rpc_address, capacity_bytes, expires_at, consumed_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL, ?)"
    ).bind(id, inviteMatch[1], providerId, await sha256(invitationCode), zone, rpcAddress, capacityBytes, expiresAt, now.toISOString()).run();
    return json({ invitation: { id, provider_id: providerId, zone, rpc_address: rpcAddress, capacity_bytes: capacityBytes, expires_at: expiresAt }, invitation_code: invitationCode }, 201);
  }

  const credentialsMatch = path.match(/^\/v1\/storage\/pools\/([0-9a-f-]+)\/members\/([0-9a-f-]+)\/credentials$/i);
  if (request.method === "POST" && credentialsMatch) {
    if (!(await adminAuthorized(request, env))) return json({ error: "storage operator authorization required" }, 401);
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid Storage credentials request" }, 400); }
    const accessKey = typeof input.s3_access_key === "string" ? input.s3_access_key.trim() : "";
    const secretKey = typeof input.s3_secret_key === "string" ? input.s3_secret_key : "";
    if (accessKey.length < 3 || accessKey.length > 128 || secretKey.length < 16 || secretKey.length > 256) {
      return json({ error: "a valid per-provider S3 access key and secret are required" }, 422);
    }
    const member = await env.DB.prepare(
      "SELECT id, status FROM storage_members WHERE pool_id = ? AND provider_id = ?"
    ).bind(credentialsMatch[1], credentialsMatch[2]).first();
    if (!member || member.status !== "active") return json({ error: "provider must be an active member of this pool before S3 credentials can be provisioned" }, 409);
    let encrypted;
    try {
      encrypted = await encryptSecret(JSON.stringify({ access_key: accessKey, secret_key: secretKey }), env);
    } catch {
      return json({ error: "storage encryption key is invalid or unavailable" }, 503);
    }
    const now = new Date().toISOString();
    const updated = await env.DB.prepare(
      "UPDATE storage_members SET s3_credentials_ciphertext = ?, s3_credentials_iv = ?, updated_at = ? WHERE id = ? AND status = 'active'"
    ).bind(encrypted.ciphertext, encrypted.iv, now, member.id).run();
    if (!updated.meta || updated.meta.changes !== 1) return json({ error: "could not store provider S3 credentials" }, 409);
    return json({ pool_id: credentialsMatch[1], provider_id: credentialsMatch[2], credentials_provisioned: true, updated_at: now }, 200);
  }

  const layoutMatch = path.match(/^\/v1\/storage\/pools\/([0-9a-f-]+)\/layout$/i);
  if (request.method === "GET" && layoutMatch) {
    if (!(await adminAuthorized(request, env))) return json({ error: "storage operator authorization required" }, 401);
    const pool = await env.DB.prepare(
      "SELECT id, name, replication_factor, s3_endpoint, s3_bucket, s3_region, layout_version, status, created_at, updated_at FROM storage_pools WHERE id = ?"
    ).bind(layoutMatch[1]).first();
    if (!pool) return json({ error: "storage pool not found" }, 404);
    return json(await layoutState(env, pool));
  }

  const applyMatch = path.match(/^\/v1\/storage\/pools\/([0-9a-f-]+)\/layout\/applied$/i);
  if (request.method === "POST" && applyMatch) {
    if (!(await adminAuthorized(request, env))) return json({ error: "storage operator authorization required" }, 401);
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid layout confirmation" }, 400); }
    const pool = await env.DB.prepare(
      "SELECT id, name, replication_factor, s3_endpoint, s3_bucket, s3_region, layout_version, status, created_at, updated_at FROM storage_pools WHERE id = ?"
    ).bind(applyMatch[1]).first();
    if (!pool) return json({ error: "storage pool not found" }, 404);
    if (!Number.isInteger(input.version) || input.version !== pool.layout_version + 1) {
      return json({ error: "layout version must be exactly one greater than the current version" }, 409);
    }
    const layout = await layoutState(env, pool);
    if (!layout.ready_to_apply) return json({ error: "storage pool is not ready for a layout change", layout }, 409);
    const now = new Date().toISOString();
    const results = await env.DB.batch([
      env.DB.prepare(
        "UPDATE storage_pools SET layout_version = ?, status = 'active', updated_at = ? WHERE id = ? AND layout_version = ?"
      ).bind(input.version, now, pool.id, pool.layout_version),
      env.DB.prepare(
        "UPDATE storage_members SET status = 'active', updated_at = ? WHERE pool_id = ? AND status = 'pending_layout' AND EXISTS (SELECT 1 FROM storage_pools WHERE id = ? AND layout_version = ?)"
      ).bind(now, pool.id, pool.id, input.version)
    ]);
    if (!results[0]?.meta || results[0].meta.changes !== 1) {
      return json({ error: "storage layout changed concurrently; refresh the layout plan" }, 409);
    }
    return json({ pool_id: pool.id, layout_version: input.version, status: "active", applied_at: now });
  }

  return null;
}

export async function providerStorageAPI(request, env, url) {
  const path = url.pathname;
  const acceptMatch = path.match(/^\/v1\/providers\/([0-9a-f-]+)\/storage\/invitations\/accept$/i);
  if (request.method === "POST" && acceptMatch) {
    const providerId = acceptMatch[1];
    if (!(await providerAuthorized(request, env, providerId))) return json({ error: "invalid provider credentials" }, 401);
    const provider = await env.DB.prepare("SELECT platform FROM providers WHERE id = ?").bind(providerId).first();
    if (!provider || provider.platform !== "linux") return json({ error: "Garage storage membership requires a Linux provider" }, 422);
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid storage invitation" }, 400); }
    const invitationCode = typeof input.invitation_code === "string" ? input.invitation_code.trim() : "";
    if (!/^[a-f0-9]{64}$/i.test(invitationCode)) return json({ error: "invalid storage invitation" }, 422);
    const now = new Date().toISOString();
    const invite = await env.DB.prepare(
      "SELECT id, pool_id, zone, rpc_address, capacity_bytes FROM storage_invites WHERE provider_id = ? AND token_hash = ? AND consumed_at IS NULL AND expires_at > ?"
    ).bind(providerId, await sha256(invitationCode), now).first();
    if (!invite) return json({ error: "storage invitation is invalid, expired or already used" }, 404);
    const pool = await env.DB.prepare(
      "SELECT id, name, replication_factor, s3_endpoint, s3_bucket, s3_region, rpc_secret_ciphertext, rpc_secret_iv, status FROM storage_pools WHERE id = ?"
    ).bind(invite.pool_id).first();
    if (!pool || pool.status === "disabled") return json({ error: "storage pool is unavailable" }, 409);
    const existing = await env.DB.prepare("SELECT id FROM storage_members WHERE provider_id = ?").bind(providerId).first();
    if (existing) return json({ error: "provider already belongs to a storage pool" }, 409);
    const consumed = await env.DB.prepare(
      "UPDATE storage_invites SET consumed_at = ? WHERE id = ? AND consumed_at IS NULL AND expires_at > ?"
    ).bind(now, invite.id, now).run();
    if (!consumed.meta || consumed.meta.changes !== 1) return json({ error: "storage invitation was already used" }, 409);
    let rpcSecret;
    try {
      rpcSecret = await decryptSecret(pool.rpc_secret_ciphertext, pool.rpc_secret_iv, env);
    } catch { return json({ error: "storage pool encryption key is unavailable" }, 503); }
    const peers = await env.DB.prepare(
      "SELECT garage_node_id, rpc_address FROM storage_members WHERE pool_id = ? AND garage_node_id IS NOT NULL AND status IN ('pending_layout', 'active') ORDER BY created_at ASC LIMIT 32"
    ).bind(pool.id).all();
    const bootstrapPeers = (peers.results || []).map((peer) => peer.garage_node_id + "@" + peer.rpc_address);
    const memberId = crypto.randomUUID();
    try {
      await env.DB.prepare(
        "INSERT INTO storage_members (id, pool_id, provider_id, garage_node_id, rpc_address, zone, capacity_bytes, status, last_seen_at, created_at, updated_at) VALUES (?, ?, ?, NULL, ?, ?, ?, 'provisioning', ?, ?, ?)"
      ).bind(memberId, pool.id, providerId, invite.rpc_address, invite.zone, invite.capacity_bytes, now, now, now).run();
    } catch {
      return json({ error: "could not create storage member; request a fresh invitation" }, 409);
    }
    return json({
      storage_cluster: {
        pool_id: pool.id,
        pool_name: pool.name,
        replication_factor: pool.replication_factor,
        s3_endpoint: pool.s3_endpoint,
        s3_bucket: pool.s3_bucket,
        s3_region: pool.s3_region,
        rpc_secret: rpcSecret,
        rpc_public_address: invite.rpc_address,
        zone: invite.zone,
        capacity_bytes: invite.capacity_bytes,
        bootstrap_peers: bootstrapPeers
      },
      member: { id: memberId, status: "provisioning" }
    }, 201);
  }

  const syncMatch = path.match(/^\/v1\/providers\/([0-9a-f-]+)\/storage\/credentials\/sync$/i);
  if (request.method === "POST" && syncMatch) {
    const providerId = syncMatch[1];
    if (!(await providerAuthorized(request, env, providerId))) return json({ error: "invalid provider credentials" }, 401);
    const member = await env.DB.prepare(
      "SELECT id, pool_id, status, s3_credentials_ciphertext, s3_credentials_iv FROM storage_members WHERE provider_id = ?"
    ).bind(providerId).first();
    if (!member || member.status !== "active") return json({ error: "provider is not an active member of a Storage Pool" }, 409);
    if (!member.s3_credentials_ciphertext || !member.s3_credentials_iv) {
      return json({ error: "S3 credentials have not yet been provisioned by the pool operator" }, 409);
    }
    const pool = await env.DB.prepare(
      "SELECT s3_endpoint, s3_bucket, s3_region FROM storage_pools WHERE id = ?"
    ).bind(member.pool_id).first();
    if (!pool) return json({ error: "Storage Pool not found" }, 404);
    let credentials;
    try {
      credentials = JSON.parse(await decryptSecret(member.s3_credentials_ciphertext, member.s3_credentials_iv, env));
    } catch {
      return json({ error: "provider S3 credentials could not be decrypted" }, 503);
    }
    return json({
      storage: {
        s3_endpoint: pool.s3_endpoint,
        s3_bucket: pool.s3_bucket,
        s3_region: pool.s3_region,
        s3_access_key: credentials.access_key,
        s3_secret_key: credentials.secret_key
      }
    });
  }

  const registerMatch = path.match(/^\/v1\/providers\/([0-9a-f-]+)\/storage\/register$/i);
  if (request.method === "POST" && registerMatch) {
    const providerId = registerMatch[1];
    if (!(await providerAuthorized(request, env, providerId))) return json({ error: "invalid provider credentials" }, 401);
    let input;
    try { input = await readJSON(request); } catch { return json({ error: "invalid storage registration" }, 400); }
    const garageNodeId = typeof input.garage_node_id === "string" ? input.garage_node_id.trim().toLowerCase() : "";
    if (!/^[a-f0-9]{64}$/.test(garageNodeId)) return json({ error: "garage_node_id must be the 64-character ID reported by garage node id" }, 422);
    const member = await env.DB.prepare(
      "SELECT id, garage_node_id, status FROM storage_members WHERE provider_id = ?"
    ).bind(providerId).first();
    if (!member || !["provisioning", "pending_layout", "active"].includes(member.status)) {
      return json({ error: "provider has no pending storage invitation" }, 404);
    }
    if (member.garage_node_id && member.garage_node_id !== garageNodeId) {
      return json({ error: "Garage node identity cannot be replaced; remove the old member and request a new invitation" }, 409);
    }
    const now = new Date().toISOString();
    await env.DB.prepare(
      "UPDATE storage_members SET garage_node_id = ?, status = CASE WHEN status = 'active' THEN 'active' ELSE 'pending_layout' END, last_seen_at = ?, updated_at = ? WHERE provider_id = ?"
    ).bind(garageNodeId, now, now, providerId).run();
    return json({ provider_id: providerId, garage_node_id: garageNodeId, status: member.status === "active" ? "active" : "pending_layout", registered_at: now }, 201);
  }

  const heartbeatMatch = path.match(/^\/v1\/providers\/([0-9a-f-]+)\/storage\/heartbeat$/i);
  if (request.method === "POST" && heartbeatMatch) {
    const providerId = heartbeatMatch[1];
    if (!(await providerAuthorized(request, env, providerId))) return json({ error: "invalid provider credentials" }, 401);
    const now = new Date().toISOString();
    const updated = await env.DB.prepare(
      "UPDATE storage_members SET last_seen_at = ?, updated_at = ? WHERE provider_id = ? AND garage_node_id IS NOT NULL AND status IN ('pending_layout', 'active')"
    ).bind(now, now, providerId).run();
    if (!updated.meta || updated.meta.changes !== 1) return json({ error: "storage membership is not registered" }, 404);
    return json({ provider_id: providerId, storage_online: true, last_seen_at: now });
  }

  return null;
}
