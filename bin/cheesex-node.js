#!/usr/bin/env node
import { spawnSync } from "node:child_process";
import { access } from "node:fs/promises";
import { constants } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { resolveNativeTarget } from "../lib/native-target.js";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const target = resolveNativeTarget(process.platform, process.arch, process.env);

if (!target) {
  console.error(`Unsupported platform: ${process.platform}/${process.arch}`);
  process.exit(1);
}

const ext = process.platform === "win32" ? ".exe" : "";
const binary = path.join(root, "vendor", `cheesex-node-${target.platform}-${target.arch}${ext}`);

async function ensureBinary() {
  try {
    await access(binary, constants.X_OK);
    return true;
  } catch {
    console.error("CheeseX: native binary missing; attempting a verified repair...");
  }

  const installer = path.join(root, "scripts", "install-node.js");
  const repair = spawnSync(process.execPath, [installer], { stdio: "inherit" });
  if (repair.error) {
    console.error(`Could not run the CheeseX installer: ${repair.error.message}`);
    return false;
  }
  if (repair.status !== 0) return false;

  try {
    await access(binary, constants.X_OK);
    return true;
  } catch {
    console.error("CheeseX: installer finished but the native executable is still missing.");
    return false;
  }
}

if (!(await ensureBinary())) {
  console.error("Repair the NPM installation after the matching CheeseX GitHub Release is published.");
  process.exit(1);
}

const result = spawnSync(binary, process.argv.slice(2), { stdio: "inherit" });
if (result.error) {
  console.error(`Could not start CheeseX Node: ${result.error.message}`);
  process.exit(1);
}
process.exit(result.status ?? 1);
