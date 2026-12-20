import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { mountMediaArchive } from "./media-archive.js";
import { beforeEach, test } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);
const settle = () => new Promise((resolve) => setTimeout(resolve, 0));
const button = (root, label) => root.querySelectorAll("button").find((node) => node.textContent === label);

// PLAN is GET .../archive/cleanup-preview as services/admin/archive_api.go gives it.
const PLAN = { feed_id: "show", candidates: [{ episode_id: "old", title: "Old episode", name: "show/old.mp3", size: 5, sha256: "checksum" }], bytes: 5,
  warning: "Dry run: nothing is deleted until the feed ID is typed to confirm.", token: "t-plan", confirm: "show" };

function setup({ search = "", cleanup = { ok: true, status: 200, body: { deleted: 1, bytes: 5 } }, preview = PLAN } = {}) {
  let snapshot = { objects: [], bytes: 0 };
  let plan = preview;
  const calls = [], paths = [], followed = [], announced = [];
  const finish = new Set();
  const api = { request: async (path, options = {}) => {
    calls.push({ path, ...options });
    if (path.endsWith("/scan")) return { ok: true, status: 202, body: { operation_id: "scan-1" } };
    if (path.endsWith("/cleanup-preview")) return { ok: true, status: 200, body: plan };
    if (path.endsWith("/archive/cleanup")) {
      if (cleanup.ok) plan = { ...PLAN, candidates: [], bytes: 0, token: "t-empty" };
      return cleanup;
    }
    return { ok: true, status: 200, body: snapshot };
  } };
  const shell = mount("ps-app-shell"), states = createStateView({ shell, location: { pathname: "/app/media-archive", search } });
  const view = mountMediaArchive({ api, states, feeds: { load: async () => ({ ok: true, body: { feeds: [{ id: "show", title: "Show" }] } }) },
    operations: { track: (...args) => followed.push(args), onFinish: (fn) => { finish.add(fn); return () => finish.delete(fn); } }, search, replace: (path) => paths.push(path) });
  shell.stage.append(view.page);
  const announce = states.announce;
  states.announce = (text) => { announced.push(text); announce(text); };
  return { page: view.page, calls, paths, followed, announced, view, complete: (overrides = {}) => {
    snapshot = { objects: [{ name: "show/old.mp3", size: 5, sha256: "checksum" }], bytes: 5, scanned_at: "2026-12-12T00:00:00Z", ...overrides };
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

test("storage search stays hidden until a completed inventory is drawn", async () => {
  const { page, complete } = setup();
  await settle();
  const search = page.querySelector('input[type="search"]');
  assert.equal(search.parentNode.hidden, true, "no search before an inventory exists");
  assert.ok(page.querySelector(".ps-media-archive-command"), "migration command has its block class");
  complete();
  await settle();
  assert.equal(search.parentNode.hidden, false, "search appears with a completed inventory");
  assert.ok(page.querySelector('label input[type="search"]'), "the search input stays in the inventory section");
});

// type puts text in the typed confirmation's field as a user would.
function type(page, text) {
  const input = page.querySelector(".ps-typed-confirm input");
  input.value = text;
  input.dispatchEvent(new Event("input"));
}

test("cleanup shows its dry-run plan and deletes only after the feed ID is typed exactly", async () => {
  const { page, calls, announced } = setup({ search: "?feed=show" });
  await settle();
  assert.ok(calls.some((call) => call.path === "/api/v1/feeds/show/archive/cleanup-preview"));
  assert.match(page.textContent, /Old episode/);
  assert.match(page.textContent, /Dry run: nothing is deleted/);
  assert.match(page.querySelector(".ps-typed-confirm label").textContent, /Type show to confirm/);
  const remove = button(page, "Delete 1 files");
  assert.equal(remove.disabled, true, "nothing typed yet");
  for (const near of ["Show", "show ", "sho", "show2"]) {
    type(page, near);
    assert.equal(remove.disabled, true, near);
  }
  page.querySelector(".ps-typed-confirm").dispatchEvent(new Event("submit"));
  await settle();
  assert.equal(calls.some((call) => call.method), false, "a near miss sends nothing");

  type(page, "show");
  assert.equal(remove.disabled, false);
  page.querySelector(".ps-typed-confirm").dispatchEvent(new Event("submit"));
  await settle(); await settle();
  assert.deepEqual(calls.find((call) => call.method === "POST"), { path: "/api/v1/feeds/show/archive/cleanup", method: "POST", body: { token: "t-plan", confirm: "show" } });
  assert.deepEqual(announced, ["Deleted 1 files, 5 bytes."]);
  assert.match(page.textContent, /Nothing to clean up/, "the plan is drawn again after the cleanup");
});

test("a changed plan is refused and drawn again", async () => {
  const conflict = { ok: false, status: 409, method: "POST", body: { error: { kind: "conflict", message: "The plan changed since it was shown. Review it again. Nothing was changed." }, correlation_id: "c-1" } };
  const { page, calls } = setup({ search: "?feed=show", cleanup: conflict });
  await settle();
  type(page, "show");
  page.querySelector(".ps-typed-confirm").dispatchEvent(new Event("submit"));
  await settle(); await settle();
  assert.equal(calls.filter((call) => call.path.endsWith("/cleanup-preview")).length, 2, "the plan is read again");
  assert.match(page.textContent, /Old episode/);
  assert.match(page.textContent, /changed/i, "the refusal is shown");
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

test("findings are listed separately from the object inventory", async () => {
  const { page, complete } = setup();
  await settle();
  complete({
    findings: [
      { kind: "missing", name: "show/gone.mp3", feed_id: "show", episode_id: "old", title: "Gone", reason: "Expected media for this episode is missing from storage." },
      { kind: "shared", name: "show/shared.mp3", feed_id: "show", reason: "Referenced by more than one episode or feed." },
      { kind: "protected", name: "show/keep.mp3", feed_id: "show", reason: "Media of a protected episode is retained." },
      { kind: "staged", name: "show/part.mp3.tmp-1", feed_id: "show", reason: "Temporary staged object from an unfinished publish." },
    ],
    finding_counts: { missing: 1, shared: 1, protected: 1, staged: 1 },
  });
  await settle();
  const findings = page.querySelector('[aria-label="Storage findings"]');
  assert.ok(findings, "findings have their own list");
  for (const name of ["show/gone.mp3", "show/shared.mp3", "show/keep.mp3", "show/part.mp3.tmp-1"]) {
    assert.match(findings.textContent, new RegExp(name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
  }
  assert.match(page.textContent, /1 missing · 1 shared · 1 protected · 1 staged/);
  const inventory = page.querySelector('[aria-label="Storage inventory"]');
  assert.ok(inventory);
  assert.doesNotMatch(inventory.textContent, /show\/gone\.mp3/, "findings are not mixed into the object inventory");
  assert.match(inventory.textContent, /show\/old\.mp3/);
});

test("cleanup shows findings separately and does not offer shared objects for deletion", async () => {
  const preview = {
    ...PLAN, candidates: [], bytes: 0, findings: [
      { kind: "shared", name: "show/shared.mp3", feed_id: "show", reason: "Referenced by more than one episode or feed." },
    ], finding_counts: { shared: 1 },
  };
  const { page } = setup({ search: "?feed=show", preview });
  await settle();
  const findings = page.querySelector('[aria-label="Cleanup findings"]');
  assert.ok(findings, "cleanup findings have their own list");
  assert.match(findings.textContent, /show\/shared\.mp3/);
  assert.match(page.textContent, /Referenced by more than one episode or feed/);
  assert.match(page.textContent, /Nothing to clean up/);
  assert.equal(button(page, "Delete 0 files"), undefined);
});
