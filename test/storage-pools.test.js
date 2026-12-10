import test from "node:test";
import assert from "node:assert/strict";
import { providerStorageAPI, storageAPI } from "../cloudflare/worker/src/storage.js";

const utf8 = new TextEncoder();

async function sha256(value) {
  const digest = await crypto.subtle.digest("SHA-256", utf8.encode(value));
  return Array.from(new Uint8Array(digest)).map((b) => b.toString(16).padStart(2, "0")).join("");
}

class FakeStatement {
  constructor(db, sql) {
    this.db = db;
    this.sql = sql.replace(/\s+/g, " ").trim();
    this.params = [];
  }
  bind(...params) { this.params = params; return this; }
  async first() { return this.db.first(this.sql, this.params); }
  async all() { return this.db.all(this.sql, this.params); }
  async run() { return this.db.run(this.sql, this.params); }
}

class FakeD1 {
  constructor() {
    this.pools = new Map();
    this.invites = new Map();
    this.members = new Map();
    this.providers = new Map();
  }
  prepare(sql) { return new FakeStatement(this, sql); }
  async batch(statements) {
    const results = [];
    for (const statement of statements) results.push(await statement.run());
    return results;
  }
  async first(sql, p) {
    if (sql.startsWith("SELECT token_hash FROM providers")) {
      return this.providers.get(p[0]) || null;
    }
    if (sql.startsWith("SELECT platform FROM providers")) {
      const row = this.providers.get(p[0]);
      return row ? { platform: row.platform } : null;
    }
    if (sql.startsWith("SELECT id, platform FROM providers")) {
      const row = this.providers.get(p[0]);
      return row ? { id: p[0], platform: row.platform } : null;
    }
    if (sql.startsWith("SELECT id, status FROM storage_pools")) {
      const row = this.pools.get(p[0]);
      return row ? { id: row.id, status: row.status } : null;
    }
    if (sql.startsWith("SELECT id, name, replication_factor, s3_endpoint")) {
      const row = this.pools.get(p[0]);
      return row ? { ...row } : null;
    }
    if (sql.startsWith("SELECT id FROM storage_members WHERE provider_id")) {
      const row = [...this.members.values()].find((member) => member.provider_id === p[0]);
      return row ? { id: row.id } : null;
    }
    if (sql.startsWith("SELECT id FROM storage_invites WHERE provider_id")) {
      const now = p[1];
      const row = [...this.invites.values()].find((invite) =>
        invite.provider_id === p[0] && invite.consumed_at === null && invite.expires_at > now);
      return row ? { id: row.id } : null;
    }
    if (sql.startsWith("SELECT id, pool_id, zone, rpc_address, capacity_bytes FROM storage_invites")) {
      const invite = [...this.invites.values()].find((row) =>
        row.provider_id === p[0] && row.token_hash === p[1] &&
        row.consumed_at === null && row.expires_at > p[2]);
      if (!invite) return null;
      const { id, pool_id, zone, rpc_address, capacity_bytes } = invite;
      return { id, pool_id, zone, rpc_address, capacity_bytes };
    }
    if (sql.startsWith("SELECT id, name, replication_factor, s3_endpoint, s3_bucket")) {
      const row = this.pools.get(p[0]);
      return row ? { ...row } : null;
    }
    if (sql.startsWith("SELECT id, garage_node_id, status FROM storage_members")) {
      const row = [...this.members.values()].find((member) => member.provider_id === p[0]);
      return row ? { id: row.id, garage_node_id: row.garage_node_id, status: row.status } : null;
    }
    if (sql.startsWith("SELECT id, status FROM storage_members WHERE pool_id = ?")) {
      const row = [...this.members.values()].find((member) => member.pool_id === p[0] && member.provider_id === p[1]);
      return row ? { id: row.id, status: row.status } : null;
    }
    if (sql.startsWith("SELECT id, pool_id, status, s3_credentials_ciphertext")) {
      const row = [...this.members.values()].find((member) => member.provider_id === p[0]);
      if (!row) return null;
      return { id: row.id, pool_id: row.pool_id, status: row.status,
        s3_credentials_ciphertext: row.s3_credentials_ciphertext,
        s3_credentials_iv: row.s3_credentials_iv };
    }
    if (sql.startsWith("SELECT s3_endpoint, s3_bucket, s3_region FROM storage_pools")) {
      const row = this.pools.get(p[0]);
      return row ? { s3_endpoint: row.s3_endpoint, s3_bucket: row.s3_bucket, s3_region: row.s3_region } : null;
    }
    return null;
  }
  async all(sql, p) {
    if (sql.startsWith("SELECT garage_node_id, rpc_address FROM storage_members")) {
      return { results: [...this.members.values()]
        .filter((member) => member.pool_id === p[0] && member.garage_node_id &&
          ["pending_layout", "active"].includes(member.status))
        .map(({ garage_node_id, rpc_address }) => ({ garage_node_id, rpc_address })) };
    }
    if (sql.startsWith("SELECT m.id, m.provider_id, p.name AS provider_name")) {
      const poolId = p[0];
      const rows = [...this.members.values()]
        .filter((member) => member.pool_id === poolId && ["pending_layout", "active"].includes(member.status))
        .map((member) => ({
          ...member,
          provider_name: this.providers.get(member.provider_id)?.name || "provider"
        }));
      return { results: rows };
    }
    if (sql.startsWith("SELECT id, name, replication_factor")) {
      return { results: [...this.pools.values()].map((row) => ({ ...row })) };
    }
    return { results: [] };
  }
  async run(sql, p) {
    if (sql.startsWith("INSERT INTO storage_pools")) {
      const [id, name, replication_factor, s3_endpoint, s3_bucket, s3_region,
        rpc_secret_ciphertext, rpc_secret_iv, created_at, updated_at] = p;
      this.pools.set(id, { id, name, replication_factor, s3_endpoint, s3_bucket, s3_region,
        rpc_secret_ciphertext, rpc_secret_iv, layout_version: 0, status: "forming", created_at, updated_at });
      return { meta: { changes: 1 } };
    }
    if (sql.startsWith("INSERT INTO storage_invites")) {
      const [id, pool_id, provider_id, token_hash, zone, rpc_address, capacity_bytes,
        expires_at, created_at] = p;
      this.invites.set(id, { id, pool_id, provider_id, token_hash, zone, rpc_address,
        capacity_bytes, expires_at, consumed_at: null, created_at });
      return { meta: { changes: 1 } };
    }
    if (sql.startsWith("UPDATE storage_invites SET consumed_at")) {
      const [consumed_at, id, now] = p;
      const row = this.invites.get(id);
      if (!row || row.consumed_at !== null || row.expires_at <= now) return { meta: { changes: 0 } };
      row.consumed_at = consumed_at;
      return { meta: { changes: 1 } };
    }
    if (sql.startsWith("INSERT INTO storage_members")) {
      const [id, pool_id, provider_id, rpc_address, zone, capacity_bytes,
        last_seen_at, created_at, updated_at] = p;
      this.members.set(id, { id, pool_id, provider_id, garage_node_id: null,
        rpc_address, zone, capacity_bytes, status: "provisioning", last_seen_at, created_at, updated_at });
      return { meta: { changes: 1 } };
    }
    if (sql.startsWith("UPDATE storage_members SET s3_credentials_ciphertext")) {
      const [ciphertext, iv, updated_at, id] = p;
      const row = this.members.get(id);
      if (!row || row.status !== "active") return { meta: { changes: 0 } };
      row.s3_credentials_ciphertext = ciphertext;
      row.s3_credentials_iv = iv;
      row.updated_at = updated_at;
      return { meta: { changes: 1 } };
    }
    if (sql.startsWith("UPDATE storage_members SET garage_node_id")) {
      const [garage_node_id, last_seen_at, updated_at, provider_id] = p;
      const row = [...this.members.values()].find((member) => member.provider_id === provider_id);
      if (!row) return { meta: { changes: 0 } };
      if (row.garage_node_id && row.garage_node_id !== garage_node_id) return { meta: { changes: 0 } };
      row.garage_node_id = garage_node_id;
      if (row.status !== "active") row.status = "pending_layout";
      row.last_seen_at = last_seen_at;
      row.updated_at = updated_at;
      return { meta: { changes: 1 } };
    }
    if (sql.startsWith("UPDATE storage_members SET last_seen_at")) {
      const [last_seen_at, updated_at, provider_id] = p;
      const row = [...this.members.values()].find((member) => member.provider_id === provider_id &&
        member.garage_node_id && ["pending_layout", "active"].includes(member.status));
      if (!row) return { meta: { changes: 0 } };
      row.last_seen_at = last_seen_at;
      row.updated_at = updated_at;
      return { meta: { changes: 1 } };
    }
    if (sql.startsWith("UPDATE storage_pools SET layout_version")) {
      const [version, updated_at, id, currentVersion] = p;
      const row = this.pools.get(id);
      if (!row || row.layout_version !== currentVersion) return { meta: { changes: 0 } };
      row.layout_version = version;
      row.status = "active";
      row.updated_at = updated_at;
      return { meta: { changes: 1 } };
    }
    if (sql.startsWith("UPDATE storage_members SET status = 'active'")) {
      const [updated_at, pool_id] = p;
      let changes = 0;
      for (const row of this.members.values()) {
        if (row.pool_id === pool_id && row.status === "pending_layout") {
          row.status = "active";
          row.updated_at = updated_at;
          changes++;
        }
      }
      return { meta: { changes } };
    }
    return { meta: { changes: 0 } };
  }
}

