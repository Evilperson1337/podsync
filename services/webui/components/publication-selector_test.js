import { change, events, mount, reset } from "./testing/dom.js";
import "./publication-selector.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const feeds = [
  { id: "news", title: "Daily News" },
  { id: "talks", title: "Tech Talks" },
];

test("is a labelled select of feeds by id, showing the selected one", () => {
  const el = mount("ps-publication-selector", { feeds, selected: "talks" });
  const select = el.querySelector("label select");
  assert.equal(el.querySelector("label span").textContent, "Publication");
  assert.deepEqual(
    select.querySelectorAll("option").map((o) => [o.getAttribute("value"), o.textContent]),
    [["news", "Daily News"], ["talks", "Tech Talks"]],
  );
  assert.equal(select.value, "talks");
});

test("choosing a feed emits its stable id", () => {
  const el = mount("ps-publication-selector", { feeds, selected: "news" });
  const picks = events(el, "ps-select");
  change(el.querySelector("select"), "talks");
  assert.deepEqual(picks, [{ id: "talks" }]);
});

test("with no feeds the select is disabled and says so", () => {
  const el = mount("ps-publication-selector", { feeds: [] });
  assert.equal(el.querySelector("select").disabled, true);
  assert.equal(el.querySelector("option").textContent, "No publications yet");
});
