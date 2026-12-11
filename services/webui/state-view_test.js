import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { STATES, stateOf } from "./states.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

function setup() {
  const shell = mount("ps-app-shell");
  const view = createStateView({ shell, location: { pathname: "/app/feeds/a b/settings", search: "?tab=x" } });
  const actions = [];
  const draw = (state, options = {}) => view.render(state, { onAction: (action) => actions.push(action), ...options });
  return { shell, view, actions, draw };
}

const buttonNamed = (root, text) => root.querySelectorAll("button").find((b) => b.textContent.includes(text));

// One example of each state, with where it must appear, what draws it, and words it must show.
const CASES = {
  loading: [{ label: "library" }, "stage", "ps-skeleton", "Loading library"],
  empty: [{ heading: "No podcasts yet", action: "Add a feed" }, "stage", "ps-empty-state", "No podcasts yet"],
  search: [{ query: "unmatched title" }, "stage", "ps-empty-state", "No results for “unmatched title”."],
  offline: [{ lastConnected: "10:42" }, "notices", "ps-notice", "Last successful connection: 10:42."],
  degraded: [{ capabilities: ["SponsorBlock"] }, "notices", "ps-notice", "Some processing services are unavailable: SponsorBlock."],
  auth: [{}, "stage", "ps-empty-state", "Protected content is hidden."],
  permission: [{}, "stage", "ps-empty-state", "Signing in again will not change this."],
  maintenance: [{ retryAfter: 120 }, "notices", "ps-notice", "checking again in 2 minutes"],
  dirty: [{}, "dialog", "dialog", "Your changes have not been saved."],
  conflict: [{ baseRevision: "12", serverRevision: "13" }, "stage", "ps-notice", "based on revision 12; the server has revision 13"],
  progress: [{ operationId: "op-1", label: "Media verification", status: "running", progress: 40 }, "notices", "ps-operation-center", "Media verification"],
  destructive: [{ action: "Remove stored media", impact: "One episode, 86 MB." }, "dialog", "dialog", "One episode, 86 MB. This cannot be undone."],
  success: [{ message: "Feed settings saved." }, "notices", "ps-notice", "Feed settings saved."],
  failure: [{ message: "Storage write failed.", correlationId: "demo-1042", intact: "The previous RSS document remains available." }, "stage", "ps-error-panel", "demo-1042"],
  combined: [{}, "stage", "ps-empty-state", "held in this tab until you sign in again as the same account"],
  offlinejob: [{ operationId: "op-1", label: "Media verification", progress: 40 }, "notices", "ps-notice", "Last acknowledged progress: 40%."],
};

test("every state renders from the contract, in its place, with its component", () => {
  assert.deepEqual(Object.keys(CASES).sort(), Object.keys(STATES).sort());
  for (const [kind, [fields, where, component, words]] of Object.entries(CASES)) {
    reset();
    const { shell, draw } = setup();
    draw(stateOf(kind, fields));
    const region = { stage: shell.stage, notices: shell.notices, dialog: shell.querySelector("ps-confirm") }[where];
    assert.ok(region, `${kind} draws in the ${where}`);
    const drawn = region.querySelector(component);
    assert.ok(drawn, `${kind} uses ${component}`);
    assert.ok(region.textContent.includes(words), `${kind} says "${words}", got "${region.textContent}"`);
    if (where === "dialog") assert.equal(region.querySelector("dialog").open, true, `${kind} asks in an open dialog`);
  }
});

test("each state carries the role its contract needs", () => {
  const { shell, draw } = setup();
  draw(stateOf("failure", { message: "Storage write failed." }));
  assert.ok(shell.stage.querySelector('[role="alert"]'), "a failure is an alert");
  draw(stateOf("loading"));
  assert.equal(shell.stage.querySelector("ps-skeleton").getAttribute("aria-busy"), "true");
  draw(stateOf("offline"));
  assert.ok(shell.notices.querySelector('[data-state="offline"] [role="status"]'), "a banner is a status");
  assert.equal(buttonNamed(shell.notices, "Dismiss"), undefined, "a condition banner cannot be dismissed while it holds");
  draw(stateOf("success", { message: "Saved." }));
  assert.ok(buttonNamed(shell.notices.querySelector('[data-state="toast"]'), "Dismiss"), "a toast can be dismissed");
});

