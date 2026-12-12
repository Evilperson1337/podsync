import { events, mount, reset } from "./testing/dom.js";
import "./steps.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const STEPS = [
  { id: "source", label: "Source", hint: "Find a channel" },
  { id: "metadata", label: "Metadata" },
  { id: "review", label: "Review" },
];

const items = (el) => el.querySelectorAll("li");

test("lists the steps in order inside a named navigation landmark", () => {
  const el = mount("ps-steps", { steps: STEPS, current: "source", label: "Add feed steps" });
  assert.equal(el.querySelector("nav").getAttribute("aria-label"), "Add feed steps");
  assert.deepEqual(
    items(el).map((li) => li.querySelector(".ps-step-label").textContent),
    ["Source", "Metadata", "Review"],
  );
  assert.equal(items(el)[0].querySelector(".ps-step-hint").textContent, "Find a channel");
  assert.equal(items(el)[1].querySelector(".ps-step-hint"), null);
});

test("marks the current step and says what each step is", () => {
  const el = mount("ps-steps", { steps: STEPS, current: "metadata", done: ["source"] });
  const [source, metadata, review] = items(el);
  assert.equal(metadata.querySelector("[aria-current]").getAttribute("aria-current"), "step");
  assert.equal(metadata.querySelector(".ps-visually-hidden").textContent, ", current step");
  assert.equal(source.querySelector(".ps-visually-hidden").textContent, ", done");
  assert.equal(review.querySelector(".ps-visually-hidden").textContent, ", not reached yet");
  assert.equal(source.querySelector(".ps-step-mark").textContent, "✓");
  assert.equal(review.querySelector(".ps-step-mark").textContent, "03");
  assert.equal(source.querySelector(".ps-step-mark").getAttribute("aria-hidden"), "true");
});

test("a step done is a button back to it; the current step and steps ahead are not", () => {
  const el = mount("ps-steps", { steps: STEPS, current: "metadata", done: ["source"] });
  const [source, metadata, review] = items(el);
  assert.equal(metadata.querySelector("button"), null);
  assert.equal(review.querySelector("button"), null);
  const chosen = events(el, "ps-step-select");
  source.querySelector("button").click();
  assert.deepEqual(chosen, [{ id: "source" }]);
});

test("a step with problems says so and can be opened", () => {
  const el = mount("ps-steps", { steps: STEPS, current: "review", done: ["source", "metadata"], invalid: ["source"] });
  const [source] = items(el);
  assert.ok(source.classList.contains("is-invalid"));
  assert.equal(source.querySelector(".ps-step-mark").textContent, "!");
  assert.equal(source.querySelector(".ps-visually-hidden").textContent, ", needs attention");
  assert.ok(source.querySelector("button"));
});

test("keeps focus on a step button when it is drawn again", () => {
  const el = mount("ps-steps", { steps: STEPS, current: "review", done: ["source", "metadata"] });
  items(el)[0].querySelector("button").focus();
  el.invalid = ["source"];
  assert.equal(document.activeElement, items(el)[0].querySelector("button"));
});

test("a locked list, for a finished task, has no way back", () => {
  const el = mount("ps-steps", { steps: STEPS, current: "review", done: ["source", "metadata"], locked: true });
  assert.equal(el.querySelector("button"), null);
  assert.equal(items(el)[0].querySelector(".ps-visually-hidden").textContent, ", done");
});
