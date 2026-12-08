#!/usr/bin/env node
import { spawnSync } from "node:child_process";
import { access } from "node:fs/promises";
import { constants } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const platform = ({ win32: "windows", darwin: "darwin", linux: "linux" })[process.platform];
const arch = ({ x64: "amd64", arm64: "arm64" })[process.arch];
const ext = process.platform === "win32" ? ".exe" : "";
if (!platform || !arch) {
  console.error(`Unsupported platform: ${process.platform}/${process.arch}`);
  process.exit(1);
}
const binary = path.join(root, "vendor", `cheesex-node-${platform}-${arch}${ext}`);
try {
  await access(binary, constants.F_OK);
} catch {
  console.error("CheeseX Node binary is missing. Reinstall with: npm install --global cheesex-cli");
  process.exit(1);
}
const result = spawnSync(binary, process.argv.slice(2), { stdio: "inherit" });
if (result.error) {
  console.error(`Could not start CheeseX Node: ${result.error.message}`);
  process.exit(1);
}
process.exit(result.status ?? 1);
