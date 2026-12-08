#!/usr/bin/env node
import { readFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import path from "node:path";
import { spawnSync } from "node:child_process";

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const pkg = JSON.parse(await readFile(path.join(packageRoot, "package.json"), "utf8"));
const args = process.argv.slice(2);
const apiBase = (process.env.CHEESEX_API_URL || "https://cheesex-control-plane.cristopheriguaran-7.workers.dev").replace(/\/$/, "");

function help() {
  console.log(`CheeseX CLI ${pkg.version}

Usage:
  cheesex <command>

Commands:
  version, --version       Print CLI version
  update-self              Update the global CheeseX CLI installation
  help                     Show help
  api status               Check the configured CheeseX Control Plane
  node status              Show local node capacity from the Control Plane
  providers list           List enrolled infrastructure providers
  services                 List available CheeseX cloud services

Configuration:
  CHEESEX_API_URL          Control Plane URL (default: https://cheesex-control-plane.cristopheriguaran-7.workers.dev)

Examples:
  CHEESEX_API_URL=https://cloud.example.com cheesex providers list
`);
}

async function request(endpoint) {
  let response;
  try {
    response = await fetch(new URL(endpoint, apiBase), {
      headers: { accept: "application/json" },
      signal: AbortSignal.timeout(5000)
    });
  } catch (error) {
    throw new Error(`Cannot reach CheeseX Control Plane at ${apiBase}: ${error.message}`);
  }
  const body = await response.text();
  let data;
  try { data = body ? JSON.parse(body) : {}; }
  catch { data = { message: body }; }
  if (!response.ok) {
    throw new Error(data.error || data.message || `HTTP ${response.status}`);
  }
  return data;
}

function print(value) {
  console.log(JSON.stringify(value, null, 2));
}

async function main() {
  const [command, subcommand] = args;
  if (!command || command === "help" || command === "--help" || command === "-h") {
    help();
    return;
  }
  if (command === "version" || command === "--version" || command === "-v") {
    console.log(pkg.version);
    return;
  }
  if (command === "update-self" && !subcommand) {
    console.log(`Updating CheeseX CLI to the latest ${pkg.name} release...`);
    const isWindows = process.platform === "win32";
    const result = spawnSync(isWindows ? "npm.cmd" : "npm", ["install", "--global", `${pkg.name}@latest`], {
      stdio: "inherit",
      shell: isWindows
    });
    if (result.error) throw new Error(`Could not start npm: ${result.error.message}`);
    if (result.status !== 0) {
      throw new Error(`npm update failed${result.status === null ? "" : ` (exit code ${result.status})`}. Check that npm is installed and the package is available in the registry.`);
    }
    console.log("CheeseX CLI update completed.");
    return;
  }
  if (command === "api" && subcommand === "status") {
    print(await request("/health"));
    return;
  }
  if (command === "node" && subcommand === "status") {
    print(await request("/v1/node/capacity"));
    return;
  }
  if (command === "providers" && subcommand === "list") {
    print(await request("/v1/providers"));
    return;
  }
  if (command === "services" && !subcommand) {
    print(await request("/v1/platform/services"));
    return;
  }
  console.error(`Unknown command: ${args.join(" ")}\nRun 'cheesex help' for usage.`);
  process.exitCode = 2;
}

main().catch(error => {
  console.error(`CheeseX: ${error.message}`);
  process.exitCode = 1;
});
