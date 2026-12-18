import { createBackLinks } from "./back-links.js";
import { test } from "node:test";
import assert from "node:assert/strict";

// A sessionStorage stand-in.
function fakeStorage(initial = {}) {
  const items = new Map(Object.entries(initial));
  return {
    items,
    get length() {
      return items.size;
    },
    key: (i) => [...items.keys()][i] ?? null,
    getItem: (key) => (items.has(key) ? items.get(key) : null),
    setItem: (key, value) => items.set(key, String(value)),
    removeItem: (key) => items.delete(key),
  };
}

test("an episode's way back is its podcast with the episode filters it was left with", () => {
  const links = createBackLinks(fakeStorage());
  links.keep("feed", { feedId: "news.daily" }, "?q=pilot&status=error&sort=oldest");
  assert.equal(links.feed("news.daily"), "/app/feeds/news%2Edaily?q=pilot&status=error&sort=oldest");
  assert.equal(links.feed("talk"), "/app/feeds/talk", "another podcast keeps its own filters");

  links.keep("feed", { feedId: "news.daily" }, "");
  assert.equal(links.feed("news.daily"), "/app/feeds/news%2Edaily", "clearing the filters clears the way back");
});

test("a podcast's way back is the Library with its filters", () => {
  const storage = fakeStorage();
  const links = createBackLinks(storage);
  links.keep("library", {}, "?category=News");
  assert.equal(links.library(), "/app/?category=News");
  // Kept for the tab: a new page load reads the same storage.
  assert.equal(createBackLinks(storage).library(), "/app/?category=News");
});

test("pages that are not lists keep nothing", () => {
  const storage = fakeStorage();
  createBackLinks(storage).keep("episode", { feedId: "news.daily", episodeId: "ep 1" }, "?x=1");
  assert.equal(storage.length, 0);
});

test("only a query string is used, so a stored value cannot send the way back elsewhere", () => {
  const links = createBackLinks(fakeStorage({ "podsync.library-search": "//evil.example/", "podsync.feed-search:talk": "javascript:alert(1)" }));
  assert.equal(links.library(), "/app/");
  assert.equal(links.feed("talk"), "/app/feeds/talk");
});

test("forget drops every kept filter and nothing else", () => {
  const storage = fakeStorage({ other: "kept" });
  const links = createBackLinks(storage);
  links.keep("library", {}, "?q=a");
  links.keep("feed", { feedId: "a" }, "?q=b");
  links.keep("feed", { feedId: "b" }, "?q=c");
  links.forget();
  assert.deepEqual([...storage.items.keys()], ["other"]);
});

test("refused storage leaves the way back unfiltered", () => {
  const refuse = () => {
    throw new Error("SecurityError");
  };
  const links = createBackLinks({ getItem: refuse, setItem: refuse, removeItem: refuse, key: refuse, length: 0 });
  links.keep("feed", { feedId: "a" }, "?q=b");
  assert.equal(links.feed("a"), "/app/feeds/a");
  assert.equal(links.library(), "/app/");
  links.forget();
});
