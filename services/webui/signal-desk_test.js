import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { mountSignalDesk } from "./signal-desk.js";
import { beforeEach, test } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);
const settle = async () => { for (let i = 0; i < 5; i++) await new Promise((resolve) => setTimeout(resolve, 0)); };

test("rule builder offers only catalogue events and sends the chosen feed", async () => {
  const sent = [];
  const api = { request: async (path, options = {}) => {
    if (options.method === "POST") { sent.push(options.body); return { ok: true, status: 201, body: { id: 1 } }; }
    if (path === "/api/v1/library") return { ok: true, status: 200, body: { feeds: [{ id: "one", title: "One" }, { id: "two", title: "Two" }] } };
    if (path === "/api/v1/webhooks") return { ok: true, status: 200, body: { destinations: [], deliveries: [], max_attempts: 8 } };
    return { ok: true, status: 200, body: { catalogue: [{ type: "update_failed", label: "Update failed", severity: "warning" }], rules: [], events: [] } };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/signals", search: "" } });
  const view = mountSignalDesk({ api, states });
  shell.stage.append(view.page);
  await settle();
  assert.match(view.page.textContent, /Update failed/);
  assert.doesNotMatch(view.page.textContent, /expression/i);
  view.page.querySelector("#signal-name").value = "Only one";
  view.page.querySelector('input[type="checkbox"]').checked = true;
  view.page.querySelector("#signal-feed").value = "one";
  view.page.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
  await settle();
  assert.equal(sent[0].feed_id, "one");
  assert.deepEqual(sent[0].types, ["update_failed"]);
  view.unmount();
});

test("editing a rule keeps its ID and can disable it", async () => {
  const sent = [];
  const api = { request: async (path, options = {}) => {
    if (options.method === "PUT") { sent.push({ path, body: options.body }); return { ok: true, status: 200, body: { id: 7 } }; }
    if (path === "/api/v1/library") return { ok: true, status: 200, body: { feeds: [{ id: "one", title: "One" }] } };
    if (path === "/api/v1/webhooks") return { ok: true, status: 200, body: { destinations: [], deliveries: [], max_attempts: 8 } };
    return { ok: true, status: 200, body: {
      catalogue: [{ type: "update_failed", label: "Update failed", severity: "warning" }], events: [],
      rules: [{ id: 7, name: "Old", types: ["update_failed"], feed_id: "one", min_severity: "warning", enabled: true }],
    } };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/signals", search: "" } });
  const view = mountSignalDesk({ api, states });
  shell.stage.append(view.page);
  await settle();
  [...view.page.querySelectorAll("button")].find((node) => node.textContent === "Edit Old").click();
  assert.equal(view.page.querySelector("#signal-name").value, "Old");
  const checkboxes = [...view.page.querySelector("form").querySelectorAll('input[type="checkbox"]')];
  checkboxes.at(-1).checked = false;
  view.page.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
  await settle();
  assert.equal(sent[0].path, "/api/v1/signals/rules/7");
  assert.equal(sent[0].body.enabled, false);
  view.unmount();
});

test("webhook form sends only an external URL reference", async () => {
  const sent = [];
  const api = { request: async (path, options = {}) => {
    if (path === "/api/v1/library") return { ok: true, body: { feeds: [] } };
    if (path === "/api/v1/webhooks" && options.method === "POST") {
      sent.push(options.body);
      return { ok: true, status: 201, body: { id: 1 } };
    }
    if (path === "/api/v1/webhooks") return { ok: true, body: { destinations: [], deliveries: [], max_attempts: 8 } };
    return { ok: true, body: { catalogue: [{ type: "update_failed", label: "Update failed", severity: "warning" }], rules: [], events: [] } };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/signals", search: "" } });
  const view = mountSignalDesk({ api, states });
  shell.stage.append(view.page);
  await settle();
  view.page.querySelector("#webhook-name").value = "Operations";
  view.page.querySelector("#webhook-reference").value = "env:PODSYNC_WEBHOOK_URL";
  view.page.querySelectorAll("form")[1].dispatchEvent(new Event("submit", { cancelable: true }));
  await settle();
  assert.deepEqual(sent, [{ name: "Operations", url_ref: "env:PODSYNC_WEBHOOK_URL", enabled: true }]);
  assert.doesNotMatch(view.page.textContent, /token=secret/);
  view.unmount();
});

test("incident window and confirmed close use the server API", async () => {
  const sent = [];
  const api = { request: async (path, options = {}) => {
    if (options.method) { sent.push({ path, body: options.body }); return { ok: true, status: 200, body: {} }; }
    if (path === "/api/v1/library") return { ok: true, body: { feeds: [] } };
    if (path === "/api/v1/webhooks") return { ok: true, body: { destinations: [], deliveries: [], max_attempts: 8 } };
    return { ok: true, body: {
      catalogue: [], rules: [], events: [], incident_window_seconds: 3600,
      incidents: [{ id: 9, feed_id: "one", type: "update_failed", event_count: 5, closed_at: "" }],
    } };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/signals", search: "" } });
  const view = mountSignalDesk({ api, states });
  shell.stage.append(view.page);
  await settle();
  assert.match(view.page.textContent, /5 events · open/);
  const input = view.page.querySelector("#signal-incidents-heading").parentNode.querySelector('input[type="number"]');
  input.value = "600";
  [...view.page.querySelectorAll("button")].find((node) => node.textContent === "Save window").click();
  await settle();
  assert.deepEqual(sent[0], { path: "/api/v1/signals/incidents/settings", body: { incident_window_seconds: 600 } });
  view.page.querySelector("ps-confirm").open = async () => true;
  [...view.page.querySelectorAll("button")].find((node) => node.textContent === "Close update_failed incident for one").click();
  await settle();
  assert.deepEqual(sent[1], { path: "/api/v1/signals/incidents/9/close", body: { confirmed: true } });
  view.unmount();
});

test("older open incidents can be loaded and closed", async () => {
  const sent = [];
  const api = { request: async (path, options = {}) => {
    if (options.method === "POST") { sent.push(path); return { ok: true, body: {} }; }
    if (path === "/api/v1/library") return { ok: true, body: { feeds: [] } };
    if (path === "/api/v1/webhooks") return { ok: true, body: { destinations: [], deliveries: [], max_attempts: 8 } };
    if (path.startsWith("/api/v1/signals/incidents?")) {
      assert.equal(path, "/api/v1/signals/incidents?before_id=100&before_closed=0");
      return { ok: true, body: { incidents: [{ id: 1, feed_id: "old", type: "update_failed", event_count: 1, closed_at: "" }], has_more: false } };
    }
    return { ok: true, body: {
      catalogue: [], rules: [], events: [], incident_window_seconds: 3600, incidents_has_more: true,
      incidents: [{ id: 100, feed_id: "new", type: "update_failed", event_count: 1, closed_at: "" }],
    } };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/signals", search: "" } });
  const view = mountSignalDesk({ api, states });
  shell.stage.append(view.page);
  await settle();
  [...view.page.querySelectorAll("button")].find((node) => node.textContent === "Show more incidents").click();
  await settle();
  assert.match(view.page.textContent, /old · 1 events · open/);
  assert.equal([...view.page.querySelectorAll("button")].some((node) => node.textContent === "Show more incidents"), false);
  view.page.querySelector("ps-confirm").open = async () => true;
  [...view.page.querySelectorAll("button")].find((node) => node.textContent === "Close update_failed incident for old").click();
  await settle();
  assert.deepEqual(sent, ["/api/v1/signals/incidents/1/close"]);
  view.unmount();
});
