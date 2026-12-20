import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { label, mountEngineRoom, statusOf } from "./engine-room.js";
import { beforeEach, test } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);
const settle = async () => {
  for (let i = 0; i < 6; i++) await new Promise((resolve) => setTimeout(resolve, 0));
};
const buttons = (root) => [...root.querySelectorAll("button")].map((node) => node.textContent);
const button = (root, text) => [...root.querySelectorAll("button")].find((node) => node.textContent === text);

// SNAPSHOT is GET /api/v1/engine as services/admin/engine_api.go gives it.
const SNAPSHOT = {
  self_update: false,
  custom_binary: false,
  keep: 3,
  running: "2026.02.01",
  versions: [
    { id: "2026.02.01", installed_at: "2026-12-02T00:00:00Z", active: true, pinned: false, available: true, system: false },
    { id: "2026.01.01", installed_at: "2026-12-01T00:00:00Z", active: false, pinned: false, available: true, system: false },
    { id: "system", active: false, pinned: false, available: true, system: true },
  ],
  history: [{ action: "installed", version: "2026.02.01", previous: "2026.01.01", recorded_at: "2026-12-02T00:00:00Z" }],
  token: "t-engine",
};
const CONFIG = { version: "v1", document: { hooks: { allow: [{ name: "notify", command: ["curl", "https://hooks.example"] }] } } };

function setup({ engine = SNAPSHOT, answers = {}, confirmAnswer = true } = {}) {
  const calls = [];
  const bodies = [];
  const api = {
    request: async (path, { method = "GET", body } = {}) => {
      calls.push(`${method} ${path}`);
      if (body !== undefined) bodies.push(body);
      const answer = answers[`${method} ${path}`];
      if (answer) return typeof answer === "function" ? answer() : answer;
      if (path === "/api/config") return { ok: true, status: 200, body: CONFIG };
      return { ok: true, status: 200, body: engine };
    },
  };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/engine-room", search: "" } });
  const view = mountEngineRoom({ api, states });
  view.page.querySelector("ps-confirm").open = async () => confirmAnswer;
  shell.stage.append(view.page);
  return { page: view.page, view, calls, bodies, shell };
}

test("versions, what runs, self-update off and the allowed hooks are shown", async () => {
  const { page, view } = setup();
  assert.equal(view.title, "Engine Room");
  await settle();
  const rows = [...page.querySelectorAll(".ps-engine-version")];
  assert.deepEqual(rows.map((row) => row.getAttribute("data-version")), ["2026.02.01", "2026.01.01", "system"]);
  assert.equal(rows[0].querySelector(".ps-engine-status").textContent, "Running");
  const runningStatus = rows[0].querySelector(".ps-engine-status");
  assert.ok(runningStatus.classList.contains("ps-status"));
  assert.ok(runningStatus.classList.contains("tone-success"));
  assert.match(rows[2].textContent, /Deployment binary/);
  assert.match(page.textContent, /Off\. Nothing is fetched/);
  assert.deepEqual(buttons(page), ["Pin 2026.02.01", "Roll back to 2026.01.01", "Pin 2026.01.01", "Roll back to Deployment binary", "Pin Deployment binary"]);
  assert.match(page.querySelector(".ps-engine-hooks").textContent, /notify.*curl https:\/\/hooks\.example/);
  assert.match(page.textContent, /Installed 2026\.02\.01 \(was 2026\.01\.01\)/);
});

test("rolling back asks, sends the version, and draws the answer", async () => {
  const after = { ...SNAPSHOT, running: "2026.01.01", history: [{ action: "rolled_back", version: "2026.01.01", previous: "2026.02.01", actor: "alice", recorded_at: "2026-12-03T00:00:00Z" }] };
  const { page, calls, bodies } = setup({ answers: { "POST /api/v1/engine/versions/2026.01.01/rollback": { ok: true, status: 200, body: after } } });
  await settle();
  button(page, "Roll back to 2026.01.01").click();
  await settle();
  assert.ok(calls.includes("POST /api/v1/engine/versions/2026.01.01/rollback"));
  assert.deepEqual(bodies, [{ confirmed: true, token: "t-engine" }], "the plain confirmation carries the state's token");
  assert.match(page.querySelector(".ps-engine-notice").textContent, /2026\.01\.01 runs now/);
  assert.equal(page.querySelector('[data-version="2026.01.01"] .ps-engine-status').textContent, "Running");
  assert.match(page.textContent, /Rolled back to 2026\.01\.01 \(was 2026\.02\.01\) by alice/);
});

test("a cancelled question sends nothing", async () => {
  const { page, calls } = setup({ confirmAnswer: false });
  await settle();
  button(page, "Pin 2026.01.01").click();
  await settle();
  assert.equal(calls.filter((call) => call.startsWith("POST")).length, 0);
});

test("unpinning asks first", async () => {
  const pinned = { ...SNAPSHOT, versions: SNAPSHOT.versions.map((version) => ({ ...version, pinned: version.id === "2026.02.01" })) };
  const { page, calls } = setup({ engine: pinned, confirmAnswer: false });
  await settle();
  button(page, "Unpin 2026.02.01").click();
  await settle();
  assert.equal(calls.filter((call) => call.startsWith("DELETE")).length, 0);
});

test("a pinned version offers only Unpin, and a refusal shows the server's reason", async () => {
  const pinned = { ...SNAPSHOT, versions: SNAPSHOT.versions.map((version) => ({ ...version, pinned: version.id === "2026.02.01" })) };
  const refusal = { ok: false, status: 409, body: { error: { kind: "conflict", message: "That version's binary is missing from disk." }, correlation_id: "c-1" } };
  const { page, calls } = setup({ engine: pinned, answers: { "DELETE /api/v1/engine/pin": refusal } });
  await settle();
  assert.deepEqual(buttons(page), ["Unpin 2026.02.01"]);
  assert.match(page.textContent, /is pinned: it runs, it is never removed/);
  button(page, "Unpin 2026.02.01").click();
  await settle();
  assert.ok(calls.includes("DELETE /api/v1/engine/pin"));
  assert.match(page.querySelector(".ps-engine-notice").textContent, /missing from disk/);
});

test("a missing binary cannot be chosen, and a custom binary offers no changes", async () => {
  const missing = { ...SNAPSHOT, versions: SNAPSHOT.versions.map((version) => ({ ...version, available: version.id !== "2026.01.01" })) };
  let { page } = setup({ engine: missing });
  await settle();
  assert.equal(page.querySelector('[data-version="2026.01.01"] .ps-engine-status').textContent, "Missing from disk");
  const missingStatus = page.querySelector('[data-version="2026.01.01"] .ps-engine-status');
  assert.ok(missingStatus.classList.contains("ps-status"));
  assert.ok(missingStatus.classList.contains("tone-warning"));
  assert.equal(page.querySelector('[data-version="2026.01.01"] button'), null);

  reset();
  ({ page } = setup({ engine: { ...SNAPSHOT, custom_binary: true, running: "system" } }));
  await settle();
  assert.deepEqual(buttons(page), []);
  assert.match(page.textContent, /downloader\.custom_binary/);
});

test("names and states read as words", () => {
  assert.equal(label("system"), "Deployment binary");
  assert.equal(statusOf({ id: "a", pinned: true, available: true }, "a"), "Running · Pinned");
  assert.equal(statusOf({ id: "b", pinned: false, available: true }, "a"), "Kept");
});
