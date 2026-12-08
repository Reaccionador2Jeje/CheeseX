import test from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import path from "node:path";

const cli = new URL("../bin/cheesex.js", import.meta.url);
const packageJson = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8"));

test("prints version", () => {
  const result = spawnSync(process.execPath, [cli.pathname, "--version"], { encoding: "utf8" });
  assert.equal(result.status, 0);
  assert.equal(result.stdout.trim(), packageJson.version);
});

test("shows help", () => {
  const result = spawnSync(process.execPath, [cli.pathname, "help"], { encoding: "utf8" });
  assert.equal(result.status, 0);
  assert.match(result.stdout, /providers list/);
  assert.match(result.stdout, /containers create/);
  assert.match(result.stdout, /servers create/);
  assert.match(result.stdout, /CHEESEX_API_URL/);
});

test("rejects unknown commands", () => {
  const result = spawnSync(process.execPath, [cli.pathname, "not-a-command"], { encoding: "utf8" });
  assert.equal(result.status, 2);
  assert.match(result.stderr, /Unknown command/);
});
