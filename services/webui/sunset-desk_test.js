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