function makeRequest(url, method, body, token) {
  return new Request(url, {
    method,
    headers: {
      ...(body === undefined ? {} : { "content-type": "application/json" }),
      ...(token ? { authorization: "Bearer " + token } : {})
    },
    ...(body === undefined ? {} : { body: JSON.stringify(body) })
  });
}

async function readResponse(response) {
  return { status: response.status, body: await response.json() };
}

async function shaHex(value) {
  return sha256(value);
}

async function encryptTestSecret(value, keyHex) {
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const rawKey = Uint8Array.from(keyHex.match(/../g).map((part) => parseInt(part, 16)));
  const key = await crypto.subtle.importKey("raw", rawKey, { name: "AES-GCM" }, false, ["encrypt"]);
  const ciphertext = await crypto.subtle.encrypt({ name: "AES-GCM", iv }, key, utf8.encode(value));
  return {
    ciphertext: Array.from(new Uint8Array(ciphertext)).map((b) => b.toString(16).padStart(2, "0")).join(""),
    iv: Array.from(iv).map((b) => b.toString(16).padStart(2, "0")).join("")
  };
}

test("Garage storage pools require operator authentication and keep RPC secrets encrypted", async () => {
  const DB = new FakeD1();
  const env = {
    DB,
    STORAGE_TOKEN: "operator-secret",
    STORAGE_ENCRYPTION_KEY: "11".repeat(32)
  };
  const rpcSecret = "ab".repeat(32);
  const denied = await storageAPI(makeRequest("https://cheesex.test/v1/storage/pools", "POST", {}, "wrong"), env, new URL("https://cheesex.test/v1/storage/pools"));
  assert.equal(denied.status, 401);

  const created = await storageAPI(makeRequest("https://cheesex.test/v1/storage/pools", "POST", {
    name: "shared-pool",
    replication_factor: 3,
    s3_endpoint: "https://s3.cheesex.example",
    s3_bucket: "cheesex-shared",
    s3_region: "garage",
    rpc_secret: rpcSecret
  }, env.STORAGE_TOKEN), env, new URL("https://cheesex.test/v1/storage/pools"));
  const result = await readResponse(created);
  assert.equal(result.status, 201);
  assert.equal(result.body.storage_pool.replication_factor, 3);
  assert.equal(JSON.stringify(result.body).includes(rpcSecret), false);
  const stored = [...DB.pools.values()][0];
  assert.notEqual(stored.rpc_secret_ciphertext, rpcSecret);
});

