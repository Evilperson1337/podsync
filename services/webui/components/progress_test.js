import { mount, reset } from "./testing/dom.js";
import "./progress.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const bar = (el) => el.querySelector("[role=progressbar]");

test("determinate progress exposes value, bounds and a visible percentage", () => {
  const el = mount("ps-progress", { label: "Downloading episode", value: 30, max: 120 });
  assert.equal(bar(el).getAttribute("aria-label"), "Downloading episode");
  assert.equal(bar(el).getAttribute("aria-valuenow"), "30");
  assert.equal(bar(el).getAttribute("aria-valuemin"), "0");
  assert.equal(bar(el).getAttribute("aria-valuemax"), "120");
  assert.equal(el.querySelector(".ps-progress-text").textContent, "25%");
  assert.match(el.textContent, /Downloading episode/);
});

test("indeterminate progress has no current value and says it is working", () => {
  const el = mount("ps-progress", { label: "Checking feed" });
  assert.equal(bar(el).hasAttribute("aria-valuenow"), false);
  assert.equal(el.querySelector(".ps-progress-text").textContent, "Working…");
});

test("values outside the range are clamped", () => {
  const el = mount("ps-progress", { label: "Upload", value: 150 });
  assert.equal(bar(el).getAttribute("aria-valuenow"), "100");
  assert.equal(el.querySelector(".ps-progress-text").textContent, "100%");
});

test("attributes set value and label", () => {
  const el = document.createElement("ps-progress");
  el.setAttribute("label", "Backup");
  el.setAttribute("value", "50");
  document.body.append(el);
  assert.equal(bar(el).getAttribute("aria-valuenow"), "50");
  el.removeAttribute("value");
  assert.equal(bar(el).hasAttribute("aria-valuenow"), false);
});
