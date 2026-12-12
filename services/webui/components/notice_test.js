import { events, mount, reset } from "./testing/dom.js";
import "./notice.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

test("a toast is a polite status with a visible tone word", () => {
  const el = mount("ps-notice", { kind: "toast", tone: "success", message: "Feed saved." });
  assert.ok(el.querySelector("[role=status]"));
  assert.equal(el.querySelector("p").textContent, "Done: Feed saved.");
});

test("a danger banner is an alert", () => {
  const el = mount("ps-notice", { kind: "banner", tone: "danger", message: "Storage is full." });
  assert.ok(el.querySelector("[role=alert]"));
  assert.ok(el.querySelector(".ps-notice-banner"));
  assert.match(el.textContent, /^Error: Storage is full\./);
});

test("a warning banner names its tone in text", () => {
  const el = mount("ps-notice", { kind: "banner", tone: "warning", message: "Offline." });
  assert.ok(el.querySelector("[role=status]"));
  assert.match(el.textContent, /^Warning: Offline\./);
});

test("dismissing hides the notice and tells the screen", () => {
  const el = mount("ps-notice", { message: "Copied." });
  const dismissed = events(el, "ps-dismiss");
  el.querySelector("button").click();
  assert.equal(dismissed.length, 1);
  assert.equal(el.hidden, true);
});

test("a notice can be made non-dismissible", () => {
  const el = mount("ps-notice", { kind: "banner", message: "Maintenance tonight.", dismissible: false });
  assert.equal(el.querySelector("button"), null);
});