test("storage invitations are one-time and only accepted by their enrolled Linux provider", async () => {
  const DB = new FakeD1();
  const env = {
    DB,
    STORAGE_TOKEN: "operator-secret",
    STORAGE_ENCRYPTION_KEY: "22".repeat(32)
  };
  const providerToken = "provider-token-a";
  const providerId = "11111111-1111-4111-8111-111111111111";
  DB.providers.set(providerId, { id: providerId, name: "Node A", platform: "linux", token_hash: await shaHex(providerToken) });
  const poolId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
  const rpcSecret = "cd".repeat(32);
  const encrypted = await (async () => {
    const iv = crypto.getRandomValues(new Uint8Array(12));
    const key = await crypto.subtle.importKey("raw", Uint8Array.from(env.STORAGE_ENCRYPTION_KEY.match(/../g).map((x) => parseInt(x, 16))), { name: "AES-GCM" }, false, ["encrypt"]);
    const ciphertext = await crypto.subtle.encrypt({ name: "AES-GCM", iv }, key, utf8.encode(rpcSecret));
    return {
      ciphertext: Array.from(new Uint8Array(ciphertext)).map((b) => b.toString(16).padStart(2, "0")).join(""),
      iv: Array.from(iv).map((b) => b.toString(16).padStart(2, "0")).join("")
    };
  })();
  DB.pools.set(poolId, {
    id: poolId, name: "trusted-pool", replication_factor: 3,
    s3_endpoint: "https://s3.cheesex.example", s3_bucket: "cheesex-shared",
    s3_region: "garage", rpc_secret_ciphertext: encrypted.ciphertext,
    rpc_secret_iv: encrypted.iv, layout_version: 0, status: "forming"
  });

  const inviteRequest = makeRequest(`https://cheesex.test/v1/storage/pools/${poolId}/invites`, "POST", {
    provider_id: providerId, zone: "zone-a", rpc_address: "100.64.0.10:3901",
    capacity_bytes: 100000000000
  }, env.STORAGE_TOKEN);
  const invitation = await readResponse(await storageAPI(inviteRequest, env, new URL(inviteRequest.url)));
  assert.equal(invitation.status, 201);
  assert.equal(invitation.body.invitation_code.length, 64);

  const acceptURL = `https://cheesex.test/v1/providers/${providerId}/storage/invitations/accept`;
  const accepted = await readResponse(await providerStorageAPI(
    makeRequest(acceptURL, "POST", { invitation_code: invitation.body.invitation_code }, providerToken),
    env, new URL(acceptURL)
  ));
  assert.equal(accepted.status, 201);
  assert.equal(accepted.body.storage_cluster.rpc_secret, rpcSecret);
  assert.equal(accepted.body.storage_cluster.s3_bucket, "cheesex-shared");
  assert.equal("s3_access_key" in accepted.body.storage_cluster, false);
  assert.equal("s3_secret_key" in accepted.body.storage_cluster, false);
  assert.equal(accepted.body.member.status, "provisioning");

  const reused = await readResponse(await providerStorageAPI(
    makeRequest(acceptURL, "POST", { invitation_code: invitation.body.invitation_code }, providerToken),
    env, new URL(acceptURL)
  ));
  assert.equal(reused.status, 404);
});

