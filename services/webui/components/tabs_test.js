import { events, mount, press, reset } from "./testing/dom.js";
import "./tabs.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const tabs = [
  { id: "general", label: "General" },
  { id: "filters", label: "Filters" },
  { id: "storage", label: "Storage" },
];

const selected = (el) => el.querySelector("[aria-selected=true]").textContent;

test("tabs and panels reference each other and only the selected panel shows", () => {
  const el = mount("ps-tabs", { tabs, selected: "filters", label: "Feed settings" });
  assert.equal(el.querySelector("[role=tablist]").getAttribute("aria-label"), "Feed settings");
  for (const tab of el.querySelectorAll("[role=tab]")) {
    const panel = el.querySelector(`#${tab.getAttribute("aria-controls")}`);
    assert.equal(panel.getAttribute("role"), "tabpanel");
    assert.equal(panel.getAttribute("aria-labelledby"), tab.id);
    assert.equal(panel.hidden, tab.getAttribute("aria-selected") !== "true");
  }
  assert.equal(selected(el), "Filters");
  assert.deepEqual(el.querySelectorAll("[role=tab]").map((t) => t.getAttribute("tabindex")), ["-1", "0", "-1"]);
});

test("arrow keys wrap, Home and End jump, and focus follows selection", () => {
  const el = mount("ps-tabs", { tabs, selected: "general" });
  const changes = events(el, "ps-tab-change");
  const tablist = el.querySelector("[role=tablist]");
  press(tablist, "ArrowLeft");
  assert.equal(selected(el), "Storage");
  assert.equal(document.activeElement.textContent, "Storage");
  press(tablist, "ArrowRight");
  press(tablist, "ArrowRight");
  press(tablist, "End");
  press(tablist, "Home");
  assert.deepEqual(changes, [{ id: "storage" }, { id: "general" }, { id: "filters" }, { id: "storage" }, { id: "general" }]);
  assert.deepEqual(el.querySelectorAll("[role=tab]").map((t) => t.getAttribute("tabindex")), ["0", "-1", "-1"]);
});

test("clicking a tab selects it; panel content survives selection changes", () => {
  const el = mount("ps-tabs", { tabs });
  el.panel("storage").append("S3 bucket");
  const changes = events(el, "ps-tab-change");
  el.querySelectorAll("[role=tab]")[2].click();
  assert.deepEqual(changes, [{ id: "storage" }]);
  assert.equal(el.panel("storage").hidden, false);
  assert.equal(el.panel("storage").textContent, "S3 bucket");
  el.selected = "general";
  assert.equal(el.panel("storage").textContent, "S3 bucket");
  assert.equal(el.panel("storage").hidden, true);
});

test("without a valid selection the first tab is selected", () => {
  const el = mount("ps-tabs", { tabs, selected: "missing" });
  assert.equal(selected(el), "General");
});

test("a vertical set says so and takes Up and Down as well", () => {
  const el = mount("ps-tabs", { tabs, selected: "general", orientation: "vertical" });
  const list = el.querySelector("[role=tablist]");
  assert.equal(list.getAttribute("aria-orientation"), "vertical");
  press(el.querySelector("[aria-selected=true]"), "ArrowDown");
  assert.equal(selected(el), "Filters");
  press(el.querySelector("[aria-selected=true]"), "ArrowUp");
  assert.equal(selected(el), "General");
  press(el.querySelector("[aria-selected=true]"), "ArrowRight");
  assert.equal(selected(el), "Filters");
  el.orientation = "horizontal";
  assert.equal(list.getAttribute("aria-orientation"), "horizontal");
  press(el.querySelector("[aria-selected=true]"), "ArrowDown");
  assert.equal(selected(el), "Filters", "a horizontal set leaves Up and Down to the page");
});

test("a tab that needs attention is marked and says so, and the mark goes when it is fixed", () => {
  const el = mount("ps-tabs", { tabs, selected: "general", invalid: ["storage"] });
  const tab = el.querySelectorAll("[role=tab]")[2];
  assert.equal(tab.textContent, "Storage!, needs attention");
  assert.equal(tab.querySelector(".ps-tab-mark [aria-hidden]").textContent, "!");
  assert.equal(el.querySelectorAll("[role=tab]")[0].textContent, "General");
  const panel = el.panel("storage");
  el.invalid = [];
  assert.equal(tab.textContent, "Storage");
  assert.equal(el.panel("storage"), panel, "marking does not rebuild the panels");
});