test("one live region is updated, never recreated", () => {
  const { shell, draw } = setup();
  const announcer = shell.announcer;
  draw(stateOf("loading", { label: "library" }));
  assert.equal(announcer.textContent, "Loading library…");
  draw(stateOf("search", { query: "science" }));
  assert.equal(announcer.textContent, "No results for “science”.");
  draw(stateOf("success", { message: "Feed settings saved." }));
  assert.equal(announcer.textContent, "Feed settings saved.");
  assert.equal(shell.announcer, announcer);
  assert.equal(shell.contains(announcer), true);
  assert.equal(shell.querySelectorAll('[aria-live="polite"][aria-atomic="true"]').length, 1);
});

test("a banner already showing is not announced again", () => {
  const { shell, draw } = setup();
  draw(stateOf("offline"));
  const first = shell.announcer.textContent;
  assert.ok(first.startsWith("Connection interrupted"));
  shell.announcer.textContent = "";
  draw(stateOf("offline"));
  assert.equal(shell.announcer.textContent, "", "the same banner again stays quiet");
  assert.equal(shell.notices.querySelectorAll('[data-state="offline"]').length, 1, "and is not duplicated");
});

test("an expired session clears protected content and focuses sign-in", async () => {
  const { shell, draw, actions } = setup();
  shell.contextBar.append("Feed configuration · Science Weekly");
  shell.stage.append("Science Weekly settings");
  draw(stateOf("degraded", { capabilities: ["SponsorBlock"] }));
  draw(stateOf("progress", { operationId: "op-1", label: "Verify Science Weekly" }));
  const question = draw(stateOf("destructive", { action: "Remove stored media", impact: "Science Weekly episode 12." })).answer;

  const { heading, focus } = draw(stateOf("auth"));

  assert.equal(await question, false, "an open question is withdrawn");
  assert.equal(shell.contextBar.textContent, "");
  assert.equal(shell.notices.textContent, "", "banners and operations are cleared");
  assert.ok(!shell.stage.textContent.includes("Science Weekly"));
  assert.equal(heading.textContent, "Session expired");
  assert.equal(document.activeElement, focus);
  assert.equal(focus.tagName, "A");
  assert.equal(focus.getAttribute("href"), "/login.html?next=%2Fapp%2Ffeeds%2Fa%20b%2Fsettings%3Ftab%3Dx");
  assert.equal(focus.getAttribute("target"), null, "without a draft, sign-in happens in this tab");
  buttonNamed(shell.stage, "Continue after signing in").click();
  assert.deepEqual(actions, ["resume"]);
});

test("with a draft held, sign-in opens a new tab so the draft survives", () => {
  const { shell, draw } = setup();
  const { focus } = draw(stateOf("combined"));
  assert.equal(document.activeElement, focus);
  assert.equal(focus.getAttribute("target"), "_blank");
  assert.ok(!shell.stage.textContent.includes("Science"), "no draft content is displayed");
});

test("permission hides protected content and never offers a retry", () => {
  const { shell, draw } = setup();
  shell.contextBar.append("Publishing Studio");
  const { heading } = draw(stateOf("permission"));
  assert.equal(heading.textContent, "Permission denied");
  assert.equal(shell.contextBar.textContent, "");
  assert.equal(shell.stage.querySelectorAll("button").length, 0, "no button, so no retry");
  assert.equal(shell.stage.querySelector("a").getAttribute("href"), "/app/");
  assert.notEqual(document.activeElement, shell.stage.querySelector("a"), "focus is left to the router");
});

test("a failure offers Try again only when it is safe", () => {
  const { shell, draw, actions } = setup();
  draw(stateOf("failure", { message: "Storage write failed.", retryable: false }));
  assert.equal(buttonNamed(shell.stage, "Try again"), undefined);
  draw(stateOf("failure", { message: "Storage write failed.", retryable: true }));
  buttonNamed(shell.stage, "Try again").click();
  assert.deepEqual(actions, ["retry"]);
});

test("each action reaches the caller, and nothing retries on its own", () => {
  const { shell, draw, actions } = setup();
  draw(stateOf("search", { query: "x" }));
  draw(stateOf("offline"));
  draw(stateOf("maintenance"));
  draw(stateOf("offlinejob", { operationId: "op-2" }));
  assert.deepEqual(actions, [], "drawing a state starts nothing");
  buttonNamed(shell.stage, "Clear filters").click();
  buttonNamed(shell.notices, "Retry connection").click();
  buttonNamed(shell.notices, "Check status").click();
  buttonNamed(shell.notices, "Reconnect and check").click();
  draw(stateOf("conflict", { serverRevision: "13" }));
  buttonNamed(shell.stage, "Compare revisions").click();
  assert.deepEqual(actions, ["clear", "retry", "retry", "retry", "review"]);
});