test("Garage layout needs three online zones and only records the operator's applied version", async () => {
  const DB = new FakeD1();
  const env = {
    DB,
    STORAGE_TOKEN: "operator-secret",
    STORAGE_ENCRYPTION_KEY: "33".repeat(32)
  };
  const poolId = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
  const rpcSecret = "de".repeat(32);
  const encryptedPoolSecret = await encryptTestSecret(rpcSecret, env.STORAGE_ENCRYPTION_KEY);
  DB.pools.set(poolId, {
    id: poolId, name: "replicated-pool", replication_factor: 3,
    s3_endpoint: "https://s3.cheesex.example", s3_bucket: "cheesex-shared",
    s3_region: "garage", rpc_secret_ciphertext: encryptedPoolSecret.ciphertext,
    rpc_secret_iv: encryptedPoolSecret.iv, layout_version: 0, status: "forming"
  });

  const nodeIds = ["a".repeat(64), "b".repeat(64), "c".repeat(64)];
  for (let index = 0; index < 3; index++) {
    const providerId = "22222222-2222-4222-8222-00000000000" + index;
    const providerToken = "provider-token-" + index;
    DB.providers.set(providerId, {
      id: providerId, name: "Storage " + index, platform: "linux",
      token_hash: await shaHex(providerToken)
    });
    const inviteURL = `https://cheesex.test/v1/storage/pools/${poolId}/invites`;
    const invited = await readResponse(await storageAPI(makeRequest(inviteURL, "POST", {
      provider_id: providerId, zone: "zone-" + index,
      rpc_address: "100.64.0." + (10 + index) + ":3901",
      capacity_bytes: 100000000000
    }, env.STORAGE_TOKEN), env, new URL(inviteURL)));
    assert.equal(invited.status, 201);

    const acceptURL = "https://cheesex.test/v1/providers/" + providerId + "/storage/invitations/accept";
    const accepted = await providerStorageAPI(makeRequest(acceptURL, "POST", {
      invitation_code: invited.body.invitation_code
    }, providerToken), env, new URL(acceptURL));
    assert.equal(accepted.status, 201);

    const registerURL = "https://cheesex.test/v1/providers/" + providerId + "/storage/register";
    const registered = await providerStorageAPI(makeRequest(registerURL, "POST", {
      garage_node_id: nodeIds[index]
    }, providerToken), env, new URL(registerURL));
    assert.equal(registered.status, 201);
  }

  const layoutURL = `https://cheesex.test/v1/storage/pools/${poolId}/layout`;
  const layout = await readResponse(await storageAPI(makeRequest(layoutURL, "GET", undefined, env.STORAGE_TOKEN), env, new URL(layoutURL)));
  assert.equal(layout.status, 200);
  assert.equal(layout.body.ready_to_apply, true);
  assert.equal(layout.body.distinct_zones, 3);
  assert.equal(layout.body.commands.length, 5);
  assert.match(layout.body.commands[0], /garage layout assign/);
  assert.match(layout.body.commands[3], /garage layout show/);
  assert.match(layout.body.commands[4], /garage layout apply --version 1/);

  const appliedURL = `https://cheesex.test/v1/storage/pools/${poolId}/layout/applied`;
  const confirmed = await readResponse(await storageAPI(makeRequest(appliedURL, "POST", { version: 1 }, env.STORAGE_TOKEN), env, new URL(appliedURL)));
  assert.equal(confirmed.status, 200);
  assert.equal(confirmed.body.layout_version, 1);
  assert.equal([...DB.members.values()].filter((member) => member.status === "active").length, 3);

  for (let index = 0; index < 3; index++) {
    const providerId = "22222222-2222-4222-8222-00000000000" + index;
    const providerToken = "provider-token-" + index;
    const credentialsURL = `https://cheesex.test/v1/storage/pools/${poolId}/members/${providerId}/credentials`;
    const accessKey = "GKprovider" + index;
    const secretKey = "s".repeat(40) + index;
    const stored = await readResponse(await storageAPI(makeRequest(credentialsURL, "POST", {
      s3_access_key: accessKey, s3_secret_key: secretKey
    }, env.STORAGE_TOKEN), env, new URL(credentialsURL)));
    assert.equal(stored.status, 200);
    assert.equal(stored.body.credentials_provisioned, true);

    const syncURL = `https://cheesex.test/v1/providers/${providerId}/storage/credentials/sync`;
    const synced = await readResponse(await providerStorageAPI(
      makeRequest(syncURL, "POST", {}, providerToken), env, new URL(syncURL)
    ));
    assert.equal(synced.status, 200);
    assert.equal(synced.body.storage.s3_access_key, accessKey);
    assert.equal(synced.body.storage.s3_secret_key, secretKey);
    assert.equal(synced.body.storage.s3_bucket, "cheesex-shared");
  }
});
