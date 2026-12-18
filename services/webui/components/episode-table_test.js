import { events, mount, reset } from "./testing/dom.js";
import "./episode-table.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const episodes = [
  { id: "ep-1", title: "Pilot", href: "/app/feeds/news/episodes/ep-1", published: "2026-03-04T10:00:00Z", duration: 3725, status: "published", playable: true },
  { id: "ep-2", title: "Second", href: "/app/feeds/news/episodes/ep-2", published: "2026-03-11T10:00:00Z", duration: 59, status: "error", playable: false },
];

test("is a table with a caption and scoped headers", () => {
  const el = mount("ps-episode-table", { episodes, caption: "Daily News episodes" });
  assert.equal(el.querySelector("caption").textContent, "Daily News episodes");
  assert.deepEqual(
    el.querySelectorAll("thead th").map((th) => [th.textContent, th.getAttribute("scope")]),
    [["Title", "col"], ["Published", "col"], ["Duration", "col"], ["Status", "col"], ["Listen", "col"]],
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

test("each title links to the episode's page", () => {
  const el = mount("ps-episode-table", { episodes });
  const link = el.querySelector('[data-episode-id="ep-2"] th a');
  assert.equal(link.getAttribute("href"), "/app/feeds/news/episodes/ep-2");
  assert.equal(link.textContent, "Second");
});

test("Play asks to play a playable episode, and is disabled with its reason otherwise", () => {
  const el = mount("ps-episode-table", { episodes });
  const plays = events(el, "ps-play-episode");
  const play = el.querySelector('[data-episode-id="ep-1"] button');
  assert.equal(play.getAttribute("aria-label"), "Play Pilot", "the name starts with the visible word");
  play.click();
  assert.deepEqual(plays, [{ id: "ep-1" }]);

  const blocked = el.querySelector('[data-episode-id="ep-2"] button');
  assert.equal(blocked.hasAttribute("disabled"), true);
  const why = el.querySelector(`#${blocked.getAttribute("aria-describedby")}`);
  assert.equal(why.textContent, "Not downloaded yet");
});

test("an empty list says so inside the table", () => {
  const el = mount("ps-episode-table", { episodes: [] });
  assert.equal(el.querySelector("tbody").textContent, "No episodes yet.");
  assert.equal(el.querySelector("tbody td").getAttribute("colspan"), "5");
});
