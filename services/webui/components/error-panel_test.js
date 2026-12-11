import { clipboard, events, mount, reset } from "./testing/dom.js";
import { errorDetails } from "./error-panel.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

test("reads the message and correlation id from an API error body", () => {
  const body = { error: { kind: "conflict", message: "The feed changed." }, correlation_id: "abc123" };
  assert.deepEqual(errorDetails(body), { message: "The feed changed.", correlationId: "abc123" });
  assert.deepEqual(errorDetails(null), { message: "Something went wrong.", correlationId: "" });
});

test("is an alert that shows the message and the reference", () => {
  const el = mount("ps-error-panel", errorDetails({ error: { message: "Disk full." }, correlation_id: "c0ffee" }));
  assert.ok(el.querySelector("[role=alert]"));
  assert.match(el.textContent, /Error: Disk full\./);
  assert.equal(el.querySelector("code").textContent, "c0ffee");
});

test("copy puts the reference on the clipboard and says so", async () => {
  const el = mount("ps-error-panel", { message: "Failed.", correlationId: "c0ffee" });
  el.querySelector("button").click();
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(clipboard.text, "c0ffee");
  assert.equal(el.querySelector(".ps-error-copied").textContent, "Reference copied.");
});

test("retry is offered only when retryable, and tells the screen", () => {
  const plain = mount("ps-error-panel", { message: "Failed." });
  assert.equal(plain.querySelector("button"), null);
  const el = mount("ps-error-panel", { message: "Failed.", retryable: true });
  const retries = events(el, "ps-retry");
  el.querySelector("button").click();
  assert.equal(retries.length, 1);
});
