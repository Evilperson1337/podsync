import { beforeEach, test } from "node:test";
import assert from "node:assert/strict";
import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { mountSunsetDesk } from "./sunset-desk.js";

beforeEach(reset);
const settle = async () => { for (let i = 0; i < 5; i++) await new Promise((resolve) => setTimeout(resolve, 0)); };

test("retire and restore use the reviewed plan and confirmation", async () => {
  const sent = [];
  let retired = false;
  const api = { request: async (path, options = {}) => {
    if (options.method === "POST") {
      sent.push({ path, body: options.body });
      retired = !retired;
      return { ok: true, body: {} };
    }
    return { ok: true, body: { feeds: [{
      feed: { id: "my/show", revision: retired ? 2 : 1, retired_at: retired ? "2026-01-01T00:00:00Z" : "" },
      action: retired ? "restore" : "retire",
      effects: ["Published RSS stays available."], token: retired ? "restore-token" : "retire-token",
    }] } };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/sunset", search: "" } });
  const view = mountSunsetDesk({ api, states });
  shell.stage.append(view.page);
  await settle();
  const confirm = view.page.querySelector("ps-confirm");
  let message = "";
  confirm.open = async (options) => { message = options.message; return true; };
  [...view.page.querySelectorAll("button")].find((button) => button.textContent === "Retire my/show").click();
  await settle();
  assert.match(message, /Published RSS stays available/);
  assert.deepEqual(sent[0], { path: "/api/v1/feeds/my%2Fshow/retire", body: { token: "retire-token", confirmed: true } });
  assert.match(view.page.textContent, /Retired/);
  [...view.page.querySelectorAll("button")].find((button) => button.textContent === "Restore my/show").click();
  await settle();
  assert.deepEqual(sent[1], { path: "/api/v1/feeds/my%2Fshow/restore", body: { token: "restore-token", confirmed: true } });
  view.unmount();
});

test("cancel keeps the feed unchanged", async () => {
  const sent = [];
  const api = { request: async (path, options = {}) => {
    if (options.method) sent.push(path);
    return { ok: true, body: { feeds: [{ feed: { id: "one" }, action: "retire", effects: [], token: "token" }] } };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/sunset", search: "" } });
  const view = mountSunsetDesk({ api, states });
  shell.stage.append(view.page);
  await settle();
  view.page.querySelector("ps-confirm").open = async () => false;
  [...view.page.querySelectorAll("button")].find((button) => button.textContent === "Retire one").click();
  await settle();
  assert.deepEqual(sent, []);
  view.unmount();
});

test("a saved state with a schedule warning is reported honestly", async () => {
  const api = { request: async (_path, options = {}) => options.method === "POST"
    ? { ok: true, status: 202, body: { runtime_warning: "State saved; restart to reconcile the schedule." } }
    : { ok: true, body: { feeds: [{ feed: { id: "one" }, action: "retire", effects: [], token: "token" }] } } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/sunset", search: "" } });
  const view = mountSunsetDesk({ api, states });
  shell.stage.append(view.page);
  await settle();
  view.page.querySelector("ps-confirm").open = async () => true;
  [...view.page.querySelectorAll("button")].find((button) => button.textContent === "Retire one").click();
  await settle();
  assert.match(view.page.textContent, /State saved; restart to reconcile the schedule/);
  view.unmount();
});

test("independent lifecycle states and available actions are shown and confirmed", async () => {
  const sent = [];
  let feed = { id: "one", revision: 4, paused_at: "2026-01-01T00:00:00Z", archived_at: "", unpublished_at: "2026-01-03T00:00:00Z", retired_at: "" };
  const planFor = (state) => ({
    feed: state,
    action: "retire",
    effects: ["legacy"],
    token: "legacy",
    actions: [
      { action: "pause", label: "Pause", effects: ["Queued updates stop."], token: "pause-token" },
      { action: "unpublish", label: "Unpublish", effects: ["RSS and enclosures are disabled."], token: "unpublish-token" },
    ],
  });
  const api = { request: async (path, options = {}) => {
    if (options.method === "POST") {
      sent.push({ path, body: options.body });
      if (path.endsWith("/unpublish")) feed = { ...feed, revision: 5 };
      if (path.endsWith("/pause")) feed = { ...feed, revision: 5 };
      return { ok: true, body: { feed } };
    }
    return { ok: true, body: { feeds: [planFor(feed)] } };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/sunset", search: "" } });
  const view = mountSunsetDesk({ api, states });
  shell.stage.append(view.page);
  await settle();
  assert.match(view.page.textContent, /Paused · Unpublished/);
  assert.equal(view.page.querySelector(".ps-sunset-summary").textContent, "1 feed · 1 paused · 1 unpublished");
  assert.ok([...view.page.querySelectorAll("button")].find((node) => node.textContent === "Pause one"));
  assert.ok([...view.page.querySelectorAll("button")].find((node) => node.textContent === "Unpublish one"));
  let message = "";
  const confirm = view.page.querySelector("ps-confirm");
  confirm.open = async (options) => { message = options.message; return true; };
  [...view.page.querySelectorAll("button")].find((node) => node.textContent === "Unpublish one").click();
  await settle();
  assert.match(message, /RSS and enclosures are disabled/);
  assert.deepEqual(sent[0], { path: "/api/v1/feeds/one/unpublish", body: { token: "unpublish-token", confirmed: true } });
  assert.match(view.page.textContent, /Feed unpublished/);
  view.unmount();
});

function deletionPlan(overrides = {}) {
  return {
    feed: { id: "old", revision: 2, retired_at: "2026-12-01T00:00:00Z" },
    backup: null, files: [{ name: "old.xml", size: 10 }, { name: "old/e1.mp3", size: 2048 }], bytes: 2058, episodes: 1,
    records: { counts: [{ kind: "signal rules", count: 1 }], signal_rules: [{ id: 1, name: "pager" }] },
    effects: ["No Recovery Vault backup was made since the feed was retired, so one is created first."],
    findings: [], blockers: [],
    token: "deletion-token", confirm: "old",
    ...overrides,
  };
}

function deletionApi({ deleteOutcome, planOverrides } = {}) {
  const sent = [];
  let gone = false;
  const plan = deletionPlan(planOverrides);
  const api = { request: async (path, options = {}) => {
    if (options.method === "POST") {
      sent.push({ path, body: options.body });
      const outcome = deleteOutcome ?? { ok: true, body: { feed_id: "old", backup_id: "backup-2.age" } };
      if (outcome.ok) gone = true;
      return outcome;
    }
    if (path.endsWith("/deletion-plan")) return { ok: true, body: plan };
    const feeds = [{ feed: { id: "live", revision: 1, retired_at: "" }, action: "retire", effects: [], token: "t" }];
    if (!gone) feeds.push({ feed: plan.feed, action: "restore", effects: [], token: "r" });
    return { ok: true, body: { feeds } };
  } };
  return { api, sent };
}

function mountDesk(api, search = "") {
  const replaced = [];
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/sunset", search } });
  const view = mountSunsetDesk({ api, states, search, replace: (value) => replaced.push(value) });
  shell.stage.append(view.page);
  return { view, replaced };
}

const button = (page, text) => [...page.querySelectorAll("button")].find((node) => node.textContent === text);

function type(page, text) {
  const input = page.querySelector(".ps-typed-confirm input");
  input.value = text;
  input.dispatchEvent(new Event("input"));
}

test("a retired feed is deleted only through its plan and the typed feed ID", async () => {
  const { api, sent } = deletionApi();
  const { view, replaced } = mountDesk(api);
  await settle();
  assert.equal(button(view.page, "Plan deletion of live"), undefined, "an active feed has no deletion");
  button(view.page, "Plan deletion of old").click();
  await settle();
  assert.deepEqual(replaced, ["?delete=old"], "the plan stays across a reload");
  const text = view.page.textContent;
  assert.match(text, /Delete old permanently/);
  assert.match(text, /None since the feed was retired. One is created first./);
  assert.match(text, /old\/e1\.mp3/);
  assert.match(text, /pager/);
  assert.match(view.page.querySelector(".ps-typed-confirm label").textContent, /Type old to confirm/);
  const submit = view.page.querySelector(".ps-typed-confirm button");
  for (const wrong of ["", "OLD", "old ", "live"]) {
    type(view.page, wrong);
    assert.equal(submit.disabled, true, `typed ${JSON.stringify(wrong)}`);
  }
  type(view.page, "old");
  assert.equal(submit.disabled, false);
  view.page.querySelector(".ps-typed-confirm").dispatchEvent(new Event("submit"));
  await settle();
  assert.deepEqual(sent, [{ path: "/api/v1/feeds/old/delete", body: { token: "deletion-token", confirm: "old" } }]);
  assert.match(view.page.textContent, /old was deleted permanently. Backup backup-2.age keeps its settings and records./);
  assert.equal(view.page.querySelector(".ps-typed-confirm"), null, "the plan is closed");
  assert.equal(button(view.page, "Restore old"), undefined, "the feed is gone from the list");
  view.unmount();
});

test("a refused deletion is shown in the server's words", async () => {
  const { api } = deletionApi({ deleteOutcome: { ok: false, status: 409, body: { error: { kind: "conflict", message: "The plan changed since it was shown. Review it again. Nothing was changed." } } } });
  const { view } = mountDesk(api, "?delete=old");
  await settle();
  type(view.page, "old");
  view.page.querySelector(".ps-typed-confirm").dispatchEvent(new Event("submit"));
  await settle();
  assert.match(view.page.textContent, /The plan changed since it was shown/);
  view.unmount();
});

test("a deletion that stopped partway offers to finish, not to restore", async () => {
  const api = { request: async () => ({ ok: true, body: { feeds: [{
    feed: { id: "old", revision: 3, retired_at: "2026-12-01T00:00:00Z", deleting_at: "2026-12-02T00:00:00Z" }, action: "restore", effects: [], token: "r",
  }] } }) };
  const { view } = mountDesk(api);
  await settle();
  assert.ok(button(view.page, "Finish deleting old"));
  assert.equal(button(view.page, "Restore old"), undefined);
  view.unmount();
});

test("a blocked deletion plan lists blockers and disables confirmation", async () => {
  const blockers = [
    { kind: "protected", name: "old/e1.mp3", message: "Media old/e1.mp3 of protected or unpublished episode e1 is retained." },
    { kind: "active_operation", message: "Operation \"Check\" (signature-job) is queued for this feed." },
    { kind: "shared", name: "old/shared.mp3", message: "Object old/shared.mp3 is shared or has ambiguous ownership." },
    { kind: "unknown", name: "old/mystery.bin", message: "Object old/mystery.bin is not classified for this feed." },
  ];
  const { api, sent } = deletionApi({ planOverrides: { blockers, findings: blockers.map((blocker) => ({ kind: blocker.kind, name: blocker.name ?? "", reason: blocker.message })) } });
  const { view } = mountDesk(api, "?delete=old");
  await settle();
  assert.match(view.page.textContent, /Deletion is blocked/);
  const list = view.page.querySelector('[aria-label="Deletion blockers"]');
  assert.ok(list);
  assert.match(list.textContent, /old\/e1\.mp3/);
  assert.match(list.textContent, /queued for this feed/);
  assert.match(list.textContent, /old\/shared\.mp3/);
  assert.match(list.textContent, /old\/mystery\.bin/);
  assert.equal(view.page.querySelector(".ps-typed-confirm"), null, "the typed confirmation is not offered while blocked");
  assert.equal(button(view.page, "Delete old permanently"), undefined);
  assert.deepEqual(sent, []);
  view.unmount();
});
