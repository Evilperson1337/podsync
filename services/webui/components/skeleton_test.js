import { mount, reset } from "./testing/dom.js";
import "./skeleton.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

test("is busy, hides its placeholder lines, and says Loading to assistive technology", () => {
  const el = mount("ps-skeleton", { lines: 4 });
  assert.equal(el.getAttribute("aria-busy"), "true");
  assert.equal(el.querySelector("[aria-hidden=true]").querySelectorAll(".ps-skeleton-line").length, 4);
  assert.equal(el.querySelector(".ps-visually-hidden").textContent, "Loading");
});

test("the lines attribute and a custom label are honoured", () => {
  const el = document.createElement("ps-skeleton");
  el.setAttribute("lines", "2");
  el.setAttribute("label", "Loading episodes");
  document.body.append(el);
  assert.equal(el.querySelectorAll(".ps-skeleton-line").length, 2);
  assert.equal(el.querySelector(".ps-visually-hidden").textContent, "Loading episodes");
});
