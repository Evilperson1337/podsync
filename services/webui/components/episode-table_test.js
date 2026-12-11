import { events, mount, reset } from "./testing/dom.js";
import "./episode-table.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const episodes = [
  { id: "ep-1", title: "Pilot", published: "2026-03-04T10:00:00Z", duration: 3725, status: "published" },
  { id: "ep-2", title: "Second", published: "2026-03-11T10:00:00Z", duration: 59, status: "error" },
];

test("is a table with a caption and scoped headers", () => {
  const el = mount("ps-episode-table", { episodes, caption: "Daily News episodes" });
  assert.equal(el.querySelector("caption").textContent, "Daily News episodes");
  assert.deepEqual(
    el.querySelectorAll("thead th").map((th) => [th.textContent, th.getAttribute("scope")]),
    [["Title", "col"], ["Published", "col"], ["Duration", "col"], ["Status", "col"]],
  );
  assert.equal(el.querySelectorAll("tbody th[scope=row]").length, 2);
});

test("each row is keyed by episode id and shows its date, duration and status", () => {
  const el = mount("ps-episode-table", { episodes });
  const row = el.querySelector('[data-episode-id="ep-1"]');
  assert.equal(row.querySelector("time").getAttribute("datetime"), "2026-03-04T10:00:00Z");
  assert.equal(row.querySelector("time").textContent, "2026-03-04");
  assert.equal(row.querySelector('[data-label="Duration"]').textContent, "1:02:05");
  assert.equal(row.querySelector('[data-label="Status"]').textContent, "Published");
  assert.equal(el.querySelector('[data-episode-id="ep-2"] [data-label="Duration"]').textContent, "0:59");
  assert.equal(el.querySelector('[data-episode-id="ep-2"] [data-label="Status"]').textContent, "Failed");
});

test("every cell carries a label for the stacked narrow layout", () => {
  const el = mount("ps-episode-table", { episodes });
  for (const cell of el.querySelectorAll("tbody td, tbody th")) assert.ok(cell.getAttribute("data-label"));
});

test("activating a title asks to open that episode", () => {
  const el = mount("ps-episode-table", { episodes });
  const opens = events(el, "ps-open-episode");
  el.querySelector('[data-episode-id="ep-2"] button').click();
  assert.deepEqual(opens, [{ id: "ep-2" }]);
});

test("an empty list says so inside the table", () => {
  const el = mount("ps-episode-table", { episodes: [] });
  assert.equal(el.querySelector("tbody").textContent, "No episodes yet.");
});
