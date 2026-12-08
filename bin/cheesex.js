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

Local node workloads (requires cheesex-node serve and Docker):
  node status              Show local node capacity
  containers list          List CheeseX containers
  containers create <name> <image> [--cpu 1] [--memory 512] [--port 80:8080/tcp]
  containers start <id>    Start a container
  containers stop <id>     Stop a container
  containers restart <id>  Restart a container
  containers delete <id>   Delete a container
  servers list             List logical CheeseX servers
  servers create <name> <image> [--cpu 1] [--memory 512] [--port 80:8080/tcp]
  servers start|stop|restart|delete <id>

Other:
  version, --version       Print CLI version
  update-self              Update the global CheeseX CLI installation
  help                     Show help

Configuration:
  CHEESEX_API_URL          Control Plane URL
  CHEESEX_NODE_API_URL     Local node API (default: http://127.0.0.1:9780)
`);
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

async function main() {
  const [command, subcommand, ...rest] = args;
  if (!command || command === "help" || command === "--help" || command === "-h") { help(); return; }
  if (command === "version" || command === "--version" || command === "-v") { console.log(pkg.version); return; }
  if (command === "update-self" && !subcommand) {
    console.log(`Updating CheeseX CLI to the latest ${pkg.name} release...`);
    const isWindows = process.platform === "win32";
    const result = spawnSync(isWindows ? "npm.cmd" : "npm", ["install", "--global", `${pkg.name}@latest`], { stdio: "inherit", shell: isWindows });
    if (result.error) throw new Error(`Could not start npm: ${result.error.message}`);
    if (result.status !== 0) throw new Error(`npm update failed (exit code ${result.status}). Check that npm is installed and the package is available.`);
    console.log("CheeseX CLI update completed."); return;
  }
  if (command === "api" && subcommand === "status") { print(await request("/health")); return; }
  if (command === "node" && subcommand === "status") { print(await request("/v1/node/capacity", nodeBase)); return; }
  if (command === "providers" && subcommand === "list") { print(await request("/v1/providers")); return; }
  if (command === "services" && !subcommand) { print(await request("/v1/platform/services")); return; }
  if ((command === "containers" || command === "servers") && subcommand) {
    const plural = command;
    if (subcommand === "list" && rest.length === 0) { print(await request(`/v1/${plural}`, nodeBase)); return; }
    if (subcommand === "create") {
      const payload = parseCreate(rest);
      print(await request(`/v1/${plural}`, nodeBase, { method: "POST", body: JSON.stringify(payload) })); return;
    }
    if (["start", "stop", "restart"].includes(subcommand) && rest.length === 1) {
      print(await request(`/v1/${plural}/${encodeURIComponent(rest[0])}/${subcommand}`, nodeBase, { method: "POST" })); return;
    }
    if (subcommand === "delete" && rest.length === 1) {
      print(await request(`/v1/${plural}/${encodeURIComponent(rest[0])}`, nodeBase, { method: "DELETE" })); return;
    }
  }
  console.error(`Unknown command: ${args.join(" ")}\nRun 'cheesex help' for usage.`);
  process.exitCode = 2;
}

main().catch(error => { console.error(`CheeseX: ${error.message}`); process.exitCode = 1; });
