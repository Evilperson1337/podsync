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
  const forms = view.page.querySelectorAll("form");
  assert.equal(forms.length, 2, "rule editor and webhook forms keep their order");
  assert.ok(view.page.querySelector(".ps-signal-editor"), "rule editor is a panel");
  assert.ok(forms[0].querySelector(".ps-signal-fields"), "rule fields are grouped");
  assert.ok(forms[0].querySelector(".ps-signal-fieldset"), "events are in a styled fieldset");
  assert.equal(forms[0].querySelector('label[for="signal-name"]').textContent, "Rule name");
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

test("rule form sends delivery policy, grouping window, cooldown and reason", async () => {
  const sent = [];
  const api = { request: async (path, options = {}) => {
    if (options.method === "POST") { sent.push({ path, body: options.body }); return { ok: true, status: 201, body: { id: 1 } }; }
    if (path === "/api/v1/library") return { ok: true, status: 200, body: { feeds: [{ id: "one", title: "One" }] } };
    if (path === "/api/v1/webhooks") return { ok: true, status: 200, body: { destinations: [], deliveries: [], max_attempts: 8 } };
    return { ok: true, status: 200, body: { catalogue: [{ type: "update_failed", label: "Update failed", severity: "warning" }], rules: [], events: [] } };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/signals", search: "" } });
  const view = mountSignalDesk({ api, states });
  shell.stage.append(view.page);
  await settle();
  view.page.querySelector("#signal-name").value = "Provider";
  view.page.querySelector('form input[type="checkbox"]').checked = true;
  view.page.querySelector("#signal-feed").value = "one";
  view.page.querySelector("#signal-policy").value = "aggregate";
  view.page.querySelector("#signal-group-window").value = "30";
  view.page.querySelector("#signal-cooldown").value = "15";
  view.page.querySelector("#signal-reason").value = "provider_down";
  view.page.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
  await settle();
  assert.deepEqual(sent[0].body, {
    name: "Provider", types: ["update_failed"], feed_id: "one", min_severity: "info", enabled: true,
    policy: "aggregate", group_window_seconds: 1800, cooldown_seconds: 900, reason: "provider_down",
  });
  view.unmount();
});

test("editing a rule restores policy fields and the rule list shows them", async () => {
  const api = { request: async (path) => {
    if (path === "/api/v1/library") return { ok: true, body: { feeds: [{ id: "one", title: "One" }] } };
    if (path === "/api/v1/webhooks") return { ok: true, body: { destinations: [], deliveries: [], max_attempts: 8 } };
    return { ok: true, body: {
      catalogue: [{ type: "update_failed", label: "Update failed", severity: "warning" }], events: [],
      rules: [{ id: 8, name: "Grouped", types: ["update_failed"], feed_id: "one", min_severity: "warning", enabled: true, policy: "aggregate", group_window_seconds: 1800, cooldown_seconds: 900, reason: "provider_down" }],
    } };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/signals", search: "" } });
  const view = mountSignalDesk({ api, states });
  shell.stage.append(view.page);
  await settle();
  assert.match(view.page.textContent, /aggregate 30 min/);
  assert.match(view.page.textContent, /cooldown 15 min/);
  assert.match(view.page.textContent, /reason provider_down/);
  assert.ok(view.page.querySelector(".ps-signal-list .ps-signal-row"), "rules use styled list rows");
  [...view.page.querySelectorAll("button")].find((node) => node.textContent === "Edit Grouped").click();
  assert.equal(view.page.querySelector("#signal-policy").value, "aggregate");
  assert.equal(view.page.querySelector("#signal-group-window").value, "30");
  assert.equal(view.page.querySelector("#signal-cooldown").value, "15");
  assert.equal(view.page.querySelector("#signal-reason").value, "provider_down");
  view.unmount();
});

test("a conflicting rule refusal names the conflict in the page", async () => {
  const message = 'rule "New" conflicts with enabled rule "Old": delivery policy suppress differs from immediate. Nothing was saved.';
  const api = { request: async (path, options = {}) => {
    if (options.method === "POST") return { ok: false, status: 409, body: { error: { kind: "conflict", message }, correlation_id: "c-1" } };
    if (path === "/api/v1/library") return { ok: true, body: { feeds: [] } };
    if (path === "/api/v1/webhooks") return { ok: true, body: { destinations: [], deliveries: [], max_attempts: 8 } };
    return { ok: true, body: { catalogue: [{ type: "update_failed", label: "Update failed", severity: "warning" }], rules: [], events: [] } };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/signals", search: "" } });
  const view = mountSignalDesk({ api, states });
  shell.stage.append(view.page);
  await settle();
  view.page.querySelector("#signal-name").value = "New";
  view.page.querySelector('form input[type="checkbox"]').checked = true;
  view.page.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
  await settle();
  assert.match(view.page.textContent, /conflicts with enabled rule "Old"/);
  assert.ok(view.page.querySelector('[role="alert"]'));
  view.unmount();
});

test("delivery settings show and save quiet hours, critical fallback and digest hour", async () => {
  const sent = [];
  const api = { request: async (path, options = {}) => {
    if (path === "/api/v1/signals/settings" && options.method === "PUT") { sent.push(options.body); return { ok: true, status: 204, body: null }; }
    if (path === "/api/v1/library") return { ok: true, body: { feeds: [] } };
    if (path === "/api/v1/webhooks") return { ok: true, body: { destinations: [], deliveries: [], max_attempts: 8 } };
    return { ok: true, body: {
      catalogue: [], rules: [], events: [], incidents: [], incident_window_seconds: 3600,
      settings: { quiet_hours_enabled: true, quiet_start_minute: 1320, quiet_end_minute: 420, critical_fallback: false, digest_hour: 9 },
    } };
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/signals", search: "" } });
  const view = mountSignalDesk({ api, states });
  shell.stage.append(view.page);
  await settle();
  assert.equal(view.page.querySelector("#signal-quiet-enabled").checked, true);
  assert.equal(view.page.querySelector("#signal-quiet-start").value, "22:00");
  assert.equal(view.page.querySelector("#signal-quiet-end").value, "07:00");
  assert.equal(view.page.querySelector("#signal-critical-fallback").checked, false);
  assert.equal(view.page.querySelector("#signal-digest-hour").value, "9");
  view.page.querySelector("#signal-quiet-end").value = "06:30";
  view.page.querySelector("#signal-digest-hour").value = "10";
  [...view.page.querySelectorAll("button")].find((node) => node.textContent === "Save policy").click();
  await settle();
  assert.deepEqual(sent[0], {
    quiet_hours_enabled: true, quiet_start_minute: 1320, quiet_end_minute: 390, critical_fallback: false, digest_hour: 10,
  });
  assert.match(view.page.textContent, /Delivery settings saved/);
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
