import { createStepFlow } from "./step-flow.js";
import { test } from "node:test";
import assert from "node:assert/strict";

// Test data: a flow without a value on its last step, as First-run setup has.
const flow = createStepFlow([
  { id: "one", label: "One" },
  { id: "two", label: "Two" },
  { id: "check", label: "Check" },
  { id: "after", label: "After" },
]);

test("the first step is the bare address and an unknown step reads as the first", () => {
  assert.equal(flow.stepSearch("one"), "");
  assert.equal(flow.stepSearch("two"), "?step=two");
  assert.deepEqual(flow.readStep("?step=nope"), { step: "one", after: "" });
  assert.deepEqual(flow.readStep("?step=check"), { step: "check", after: "" });
});

test("without a param the last step carries nothing in the address", () => {
  assert.equal(flow.stepSearch("after", "ignored"), "?step=after");
  assert.equal(flow.readStep("?step=after&feed=x").after, "");
});

test("a step is reachable only when every step before it passes, and the last only after the save", () => {
  const fails = (id) => id === "two";
  assert.equal(flow.reachable("check", { saved: false, fails }), "two");
  assert.equal(flow.reachable("after", { saved: false, fails: () => false }), "check");
  assert.equal(flow.reachable("one", { saved: true, fails }), "after");
});

test("next stops at the review and previous stops at the first step and after the save", () => {
  assert.equal(flow.next("two"), "check");
  assert.equal(flow.next("check"), null);
  assert.equal(flow.previous("one"), null);
  assert.equal(flow.previous("check"), "two");
  assert.equal(flow.previous("after"), null);
  assert.equal(flow.stepOf("check").label, "Check");
  assert.equal(flow.stepIndex("after"), 3);
});
