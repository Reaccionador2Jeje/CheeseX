import test from "node:test";
import assert from "node:assert/strict";
import worker from "../cloudflare/worker/src/index.js";

test("public health endpoint identifies the control plane", async () => {
  const response = await worker.fetch(new Request("https://cheesex.test/health"), {});
  assert.equal(response.status, 200);
  const body = await response.json();
  assert.equal(body.status, "ok");
  assert.equal(body.service, "cheesex-control-plane");
});

test("service catalog is available", async () => {
  const response = await worker.fetch(new Request("https://cheesex.test/v1/platform/services"), {});
  assert.equal(response.status, 200);
  const body = await response.json();
  assert.ok(body.services.some((service) => service.id === "containers"));
  assert.ok(body.services.some((service) => service.id === "compute"));
});

test("dashboard is served at the root", async () => {
  const response = await worker.fetch(new Request("https://cheesex.test/"), {});
  assert.equal(response.status, 200);
  assert.match(response.headers.get("content-type"), /text\/html/);
  assert.match(await response.text(), /CheeseX Cloud/);
});

test("unknown routes return JSON 404", async () => {
  const response = await worker.fetch(new Request("https://cheesex.test/not-found"), {});
  assert.equal(response.status, 404);
  assert.deepEqual(await response.json(), { error: "not found" });
});

test("OPTIONS supports browser API preflight", async () => {
  const response = await worker.fetch(new Request("https://cheesex.test/v1/providers", { method: "OPTIONS" }), {});
  assert.equal(response.status, 204);
  assert.equal(response.headers.get("access-control-allow-origin"), "*");
});

test("static site requests are redirected to provider-owned node storage", async () => {
  const response = await worker.fetch(new Request("https://cheesex.test/sites/demo/"), {});
  assert.equal(response.status, 410);
  assert.match(await response.text(), /provider's CheeseX Node Storage/);
});

test("static uploads are no longer accepted by the control plane", async () => {
  const response = await worker.fetch(new Request("https://cheesex.test/v1/hosting/sites/demo/files/index.html", { method: "PUT" }), {});
  assert.equal(response.status, 410);
  const body = await response.json();
  assert.equal(body.code, "NODE_STORAGE_REQUIRED");
});

test("CXVI Linux job creation requires its dedicated control-plane token", async () => {
  const response = await worker.fetch(new Request("https://cheesex.test/v1/cxvi/linux/jobs", {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({
      tower_id: "123e4567-e89b-12d3-a456-426614174000",
      distro: "ubuntu",
      cpu_milli: 1000,
      memory_mib: 512
    })
  }), { DB: {} });
  assert.equal(response.status, 401);
  assert.deepEqual(await response.json(), { error: "CXVI authorization required" });
});

test("CXVI Linux provider job claim requires provider credentials", async () => {
  const response = await worker.fetch(new Request("https://cheesex.test/v1/providers/123e4567-e89b-12d3-a456-426614174000/cxvi/linux-jobs/claim", {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: "{}"
  }), { DB: {} });
  assert.equal(response.status, 401);
  assert.deepEqual(await response.json(), { error: "invalid provider credentials" });
});