test("maintenance timing appears only when the server sent it", () => {
  const { shell, draw } = setup();
  draw(stateOf("maintenance"));
  assert.ok(!shell.notices.textContent.includes("checking again"));
  draw(stateOf("maintenance", { retryAfter: 30 }));
  assert.ok(shell.notices.textContent.includes("checking again in 30 seconds"));
});

test("operations share one center; a lost connection marks a job unconfirmed, never done", () => {
  const { shell, draw } = setup();
  draw(stateOf("progress", { operationId: "op-1", label: "Media verification", status: "running", progress: 40 }));
  draw(stateOf("progress", { operationId: "op-2", label: "Feed update" }));
  assert.equal(shell.notices.querySelectorAll("ps-operation-center").length, 1);
  assert.equal(shell.notices.querySelectorAll("li").length, 2);
  draw(stateOf("offlinejob", { operationId: "op-1", label: "Media verification", progress: 40 }));
  const row = shell.notices.querySelector('[data-operation-id="op-1"]');
  assert.equal(row.querySelector("ps-status-label").textContent, "Not confirmed yet");
  assert.equal(shell.notices.querySelectorAll("li").length, 2, "the job is updated, not added twice");
});

test("an operation keeps its place; Retry and Dismiss go to the state that showed it", () => {
  const { shell, view, actions, draw } = setup();
  draw(stateOf("progress", { operationId: "op-1", label: "Update show", status: "failed", error: "No network.", retryable: true }));
  draw(stateOf("progress", { operationId: "op-2", label: "Scan", status: "failed", error: "Clip missing." }));
  draw(stateOf("progress", { operationId: "op-1", label: "Update show", status: "failed", error: "No network.", retryable: true }));
  const ids = shell.notices.querySelectorAll("li").map((li) => li.getAttribute("data-operation-id"));
  assert.deepEqual(ids, ["op-1", "op-2"], "an update does not move a row to the end");
  assert.ok(shell.notices.textContent.includes("No network."));

  const op2 = shell.notices.querySelector('[data-operation-id="op-2"]');
  assert.equal(buttonNamed(op2, "Retry"), undefined, "no Retry unless the producer said it is safe");
  buttonNamed(shell.notices.querySelector('[data-operation-id="op-1"]'), "Retry").click();
  buttonNamed(op2, "Dismiss").click();
  assert.deepEqual(actions, ["retry", "dismiss"]);

  view.removeOperation("op-2");
  assert.equal(shell.notices.querySelectorAll("li").length, 1);
  view.removeOperation("op-1");
  assert.equal(shell.notices.querySelector("ps-operation-center"), null, "an empty center leaves the notice area");
});

test("a 202 without an operation id is still shown as accepted", () => {
  const { shell, draw } = setup();
  draw(stateOf("progress", { operationId: null }));
  assert.ok(shell.notices.querySelector("ps-operation-center").textContent.includes("Queued"));
  assert.equal(shell.announcer.textContent, "Background operation: Queued.");
});

test("dialogs answer the caller: dirty discards only on confirm, destructive starts on Cancel", async () => {
  const { shell, draw } = setup();
  const leave = draw(stateOf("dirty")).answer;
  assert.equal(document.activeElement.textContent, "Keep editing");
  buttonNamed(shell, "Discard changes").click();
  assert.equal(await leave, true);

  const remove = draw(stateOf("destructive", { action: "Remove stored media", impact: "One episode." })).answer;
  assert.equal(document.activeElement.textContent, "Cancel");
  document.activeElement.click();
  assert.equal(await remove, false);
});

test("a newer toast replaces the older, and Dismiss removes it", () => {
  const { shell, draw } = setup();
  draw(stateOf("success", { message: "First." }));
  draw(stateOf("success", { message: "Second." }));
  const toasts = shell.notices.querySelectorAll('[data-state="toast"]');
  assert.equal(toasts.length, 1);
  assert.ok(toasts[0].textContent.includes("Second."));
  buttonNamed(toasts[0], "Dismiss").click();
  assert.equal(shell.notices.querySelector('[data-state="toast"]'), null);
});

test("an inline state draws into the host it is given", () => {
  const { shell, draw } = setup();
  shell.stage.append("Library heading");
  const host = document.createElement("div");
  shell.stage.append(host);
  draw(stateOf("empty"), { host });
  assert.ok(shell.stage.textContent.startsWith("Library heading"));
  assert.ok(host.querySelector("ps-empty-state"));
});
