import { change, events, mount, reset } from "./testing/dom.js";
import "./rule-builder.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const fields = [
  { id: "title", label: "Title" },
  { id: "duration", label: "Duration" },
];
const ops = [
  { id: "contains", label: "contains" },
  { id: "lt", label: "is less than" },
];

const labels = (el) => el.querySelectorAll("label").map((label) => label.querySelector(".ps-visually-hidden").textContent);

test("every control in every rule is labelled", () => {
  const el = mount("ps-rule-builder", { fields, ops, rules: [{ field: "duration", op: "lt", value: "60" }], label: "Skip episodes when" });
  assert.equal(el.querySelector("legend").textContent, "Skip episodes when");
  assert.deepEqual(labels(el), ["Rule 1 field", "Rule 1 condition", "Rule 1 value"]);
  assert.equal(el.querySelector("li button").getAttribute("aria-label"), "Remove rule 1");
  assert.equal(el.querySelector("select").value, "duration");
});

test("adding a rule starts from the first field and condition and focuses it", () => {
  const el = mount("ps-rule-builder", { fields, ops });
  const changes = events(el, "ps-rules-change");
  el.querySelector('[data-key="add"]').click();
  assert.deepEqual(changes, [{ rules: [{ field: "title", op: "contains", value: "" }] }]);
  assert.equal(document.activeElement, el.querySelector("select"));
});

test("editing a rule emits the whole list without rebuilding the row", () => {
  const el = mount("ps-rule-builder", { fields, ops, rules: [{ field: "title", op: "contains", value: "" }] });
  const changes = events(el, "ps-rules-change");
  const input = el.querySelector("input");
  input.focus();
  change(input, "trailer");
  change(el.querySelectorAll("select")[1], "lt");
  assert.equal(el.querySelector("input"), input);
  assert.equal(document.activeElement, input);
  assert.deepEqual(changes.at(-1), { rules: [{ field: "title", op: "lt", value: "trailer" }] });
});

test("removing a rule emits the rest and keeps focus inside the builder", () => {
  const rules = [
    { field: "title", op: "contains", value: "a" },
    { field: "title", op: "contains", value: "b" },
  ];
  const el = mount("ps-rule-builder", { fields, ops, rules });
  const changes = events(el, "ps-rules-change");
  el.querySelector('[aria-label="Remove rule 1"]').click();
  assert.deepEqual(changes, [{ rules: [{ field: "title", op: "contains", value: "b" }] }]);
  assert.equal(document.activeElement.getAttribute("aria-label"), "Remove rule 1");
  el.querySelector('[aria-label="Remove rule 1"]').click();
  assert.equal(document.activeElement.textContent, "Add rule");
});
