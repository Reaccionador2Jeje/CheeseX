#!/usr/bin/env node
import { readFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import path from "node:path";
import { spawnSync } from "node:child_process";

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const pkg = JSON.parse(await readFile(path.join(packageRoot, "package.json"), "utf8"));
const args = process.argv.slice(2);
const apiBase = (process.env.CHEESEX_API_URL || "https://cheesex-control-plane.cristopheriguaran-7.workers.dev").replace(/\/$/, "");
const nodeBase = (process.env.CHEESEX_NODE_API_URL || "http://127.0.0.1:9780").replace(/\/$/, "");

function help() {
  console.log(`CheeseX CLI ${pkg.version}

Usage:
  cheesex <command>

Control plane:
  api status               Check the public Control Plane
  providers list           List enrolled infrastructure providers
  services                 List available cloud services

Storage operator (requires CHEESEX_STORAGE_TOKEN):
  storage pools list
  storage pools create --name <name> --replication <1|3> --s3-endpoint <url> --bucket <name> [--region garage]
                           Reads CHEESEX_STORAGE_RPC_SECRET from the environment
  storage invites create --pool <id> --provider <id> --zone <zone> --rpc-address <host:3901> --capacity <bytes> [--expires 60]
  storage layout show --pool <id>
  storage layout applied --pool <id> --version <n>
  storage credentials set --pool <id> --provider <id>
                           Reads CHEESEX_STORAGE_S3_ACCESS_KEY and CHEESEX_STORAGE_S3_SECRET_KEY

Local node workloads (requires cheesex-node serve and Docker):
  node status              Show local node capacity
  containers list           List CheeseX containers
  containers create <name> <image> [--cpu 1] [--memory 512] [--port 80:8080/tcp]
  containers start <id>     Start a container
  containers stop <id>      Stop a container
  containers restart <id>   Restart a container
  containers delete <id>    Delete a container
  servers list              List logical CheeseX servers
  servers create <name> <image> [--cpu 1] [--memory 512] [--port 80:8080/tcp]
  servers start|stop|restart|delete <id>

Other:
  version, --version       Print CLI version
  update-self              Update the global CheeseX CLI installation
  help                     Show help

Configuration:
  CHEESEX_API_URL          Control Plane URL
  CHEESEX_NODE_API_URL     Local node API (default: http://127.0.0.1:9780)
  CHEESEX_STORAGE_TOKEN    Operator token for Storage Pool administration
  CHEESEX_STORAGE_RPC_SECRET
                           64-character hex Garage RPC secret (pool creation only)
  CHEESEX_STORAGE_S3_ACCESS_KEY
  CHEESEX_STORAGE_S3_SECRET_KEY
                           Per-provider S3 credentials (credentials set only)

Secrets are read from environment variables, never from command-line arguments.`);
}

async function request(endpoint, base = apiBase, options = {}) {
  let response;
  try {
    response = await fetch(new URL(endpoint, base), {
      ...options,
      headers: { accept: "application/json", ...(options.body ? { "content-type": "application/json" } : {}), ...(options.headers || {}) },
      signal: AbortSignal.timeout(120000)
    });
  } catch (error) {
    throw new Error(`Cannot reach CheeseX API at ${base}: ${error.message}`);
  }
  const body = await response.text();
  let data;
  try { data = body ? JSON.parse(body) : {}; }
  catch { data = { message: body }; }
  if (!response.ok) throw new Error(data.error || data.message || `HTTP ${response.status}`);
  return data;
}

function print(value) { console.log(JSON.stringify(value, null, 2)); }

function parseCreate(argv) {
  if (argv.length < 2) throw new Error("create requires <name> and <image>");
  const payload = { name: argv[0], image: argv[1], cpu_cores: 1, memory_mb: 512, ports: [] };
  for (let i = 2; i < argv.length; i++) {
    const flag = argv[i], value = argv[++i];
    if (!value) throw new Error(`missing value for ${flag}`);
    if (flag === "--cpu") payload.cpu_cores = Number(value);
    else if (flag === "--memory") payload.memory_mb = Number(value);
    else if (flag === "--port") payload.ports.push(value);
    else throw new Error(`unknown create option: ${flag}`);
  }
  return payload;
}

function parseFlags(argv, allowed, required = []) {
  const values = {};
  for (let i = 0; i < argv.length; i++) {
    const flag = argv[i];
    if (!flag.startsWith("--")) throw new Error("unexpected argument: " + flag);
    const key = flag.slice(2);
    if (!allowed.includes(key)) throw new Error("unknown option: " + flag);
    if (Object.hasOwn(values, key)) throw new Error("option supplied more than once: " + flag);
    const value = argv[++i];
    if (!value || value.startsWith("--")) throw new Error("missing value for " + flag);
    values[key] = value;
  }
  for (const key of required) {
    if (!values[key]) throw new Error("missing required option --" + key);
  }
  return values;
}

function positiveInteger(value, label, maximum = Number.MAX_SAFE_INTEGER) {
  const number = Number(value);
  if (!Number.isSafeInteger(number) || number <= 0 || number > maximum) {
    throw new Error(label + " must be a positive integer");
  }
  return number;
}

function operatorToken() {
  const token = process.env.CHEESEX_STORAGE_TOKEN || "";
  if (!token.trim()) throw new Error("set CHEESEX_STORAGE_TOKEN to the Storage operator token");
  return token;
}

async function storageRequest(endpoint, options = {}) {
  return request(endpoint, apiBase, {
    ...options,
    headers: { ...(options.headers || {}), authorization: "Bearer " + operatorToken() }
  });
}

async function runStorage(subcommand, rest) {
  if (subcommand === "help" || !subcommand) { help(); return; }

  if (subcommand === "pools" && rest[0] === "list" && rest.length === 1) {
    print(await storageRequest("/v1/storage/pools"));
    return;
  }

  if (subcommand === "pools" && rest[0] === "create") {
    const values = parseFlags(rest.slice(1), ["name", "replication", "s3-endpoint", "bucket", "region"],
      ["name", "replication", "s3-endpoint", "bucket"]);
    const replication = positiveInteger(values.replication, "--replication", 3);
    if (![1, 3].includes(replication)) throw new Error("--replication must be 1 or 3");
    const rpcSecret = process.env.CHEESEX_STORAGE_RPC_SECRET || "";
    if (!/^[a-f0-9]{64}$/i.test(rpcSecret)) {
      throw new Error("set CHEESEX_STORAGE_RPC_SECRET to a 64-character hex value before creating a pool");
    }
    const endpoint = new URL(values["s3-endpoint"]);
    const localHTTP = endpoint.protocol === "http:" &&
      ["localhost", "127.0.0.1", "[::1]", "::1"].includes(endpoint.hostname);
    if (endpoint.protocol !== "https:" && !localHTTP) {
      throw new Error("--s3-endpoint must use HTTPS (HTTP is allowed only for loopback development)");
    }
    const payload = {
      name: values.name,
      replication_factor: replication,
      s3_endpoint: values["s3-endpoint"],
      s3_bucket: values.bucket,
      s3_region: values.region || "garage",
      rpc_secret: rpcSecret
    };
    print(await storageRequest("/v1/storage/pools", { method: "POST", body: JSON.stringify(payload) }));
    return;
  }

  if (subcommand === "invites" && rest[0] === "create") {
    const values = parseFlags(rest.slice(1),
      ["pool", "provider", "zone", "rpc-address", "capacity", "expires"],
      ["pool", "provider", "zone", "rpc-address", "capacity"]);
    const capacity = positiveInteger(values.capacity, "--capacity");
    const expires = values.expires ? positiveInteger(values.expires, "--expires", 1440) : 60;
    if (expires < 5) throw new Error("--expires must be between 5 and 1440 minutes");
    const payload = {
      provider_id: values.provider,
      zone: values.zone,
      rpc_address: values["rpc-address"],
      capacity_bytes: capacity,
      expires_minutes: expires
    };
    const pool = encodeURIComponent(values.pool);
    print(await storageRequest("/v1/storage/pools/" + pool + "/invites", {
      method: "POST", body: JSON.stringify(payload)
    }));
    return;
  }

  if (subcommand === "layout" && rest[0] === "show") {
    const values = parseFlags(rest.slice(1), ["pool"], ["pool"]);
    print(await storageRequest("/v1/storage/pools/" + encodeURIComponent(values.pool) + "/layout"));
    return;
  }

  if (subcommand === "layout" && rest[0] === "applied") {
    const values = parseFlags(rest.slice(1), ["pool", "version"], ["pool", "version"]);
    const version = positiveInteger(values.version, "--version");
    print(await storageRequest("/v1/storage/pools/" + encodeURIComponent(values.pool) + "/layout/applied", {
      method: "POST", body: JSON.stringify({ version })
    }));
    return;
  }

  if (subcommand === "credentials" && rest[0] === "set") {
    const values = parseFlags(rest.slice(1), ["pool", "provider"], ["pool", "provider"]);
    const accessKey = process.env.CHEESEX_STORAGE_S3_ACCESS_KEY || "";
    const secretKey = process.env.CHEESEX_STORAGE_S3_SECRET_KEY || "";
    if (accessKey.length < 3 || accessKey.length > 128 || secretKey.length < 16 || secretKey.length > 256) {
      throw new Error("set CHEESEX_STORAGE_S3_ACCESS_KEY and CHEESEX_STORAGE_S3_SECRET_KEY before provisioning a member");
    }
    const endpoint = "/v1/storage/pools/" + encodeURIComponent(values.pool) +
      "/members/" + encodeURIComponent(values.provider) + "/credentials";
    print(await storageRequest(endpoint, {
      method: "POST",
      body: JSON.stringify({ s3_access_key: accessKey, s3_secret_key: secretKey })
    }));
    return;
  }

  throw new Error("unknown Storage command; run 'cheesex storage help'");
}

async function main() {
  const [command, subcommand, ...rest] = args;
  if (!command || command === "help" || command === "--help" || command === "-h") { help(); return; }
  if (command === "version" || command === "--version" || command === "-v") { console.log(pkg.version); return; }
  if (command === "update-self" && !subcommand) {
    console.log("Updating CheeseX CLI to the latest " + pkg.name + " release...");
    const isWindows = process.platform === "win32";
    const result = spawnSync(isWindows ? "npm.cmd" : "npm", ["install", "--global", pkg.name + "@latest"], { stdio: "inherit", shell: isWindows });
    if (result.error) throw new Error("Could not start npm: " + result.error.message);
    if (result.status !== 0) throw new Error("npm update failed (exit code " + result.status + "). Check that npm is installed and the package is available.");
    console.log("CheeseX CLI update completed."); return;
  }
  if (command === "api" && subcommand === "status") { print(await request("/health")); return; }
  if (command === "node" && subcommand === "status") { print(await request("/v1/node/capacity", nodeBase)); return; }
  if (command === "providers" && subcommand === "list") { print(await request("/v1/providers")); return; }
  if (command === "services" && !subcommand) { print(await request("/v1/platform/services")); return; }
  if (command === "storage") { await runStorage(subcommand, rest); return; }
  if ((command === "containers" || command === "servers") && subcommand) {
    const plural = command;
    if (subcommand === "list" && rest.length === 0) { print(await request("/v1/" + plural, nodeBase)); return; }
    if (subcommand === "create") {
      const payload = parseCreate(rest);
      print(await request("/v1/" + plural, nodeBase, { method: "POST", body: JSON.stringify(payload) })); return;
    }
    if (["start", "stop", "restart"].includes(subcommand) && rest.length === 1) {
      print(await request("/v1/" + plural + "/" + encodeURIComponent(rest[0]) + "/" + subcommand, nodeBase, { method: "POST" })); return;
    }
    if (subcommand === "delete" && rest.length === 1) {
      print(await request("/v1/" + plural + "/" + encodeURIComponent(rest[0]), nodeBase, { method: "DELETE" })); return;
    }
  }
  console.error("Unknown command: " + args.join(" ") + "\nRun 'cheesex help' for usage.");
  process.exitCode = 2;
}

main().catch(error => { console.error("CheeseX: " + error.message); process.exitCode = 1; });
