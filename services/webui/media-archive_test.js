import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { mountMediaArchive } from "./media-archive.js";
import { beforeEach, test } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);
const settle = () => new Promise((resolve) => setTimeout(resolve, 0));
const button = (root, label) => root.querySelectorAll("button").find((node) => node.textContent === label);

function setup({ search = "" } = {}) {
  let snapshot = { objects: [], bytes: 0 };
  const calls = [], paths = [], followed = [];
  const finish = new Set();
  const api = { request: async (path, options = {}) => {
    calls.push({ path, ...options });
    if (path.endsWith("/scan")) return { ok: true, status: 202, body: { operation_id: "scan-1" } };
    if (path.endsWith("/cleanup-preview")) return { ok: true, status: 200, body: { candidates: [{ episode_id: "old", title: "Old episode", name: "show/old.mp3", size: 5, sha256: "checksum" }], bytes: 5, warning: "Preview only; no files are deleted here." } };
    return { ok: true, status: 200, body: snapshot };
  } };
  const shell = mount("ps-app-shell"), states = createStateView({ shell, location: { pathname: "/app/media-archive", search } });
  const view = mountMediaArchive({ api, states, feeds: { load: async () => ({ ok: true, body: { feeds: [{ id: "show", title: "Show" }] } }) },
    operations: { track: (...args) => followed.push(args), onFinish: (fn) => { finish.add(fn); return () => finish.delete(fn); } }, search, replace: (path) => paths.push(path) });
  shell.stage.append(view.page);
  return { page: view.page, calls, paths, followed, view, complete: () => {
    snapshot = { objects: [{ name: "show/old.mp3", size: 5, sha256: "checksum" }], bytes: 5, scanned_at: "2026-12-12T00:00:00Z" };
    for (const fn of finish) fn();
  } };
}

test("the scan is tracked and only a completed inventory shows checksums", async () => {
  const { page, followed, complete } = setup();
  await settle();
  assert.match(page.textContent, /No completed inventory/);
  button(page, "Scan checksums").click();
  await settle();
  assert.deepEqual(followed, [["scan-1", "Scan storage checksums"]]);
  assert.match(page.textContent, /previous inventory stays/);
  complete(); await settle();
  assert.match(page.textContent, /show\/old.mp3/);
  assert.match(page.textContent, /checksum/);
});

test("cleanup is a preview without a destructive request or button", async () => {
  const { page, calls } = setup({ search: "?feed=show" });
  await settle();
  assert.ok(calls.some((call) => call.path === "/api/v1/feeds/show/archive/cleanup-preview"));
  assert.match(page.textContent, /Old episode/);
  assert.match(page.textContent, /no files are deleted/);
  assert.equal(calls.some((call) => call.method), false);
  assert.equal(page.querySelectorAll("button").some((node) => /delete|apply cleanup/i.test(node.textContent)), false);
});

test("inventory search stays in the URL and unmount stops refreshes", async () => {
  const { page, paths, complete, calls, view } = setup();
  await settle(); complete(); await settle();
  const input = page.querySelector('input[type="search"]'); input.value = "missing"; input.dispatchEvent(new Event("input"));
  assert.deepEqual(paths, ["?q=missing"]);
  assert.match(page.textContent, /No matching objects/);
  view.unmount(); const before = calls.length; complete(); await settle();
  assert.equal(calls.length, before);
});
