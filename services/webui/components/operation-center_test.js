import { events, mount, reset } from "./testing/dom.js";
import "./operation-center.js";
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

test("a failed operation shows its error and offers a labelled Retry", () => {
  const el = mount("ps-operation-center", { operations: [{ id: "op3", label: "Upload", state: "failed", error: "Bucket is read-only." }] });
  assert.match(row(el, "op3").textContent, /Bucket is read-only\./);
  const retries = events(el, "ps-retry");
  const retry = row(el, "op3").querySelector("button");
  assert.equal(retry.textContent, "Retry Upload");
  retry.click();
  assert.deepEqual(retries, [{ id: "op3" }]);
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
