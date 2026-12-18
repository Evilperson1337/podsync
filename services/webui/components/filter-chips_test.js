import { events, mount, reset } from "./testing/dom.js";
import "./filter-chips.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const options = [
  { id: "failed", label: "Failed" },
  { id: "queued", label: "Queued" },
  { id: "published", label: "Published" },
];

const pressed = (el) => el.querySelectorAll("[aria-pressed=true]").map((b) => b.textContent);

test("is a labelled group of toggle buttons showing the selection", () => {
  const el = mount("ps-filter-chips", { options, selected: new Set(["queued"]), label: "Status" });
  assert.equal(el.querySelector("[role=group]").getAttribute("aria-label"), "Status");
  assert.equal(el.querySelectorAll("button").length, 3);
  assert.deepEqual(pressed(el), ["✓ Queued"]);
});

test("toggling a chip emits the selection in option order and keeps focus on it", () => {
  const el = mount("ps-filter-chips", { options, selected: ["published"] });
  const changes = events(el, "ps-filter-change");
  const failed = el.querySelector('[data-key="failed"]');
  failed.focus();
  failed.click();
  assert.deepEqual(changes, [{ selected: ["failed", "published"] }]);
  assert.deepEqual(pressed(el), ["✓ Failed", "✓ Published"]);
  assert.equal(document.activeElement.getAttribute("data-key"), "failed");

  el.querySelector('[data-key="published"]').click();
  assert.deepEqual(changes[1], { selected: ["failed"] });
});
