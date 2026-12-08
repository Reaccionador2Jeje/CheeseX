import test from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";

const cli = new URL("../bin/cheesex.js", import.meta.url);

test("prints version", () => {
  const result = spawnSync(process.execPath, [cli.pathname, "--version"], { encoding: "utf8" });
  assert.equal(result.status, 0);
  assert.match(result.stdout.trim(), /^0\.1\.1$/);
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
