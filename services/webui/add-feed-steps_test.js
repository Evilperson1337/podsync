import { STEPS, next, previous, reachable, readStep, stepIndex, stepOf, stepSearch } from "./add-feed-steps.js";
import { test } from "node:test";
import assert from "node:assert/strict";

test("the steps run from the source to the first update", () => {
  assert.deepEqual(
    STEPS.map((step) => step.id),
    ["source", "metadata", "settings", "review", "processing"],
  );
  assert.equal(stepIndex("review"), 3);
  assert.equal(stepOf("metadata").label, "Metadata");
});

test("Next stops at Review and Back at Source; nothing goes back from Processing", () => {
  assert.equal(next("source"), "metadata");
  assert.equal(next("settings"), "review");
  assert.equal(next("review"), null, "Processing comes only from a save");
  assert.equal(next("processing"), null);
  assert.equal(previous("metadata"), "source");
  assert.equal(previous("source"), null);
  assert.equal(previous("processing"), null);
});

test("each step round-trips through the address", () => {
  for (const { id } of STEPS) assert.equal(readStep(stepSearch(id, "creator")).step, id);
  assert.equal(stepSearch("source"), "", "Source is the page's own address");
  assert.equal(stepSearch("settings"), "?step=settings");
  assert.equal(stepSearch("processing", "my show"), "?step=processing&feed=my+show");
  assert.deepEqual(readStep("?step=processing&feed=my+show"), { step: "processing", feedId: "my show" });
  assert.deepEqual(readStep("?step=nonsense"), { step: "source", feedId: "" });
  assert.deepEqual(readStep(""), { step: "source", feedId: "" });
});

test("a step opens only when every step before it passes its checks", () => {
  const failing = (bad) => ({ saved: false, fails: (step) => bad.includes(step) });
  assert.equal(reachable("review", failing([])), "review");
  assert.equal(reachable("review", failing(["metadata", "settings"])), "metadata", "the first step that fails");
  assert.equal(reachable("settings", failing(["settings"])), "settings", "the step itself may still fail");
  assert.equal(reachable("source", failing(["source"])), "source");
  assert.equal(reachable("processing", failing([])), "review", "not before the save");
  assert.equal(reachable("metadata", { saved: true, fails: () => false }), "processing", "after the save, only Processing");
});
