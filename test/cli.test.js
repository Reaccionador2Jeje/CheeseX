import test from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { resolveNativeTarget } from "../lib/native-target.js";
import { chmod, copyFile, mkdtemp, mkdir, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";

const cli = fileURLToPath(new URL("../bin/cheesex.js", import.meta.url));
const mockFetch = fileURLToPath(new URL("../test-support/cli-mock-fetch.js", import.meta.url));
const packageJson = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8"));

function runCLI(args, env = {}, withMock = false) {
  const commandArgs = withMock ? ["--import", mockFetch, cli, ...args] : [cli, ...args];
  return spawnSync(process.execPath, commandArgs, {
    encoding: "utf8",
    env: { ...process.env, ...env }
  });
}

test("prints version", () => {
  const result = runCLI(["--version"]);
  assert.equal(result.status, 0);
  assert.equal(result.stdout.trim(), packageJson.version);
});

test("shows help including Storage operator commands", () => {
  const result = runCLI(["help"]);
  assert.equal(result.status, 0);
  assert.match(result.stdout, /providers list/);
  assert.match(result.stdout, /containers create/);
  assert.match(result.stdout, /servers create/);
  assert.match(result.stdout, /storage pools create/);
  assert.match(result.stdout, /storage layout applied/);
  assert.match(result.stdout, /CHEESEX_STORAGE_TOKEN/);
  assert.match(result.stdout, /CHEESEX_API_URL/);
});

test("rejects unknown commands", () => {
  const result = runCLI(["not-a-command"]);
  assert.equal(result.status, 2);
  assert.match(result.stderr, /Unknown command/);
});

test("requires an operator token before making Storage requests", () => {
  const result = runCLI(["storage", "pools", "list"]);
  assert.equal(result.status, 1);
  assert.match(result.stderr, /CHEESEX_STORAGE_TOKEN/);
});

test("creates a pool using the RPC secret from the environment", () => {
  const rpcSecret = "a".repeat(64);
  const result = runCLI([
    "storage", "pools", "create",
    "--name", "test-pool",
    "--replication", "3",
    "--s3-endpoint", "https://garage.example.test",
    "--bucket", "cheesex-assets",
    "--region", "garage"
  ], {
    CHEESEX_API_URL: "https://control.example.test",
    CHEESEX_STORAGE_TOKEN: "operator-token",
    CHEESEX_STORAGE_RPC_SECRET: rpcSecret
  }, true);
  assert.equal(result.status, 0, result.stderr);
  const response = JSON.parse(result.stdout);
  assert.equal(response.path, "/v1/storage/pools");
  assert.equal(response.method, "POST");
  assert.equal(response.operator_authorized, true);
  assert.equal(response.rpc_secret_matches_env, true);
  assert.equal(result.stdout.includes(rpcSecret), false);
});

test("creates invitations and confirms layout versions", () => {
  const env = {
    CHEESEX_API_URL: "https://control.example.test",
    CHEESEX_STORAGE_TOKEN: "operator-token"
  };
  const invite = runCLI([
    "storage", "invites", "create",
    "--pool", "pool-id",
    "--provider", "provider-id",
    "--zone", "south-america-1",
    "--rpc-address", "[2001:db8::1]:3901",
    "--capacity", "100000000000",
    "--expires", "90"
  ], env, true);
  assert.equal(invite.status, 0, invite.stderr);
  assert.equal(JSON.parse(invite.stdout).path, "/v1/storage/pools/pool-id/invites");
  assert.equal(JSON.parse(invite.stdout).operator_authorized, true);

  const applied = runCLI([
    "storage", "layout", "applied", "--pool", "pool-id", "--version", "2"
  ], env, true);
  assert.equal(applied.status, 0, applied.stderr);
  const response = JSON.parse(applied.stdout);
  assert.equal(response.path, "/v1/storage/pools/pool-id/layout/applied");
  assert.equal(response.version, 2);
});

test("provisions per-provider S3 credentials from environment variables", () => {
  const secret = "s".repeat(48);
  const result = runCLI([
    "storage", "credentials", "set",
    "--pool", "pool-id",
    "--provider", "provider-id"
  ], {
    CHEESEX_API_URL: "https://control.example.test",
    CHEESEX_STORAGE_TOKEN: "operator-token",
    CHEESEX_STORAGE_S3_ACCESS_KEY: "provider-access-key",
    CHEESEX_STORAGE_S3_SECRET_KEY: secret
  }, true);
  assert.equal(result.status, 0, result.stderr);
  const response = JSON.parse(result.stdout);
  assert.equal(response.path, "/v1/storage/pools/pool-id/members/provider-id/credentials");
  assert.equal(response.s3_secret_matches_env, true);
  assert.equal(result.stdout.includes(secret), false);
});

test("maps native targets consistently on Linux, desktop OSes and Termux", () => {
  assert.deepEqual(resolveNativeTarget("linux", "x64", {}), { platform: "linux", arch: "amd64" });
  assert.deepEqual(resolveNativeTarget("linux", "arm64", {}), { platform: "linux", arch: "arm64" });
  assert.deepEqual(resolveNativeTarget("linux", "arm64", { TERMUX_VERSION: "0.118" }), { platform: "android", arch: "arm64" });
  assert.deepEqual(resolveNativeTarget("linux", "arm64", { PREFIX: "/data/data/com.termux/files/usr" }), { platform: "android", arch: "arm64" });
  assert.deepEqual(resolveNativeTarget("android", "arm64", {}), { platform: "android", arch: "arm64" });
  assert.deepEqual(resolveNativeTarget("darwin", "arm64", {}), { platform: "darwin", arch: "arm64" });
  assert.deepEqual(resolveNativeTarget("win32", "x64", {}), { platform: "windows", arch: "amd64" });
  assert.equal(resolveNativeTarget("android", "x64", {}), null);
  assert.equal(resolveNativeTarget("freebsd", "x64", {}), null);
});

test("cheesex-node wrapper launches the binary for the detected platform", { skip: process.platform !== "linux" }, async () => {
  const temp = await mkdtemp(path.join(os.tmpdir(), "cheesex-node-wrapper-"));
  try {
    const binDir = path.join(temp, "bin");
    const libDir = path.join(temp, "lib");
    const vendorDir = path.join(temp, "vendor");
    await Promise.all([
      mkdir(binDir, { recursive: true }),
      mkdir(libDir, { recursive: true }),
      mkdir(vendorDir, { recursive: true })
    ]);
    await copyFile(new URL("../bin/cheesex-node.js", import.meta.url), path.join(binDir, "cheesex-node.js"));
    await copyFile(new URL("../lib/native-target.js", import.meta.url), path.join(libDir, "native-target.js"));

    const target = resolveNativeTarget(process.platform, process.arch, process.env);
    const binary = path.join(vendorDir, `cheesex-node-${target.platform}-${target.arch}`);
    await writeFile(binary, "#!/bin/sh\nprintf 'CHEESEX_NODE_OK:%s\\n' \"$1\"\n", { mode: 0o755 });
    await chmod(binary, 0o755);

    const result = spawnSync(process.execPath, [path.join(binDir, "cheesex-node.js"), "version"], {
      encoding: "utf8",
      env: { ...process.env, TERMUX_VERSION: "" }
    });
    assert.equal(result.status, 0, result.stderr);
    assert.match(result.stdout, /CHEESEX_NODE_OK:version/);
  } finally {
    await rm(temp, { recursive: true, force: true });
  }
});

test("NPM install automatically downloads and verifies the matching native node", () => {
  assert.equal(packageJson.scripts.postinstall, "node scripts/install-node.js");
  assert.ok(packageJson.files.includes("bin/"));
  assert.ok(packageJson.files.includes("scripts/"));
  assert.ok(packageJson.files.includes("lib/"));

  const installer = readFileSync(new URL("../scripts/install-node.js", import.meta.url), "utf8");
  assert.match(installer, /releases\/download\/v\$\{packageJson\.version\}/);
  assert.match(installer, /createHash\("sha256"\)/);
  assert.match(installer, /SHA-256 verification failed/);
});
