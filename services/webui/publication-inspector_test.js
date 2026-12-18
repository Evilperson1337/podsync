import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { mountPublicationInspector, revisionLabel } from "./publication-inspector.js";
import { beforeEach, test } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);
const settle = () => new Promise((resolve) => setTimeout(resolve, 0));
const button = (root, label) => root.querySelectorAll("button").find((node) => node.textContent === label);
const revision = (id, content = "<rss/>") => ({ id, state: "published", kind: "rss", feed_id: "show", content, created_at: "2026-12-12T00:00:00Z", sha256: `hash-${id}` });

function setup({ search = "", revisions = [revision(2), revision(1)], probe = { ok: true, status: 200, body: { status: 200, bytes: 12, content_type: "application/rss+xml", sha256: "response-hash" } } } = {}) {
  const calls = [];
  const paths = [];
  const api = { request: async (path, options = {}) => {
    calls.push({ path, ...options });
    if (path.includes("/compare?")) return { ok: true, status: 200, body: { before: revision(1), after: revision(2), changed: true, removed: "before", added: "<script>inert</script>" } };
    if (path.includes("?kind=")) return { ok: true, status: 200, body: { revisions, token: "t-revisions" } };
    if (path.endsWith("/rebuild")) return { ok: true, status: 200, body: { rebuilt: true } };
    if (path.endsWith("/probe")) return probe;
    return { ok: true, status: 200, body: revision(1) };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/publication-inspector/show", search: "" } });
  const view = mountPublicationInspector({ api, states, feeds: { load: async () => ({ ok: true, body: { feeds: [{ id: "show", title: "Show", rss_url: "https://pods.example/show.xml" }] } }) }, params: { feedId: "show" }, search, replace: (path) => paths.push(path) });
  shell.stage.append(view.page);
  return { page: view.page, calls, paths };
}

test("inspector compares selected revisions and renders XML as inert text", async () => {
  const { page, calls, paths } = setup();
  await settle();
  assert.ok(calls.some((call) => call.path.includes("compare?before=1&after=2")));
  assert.match(page.textContent, /Publication bytes changed/);
  assert.match(page.textContent, /<script>inert<\/script>/);
  assert.equal(page.querySelector("script"), null);
  assert.equal(paths[0], "?before=1&after=2");
});

test("rebuild requires confirmation and names just the selected feed", async () => {
  const { page, calls } = setup();
  await settle();
  button(page, "Rebuild this feed's RSS").click();
  assert.equal(calls.filter((call) => call.method).length, 0);
  button(page, "Confirm rebuild").click();
  await settle();
  assert.deepEqual(calls.find((call) => call.path.endsWith("/rebuild")), { path: "/api/v1/feeds/show/publications/rebuild", method: "POST", body: { confirmed: true, token: "t-revisions" } });
  assert.match(page.textContent, /No other feed or OPML was rebuilt/);
});

test("a probe displays response facts and policy refusals use the shared error view", async () => {
  const { page, calls } = setup();
  await settle();
  page.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
  await settle();
  assert.deepEqual(calls.find((call) => call.path.endsWith("/probe")).body, { url: "https://pods.example/show.xml" });
  assert.match(page.textContent, /HTTP 200/);
  assert.match(page.textContent, /response-hash/);
});

test("a blocked probe shows the policy reason", async () => {
  const { page } = setup({ probe: { ok: false, status: 422, body: { error: { message: "This probe destination is blocked by the deployment's outbound policy." } } } });
  await settle();
  page.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
  await settle();
  assert.match(page.textContent, /outbound policy/);
});

test("empty revisions and interrupted publications are labelled honestly", async () => {
  const { page } = setup({ revisions: [] });
  await settle();
  assert.match(page.textContent, /No retained revisions/);
  assert.match(revisionLabel({ ...revision(1), state: "staged" }), /Outcome unknown/);
});

test("a link to one revision stays in the single-revision view", async () => {
  const { calls, paths } = setup({ search: "?after=1" });
  await settle();
  assert.ok(calls.some((call) => call.path === "/api/v1/publications/1"));
  assert.equal(calls.some((call) => call.path.includes("/compare?")), false);
  assert.deepEqual(paths, ["?after=1"]);
});

// PUB-01: the inspector reports what the server answered and never claims that podcast apps or
// subscribers received or synced the revision.
test("after a rebuild and a probe nothing claims that podcast apps synced", async () => {
  const { page } = setup();
  await settle();
  button(page, "Rebuild RSS")?.click();
  await settle();
  button(page, "Rebuild")?.click();
  await settle();
  page.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
  await settle();
  assert.match(page.textContent, /HTTP 200/);
  assert.doesNotMatch(page.textContent, /\b(subscribers?|podcast apps?|clients?)\b[^.]*\b(received|synced|updated|notified|have)\b/i);
  assert.doesNotMatch(page.textContent, /\bdelivered to\b/i);
});
