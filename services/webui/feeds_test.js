import { createFeeds, LIBRARY_PATH, TITLE_TTL_MS } from "./feeds.js";
import { test } from "node:test";
import assert from "node:assert/strict";

const library = (...feeds) => ({ status: 200, ok: true, body: { feeds } });

function setup(...answers) {
  const calls = [];
  let clock = 1000;
  const api = { request: async (path) => (calls.push(path), answers.shift() ?? { status: 0, ok: false, body: null }) };
  const feeds = createFeeds({ api, now: () => clock });
  return { feeds, calls, tick: (ms) => (clock += ms) };
}

test("a title is looked up once and kept for a short while", async () => {
  const { feeds, calls, tick } = setup(library({ id: "news", title: "Morning News" }, { id: "raw", title: "" }), library({ id: "news", title: "Evening News" }));
  const [a, b] = await Promise.all([feeds.title("news"), feeds.title("news")]);
  assert.deepEqual([a, b], ["Morning News", "Morning News"]);
  assert.deepEqual(calls, [LIBRARY_PATH], "concurrent lookups share one request");
  assert.equal(await feeds.title("raw"), "raw", "an empty title falls back to the ID");
  assert.equal(await feeds.title("gone"), "gone", "an unknown feed is named by its ID");
  assert.equal(calls.length, 1);
  tick(TITLE_TTL_MS + 1);
  assert.equal(await feeds.title("news"), "Evening News");
  assert.equal(calls.length, 2);
});

test("the Library's load refreshes the cache", async () => {
  const { feeds, calls } = setup(library({ id: "news", title: "Old" }), library({ id: "news", title: "Renamed" }));
  assert.equal(await feeds.title("news"), "Old");
  const outcome = await feeds.load();
  assert.equal(outcome.status, 200, "load hands the outcome to its caller");
  assert.equal(await feeds.title("news"), "Renamed");
  assert.equal(calls.length, 2);
});

test("a failed lookup never fails: the ID stands in", async () => {
  const { feeds } = setup({ status: 503, ok: false, body: null });
  assert.equal(await feeds.title("news"), "news");
});
