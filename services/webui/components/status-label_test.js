import { mount, reset } from "./testing/dom.js";
import "./status-label.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const shown = (el) => el.querySelector(".ps-status");

test("a known status shows its words and tone", () => {
  const el = mount("ps-status-label", { status: "failed" });
  assert.equal(el.textContent, "Failed");
  assert.ok(shown(el).classList.contains("tone-danger"));
});

test("unconfirmed never reads as success", () => {
  const el = mount("ps-status-label", { status: "unconfirmed" });
  assert.equal(el.textContent, "Not confirmed yet");
  assert.ok(!shown(el).classList.contains("tone-success"));
});

test("an unknown status shows its raw text in a neutral tone", () => {
  const el = mount("ps-status-label", { status: "mystery-state" });
  assert.equal(el.textContent, "mystery-state");
  assert.ok(shown(el).classList.contains("tone-neutral"));
});

test("the status attribute works and changes re-render", () => {
  const el = document.createElement("ps-status-label");
  el.setAttribute("status", "queued");
  document.body.append(el);
  assert.equal(el.textContent, "Queued");
  el.status = "published";
  assert.equal(el.textContent, "Published");
});

test("every episode status the server stores has words of its own", () => {
  for (const status of ["new", "planned", "downloading", "processing", "stored", "published", "downloaded", "error", "cleaned"]) {
    const el = mount("ps-status-label", { status });
    assert.notEqual(el.textContent, status, status);
  }
});
