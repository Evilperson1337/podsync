import { createApi } from "./api.js";
import { fromOutcome } from "./states.js";
import { test } from "node:test";
import assert from "node:assert/strict";

// fakeFetch answers every request with respond(path, init) and records what was sent.
function fakeFetch(respond) {
  const calls = [];
  const fetch = async (path, init) => {
    calls.push({ path, ...init });
    return respond(path, init);
  };
  return { calls, fetch };
}

const json = (status, body, headers = {}) =>
  new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { "Content-Type": "application/json", ...headers } });

test("a read sends no write header and returns the parsed body", async () => {
  const { calls, fetch } = fakeFetch(() => json(200, [{ id: "a" }]));
  const outcome = await createApi({ fetch }).request("/api/v1/feeds");
  assert.deepEqual(outcome, { status: 200, method: "GET", ok: true, body: [{ id: "a" }], retryAfter: null });
  assert.equal(calls[0].credentials, "same-origin");
  assert.equal(calls[0].headers.Accept, "application/json");
  assert.equal(calls[0].headers["X-Podsync-Admin"], undefined);
  assert.equal(fromOutcome(outcome), null);
});

test("every state-changing method carries the admin header", async () => {
  const { calls, fetch } = fakeFetch(() => new Response(null, { status: 204 }));
  const api = createApi({ fetch });
  for (const method of ["post", "PUT", "PATCH", "DELETE"]) await api.request("/api/v1/session", { method });
  assert.deepEqual(
    calls.map((c) => [c.method, c.headers["X-Podsync-Admin"]]),
    [["POST", "1"], ["PUT", "1"], ["PATCH", "1"], ["DELETE", "1"]],
  );
});

test("a plain object body is sent as JSON; FormData is sent as it is", async () => {
  const { calls, fetch } = fakeFetch(() => json(200, {}));
  const api = createApi({ fetch });
  await api.request("/api/config", { method: "PUT", body: { title: "x" }, headers: { "If-Match": "12" } });
  assert.equal(calls[0].body, '{"title":"x"}');
  assert.equal(calls[0].headers["Content-Type"], "application/json");
  assert.equal(calls[0].headers["If-Match"], "12");
  const form = new FormData();
  await api.request("/api/upload", { method: "POST", body: form });
  assert.equal(calls[1].body, form);
  assert.equal(calls[1].headers["Content-Type"], undefined);
});

test("an HTTP error is an outcome, not an exception", async () => {
  const body = { error: { kind: "internal", message: "Storage write failed." }, correlation_id: "c-9" };
  const { fetch } = fakeFetch(() => json(500, body));
  const outcome = await createApi({ fetch }).request("/api/v1/feeds");
  assert.equal(outcome.ok, false);
  assert.deepEqual(fromOutcome(outcome), { kind: "failure", message: "Storage write failed.", correlationId: "c-9", retryable: true });
});

test("a lost connection is status 0, read as offline", async () => {
  const { fetch } = fakeFetch(() => {
    throw new TypeError("Failed to fetch");
  });
  const outcome = await createApi({ fetch }).request("/api/v1/feeds/a/config", { method: "PATCH", body: { x: 1 } });
  assert.deepEqual(outcome, { status: 0, method: "PATCH", ok: false, body: null, retryAfter: null });
  assert.equal(fromOutcome(outcome).kind, "offline");
});

test("an aborted request rejects, since nobody waits for it", async () => {
  const { fetch } = fakeFetch(() => {
    throw new DOMException("aborted", "AbortError");
  });
  await assert.rejects(createApi({ fetch }).request("/api/v1/feeds"), { name: "AbortError" });
});

test("Retry-After is read in seconds or as a date", async () => {
  const maintenance = { error: { kind: "unavailable", message: "m", maintenance: true }, correlation_id: "c" };
  for (const [header, want] of [["120", 120], [new Date(Date.now() + 30_000).toUTCString(), 30], ["soon", null]]) {
    const { fetch } = fakeFetch(() => json(503, maintenance, { "Retry-After": header }));
    const outcome = await createApi({ fetch }).request("/api/v1/feeds");
    assert.ok(want === null ? outcome.retryAfter === null : Math.abs(outcome.retryAfter - want) <= 1, `${header} → ${outcome.retryAfter}`);
  }
});

test("a body that is not JSON reads as null", async () => {
  const { fetch } = fakeFetch(() => new Response("<html>", { status: 502, headers: { "Content-Type": "text/html" } }));
  const outcome = await createApi({ fetch }).request("/api/v1/feeds");
  assert.equal(outcome.body, null);
  assert.equal(fromOutcome(outcome).message, "Something went wrong.");
});

test("every 401 tells the shell, whoever asked", async () => {
  let told = 0;
  const { fetch } = fakeFetch((path) => (path === "/api/me" ? json(200, { user: "ana" }) : json(401, { error: { kind: "unauthenticated" } })));
  const api = createApi({ fetch, onUnauthorized: () => told++ });
  await api.request("/api/me");
  assert.equal(told, 0);
  const outcome = await api.request("/api/v1/feeds");
  assert.equal(told, 1);
  assert.equal(fromOutcome(outcome).kind, "auth");
});
