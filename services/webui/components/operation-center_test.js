import { events, mount, reset } from "./testing/dom.js";
import { summarize } from "./operation-center.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const live = (el) => el.querySelector("[aria-live=polite]");
const row = (el, id) => el.querySelector(`[data-operation-id="${id}"]`);

test("lists each operation with its status and running progress", () => {
  const el = mount("ps-operation-center", {
    operations: [
      { id: "op1", label: "Refresh Daily News", state: "running", progress: 40 },
      { id: "op2", label: "Back up database", state: "queued" },
    ],
  });
  assert.equal(row(el, "op1").querySelector(".ps-status").textContent, "Running");
  assert.equal(row(el, "op1").querySelector("[role=progressbar]").getAttribute("aria-valuenow"), "40");
  assert.equal(row(el, "op2").querySelector(".ps-status").textContent, "Queued");
  assert.equal(row(el, "op2").querySelector("[role=progressbar]"), null);
});

test("a failed retryable operation shows its error and offers a labelled Retry", () => {
  const el = mount("ps-operation-center", { operations: [{ id: "op3", label: "Upload", state: "failed", error: "Bucket is read-only.", retryable: true }] });
  assert.match(row(el, "op3").textContent, /Bucket is read-only\./);
  const retries = events(el, "ps-retry");
  const retry = row(el, "op3").querySelector('[data-key="retry-op3"]');
  assert.equal(retry.textContent, "Retry Upload");
  retry.click();
  assert.deepEqual(retries, [{ id: "op3" }]);
});

test("Retry appears only when the producer said repeating is safe", () => {
  const el = mount("ps-operation-center", {
    operations: [
      { id: "a", label: "Scan", state: "failed", error: "Clip missing." },
      { id: "b", label: "Update", state: "failed", retryable: false },
    ],
  });
  assert.equal(el.querySelector('[data-key="retry-a"]'), null);
  assert.equal(el.querySelector('[data-key="retry-b"]'), null);
  assert.doesNotMatch(el.textContent, /Retry/);
});

test("settled and unconfirmed rows can be dismissed; active ones cannot", () => {
  const el = mount("ps-operation-center", {
    operations: [
      { id: "q", label: "Queued one", state: "queued" },
      { id: "r", label: "Running one", state: "running" },
      { id: "s", label: "Done one", state: "succeeded" },
      { id: "u", label: "Lost one", state: "unconfirmed", error: "Its outcome is unknown." },
    ],
  });
  assert.equal(row(el, "q").querySelector('[data-key="dismiss-q"]'), null);
  assert.equal(row(el, "r").querySelector('[data-key="dismiss-r"]'), null);
  assert.match(row(el, "u").textContent, /Its outcome is unknown\./, "an unconfirmed row shows why");
  const dismissed = events(el, "ps-dismiss");
  const dismiss = row(el, "u").querySelector('[data-key="dismiss-u"]');
  assert.equal(dismiss.textContent, "Dismiss Lost one");
  dismiss.click();
  row(el, "s").querySelector('[data-key="dismiss-s"]').click();
  assert.deepEqual(dismissed, [{ id: "u" }, { id: "s" }]);
});

test("summarize counts operations by state in one line", () => {
  assert.equal(summarize([]), "No operations");
  assert.equal(summarize([{ state: "running" }]), "1 operation · 1 running");
  assert.equal(
    summarize([{ state: "queued" }, { state: "running" }, { state: "failed" }, { state: "unconfirmed" }, { state: "running" }]),
    "5 operations · 2 running · 1 queued · 1 not confirmed · 1 failed",
  );
  assert.doesNotMatch(summarize([{ state: "unconfirmed" }]), /succeeded/, "unconfirmed is never counted as success");
});

test("the summary is a disclosure button that expands the list", () => {
  const el = mount("ps-operation-center", {
    operations: [
      { id: "a", label: "Update show", state: "running" },
      { id: "b", label: "Scan", state: "queued" },
    ],
  });
  const toggle = el.querySelector(".ps-operation-toggle");
  const section = el.querySelector("section");
  assert.equal(toggle.textContent, "2 operations · 1 running · 1 queued");
  assert.equal(toggle.getAttribute("aria-expanded"), "false");
  assert.equal(toggle.getAttribute("aria-controls"), el.querySelector(".ps-operation-list").id);
  assert.ok(!section.classList.contains("is-expanded"));
  toggle.click();
  assert.equal(toggle.getAttribute("aria-expanded"), "true");
  assert.ok(section.classList.contains("is-expanded"));
  el.operations = [{ id: "a", label: "Update show", state: "succeeded" }];
  assert.equal(toggle.getAttribute("aria-expanded"), "true", "an update keeps it open");
  assert.equal(toggle.textContent, "1 operation · 1 succeeded");
  toggle.click();
  assert.equal(toggle.getAttribute("aria-expanded"), "false");
});

test("an unconfirmed operation never reads as success", () => {
  const el = mount("ps-operation-center", { operations: [{ id: "op4", label: "Save feed", state: "unconfirmed" }] });
  const status = row(el, "op4").querySelector(".ps-status");
  assert.doesNotMatch(status.textContent, /succe|done|saved/i);
  assert.ok(!status.classList.contains("tone-success"));
});

test("state changes are announced politely; the first list is not", () => {
  const el = mount("ps-operation-center");
  el.operations = [{ id: "op1", label: "Refresh", state: "running" }];
  assert.equal(live(el).textContent, "");
  el.operations = [
    { id: "op1", label: "Refresh", state: "succeeded" },
    { id: "op2", label: "Backup", state: "queued" },
  ];
  assert.equal(live(el).textContent, "Refresh: Succeeded. Backup: Queued.");
  el.operations = [
    { id: "op1", label: "Refresh", state: "succeeded" },
    { id: "op2", label: "Backup", state: "queued" },
  ];
  assert.equal(live(el).textContent, "Refresh: Succeeded. Backup: Queued.");
});

test("an empty list says there is nothing running", () => {
  const el = mount("ps-operation-center", { operations: [] });
  assert.equal(el.querySelector(".ps-operation-list").textContent, "No background work right now.");
});
