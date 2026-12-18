import { change, mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { createFeeds } from "./feeds.js";
import { ADMINISTRATOR, LISTENER } from "./routes.js";
import { inProduction, lastResult, lifecycleWords, mountLibrary, needsAttention, readFilters, selectFeeds, writeFilters } from "./library.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

// Test data: what GET /api/v1/library and GET /api/v1/operations answer.
const NEWS = {
  id: "news.daily",
  title: "Morning News",
  author: "Ada Lane",
  category: "News",
  provider: "youtube",
  url: "https://www.youtube.com/channel/UCmorning",
  format: "audio",
  episodes: { published: 10, error: 2 },
  last_success_at: "2026-12-01T10:00:00Z",
  last_failure_at: "2026-12-02T10:00:00Z",
  last_failure: "The source answered 403.",
  artwork_url: "/api/v1/feeds/news.daily/artwork?v=1",
};
const NIGHT = { id: "new", title: "Night Shift", author: "", category: "Music", provider: "soundcloud", format: "audio", episodes: { published: 3 }, last_success_at: "2026-12-03T10:00:00Z" };
const TALK = { id: "talk", title: "Another Talk", author: "Zed", category: "News", provider: "rumble", format: "video", episodes: {} };
const FEEDS = [NEWS, NIGHT, TALK];

const ok = (body) => ({ status: 200, ok: true, method: "GET", body });
const library = (feeds = FEEDS) => ok({ feeds });
const operations = (...ops) => ok({ operations: ops });
const RUNNING = { id: "op1", kind: "feed-update", label: "Update talk", feed_id: "talk", state: "running", progress: 0.4 };
const lost = { status: 0, ok: false, method: "GET", body: null };
const broken = { status: 500, ok: false, method: "GET", body: { error: { kind: "internal", message: "The database is locked." }, correlation_id: "corr-42" } };

// setup mounts the Library on a shell. answers maps an API path to its replies in order; the last
// reply repeats.
function setup({ search = "", role = ADMINISTRATOR, answers = {} } = {}) {
  const queues = { "/api/v1/library": [library()], "/api/v1/operations": [operations(RUNNING)], ...answers };
  const calls = [];
  const api = {
    request: async (path) => {
      calls.push(path);
      const queue = queues[path];
      return queue.length > 1 ? queue.shift() : queue[0];
    },
  };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/", search } });
  const finish = new Set();
  const ops = { onFinish: (fn) => (finish.add(fn), () => finish.delete(fn)) };
  const visibility = fakeVisibility();
  const replaced = [];
  const navigated = [];
  const view = mountLibrary({
    api,
    states,
    operations: ops,
    feeds: createFeeds({ api }),
    role,
    search,
    replace: (s) => replaced.push(s),
    navigate: (p) => navigated.push(p),
    visibility,
    announceDelay: 0,
  });
  shell.stage.append(view.page);
  return { shell, view, page: view.page, calls, queues, replaced, navigated, finish, visibility };
}

function fakeVisibility() {
  const listeners = new Set();
  return {
    visibilityState: "visible",
    addEventListener: (type, fn) => type === "visibilitychange" && listeners.add(fn),
    removeEventListener: (type, fn) => listeners.delete(fn),
    listeners,
    show() {
      for (const fn of [...listeners]) fn();
    },
  };
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0));
const cards = (page) => page.querySelectorAll(".ps-library-card").map((li) => li.getAttribute("data-feed-id"));
const section = (page, title) => page.querySelectorAll("section").find((s) => s.querySelector("h2").textContent === title);
const button = (root, text) => root.querySelectorAll("button").find((b) => b.textContent.trim() === text);
const chip = (page, group, text) => page.querySelector(`ps-filter-chips[label="${group}"]`)?.querySelectorAll("button").find((b) => b.textContent.includes(text));

// --- The model. ---

test("filters round-trip through the query string, defaults left out", () => {
  const filters = { q: "night shift", sources: ["youtube", "rumble"], categories: ["News & Politics"], sort: "author" };
  const search = writeFilters(filters);
  assert.equal(search, "?q=night+shift&source=youtube&source=rumble&category=News+%26+Politics&sort=author");
  assert.deepEqual(readFilters(search), filters);
  assert.equal(writeFilters(readFilters("")), "");
  assert.deepEqual(readFilters("?sort=sideways&source=&source=vimeo&source=vimeo"), { q: "", sources: ["vimeo"], categories: [], sort: "title" });
});

test("search matches title, author, ID or address; sources and categories match any selected value", () => {
  const all = { q: "", sources: [], categories: [], sort: "title" };
  const ids = (filters) => selectFeeds(FEEDS, { ...all, ...filters }).map((f) => f.id);
  assert.deepEqual(ids({ q: "  ADA " }), ["news.daily"]);
  assert.deepEqual(ids({ q: "new" }), ["news.daily", "new"], "the ID too");
  assert.deepEqual(ids({ q: "UCmorning" }), ["news.daily"], "and the source address");
  assert.deepEqual(ids({ sources: ["youtube", "rumble"] }), ["talk", "news.daily"]);
  assert.deepEqual(ids({ categories: ["News"], sources: ["rumble"] }), ["talk"]);
  assert.deepEqual(ids({ q: "zzz" }), []);
});

test("sort orders by title either way, or by author with authorless feeds last", () => {
  const order = (sort) => selectFeeds(FEEDS, { q: "", sources: [], categories: [], sort }).map((f) => f.title);
  assert.deepEqual(order("title"), ["Another Talk", "Morning News", "Night Shift"]);
  assert.deepEqual(order("title-desc"), ["Night Shift", "Morning News", "Another Talk"]);
  assert.deepEqual(order("author"), ["Morning News", "Another Talk", "Night Shift"]);
});

test("a feed needs attention when its newest result is a failure", () => {
  assert.equal(lastResult(NEWS), "failed");
  assert.equal(lastResult(NIGHT), "succeeded");
  assert.equal(lastResult(TALK), "new");
  assert.equal(lastResult({ ...NEWS, last_success_at: "2026-12-05T00:00:00Z" }), "succeeded", "a later success clears it");
  assert.equal(lastResult({ last_failure_at: "2026-12-05T00:00:00Z" }), "failed");
  assert.deepEqual(needsAttention(FEEDS).map((f) => f.id), ["news.daily"]);
});

test("in production is each queued or running feed update of a known feed, running first", () => {
  const ops = [
    { id: "a", kind: "feed-update", feed_id: "new", state: "queued" },
    { id: "b", kind: "feed-update", feed_id: "talk", state: "running" },
    { id: "c", kind: "feed-update", feed_id: "news.daily", state: "succeeded" },
    { id: "d", kind: "signature-job", feed_id: "news.daily", state: "running" },
    { id: "e", kind: "feed-update", feed_id: "gone", state: "running" },
  ];
  assert.deepEqual(inProduction(FEEDS, ops).map(({ operation }) => operation.id), ["b", "a"]);
});

// --- The view, in each state. ---

test("loading shows a skeleton, then every feed as a card linking to its page", async () => {
  const { page, calls } = setup();
  assert.ok(page.querySelector(".ps-library-status ps-skeleton"), "loading");
  assert.ok(page.querySelector(".ps-library-content").hidden);
  await settle();
  assert.deepEqual(calls.sort(), ["/api/v1/library", "/api/v1/operations"]);
  assert.equal(page.querySelector(".ps-library-status").children.length, 0);
  assert.deepEqual(cards(page), ["talk", "news.daily", "new"]);

  const links = page.querySelectorAll(".ps-library-cover").map((a) => a.getAttribute("href"));
  assert.deepEqual(links, ["/app/feeds/talk", "/app/feeds/news%2Edaily", "/app/feeds/%6Eew"], "IDs are encoded by href()");

  const news = page.querySelector('[data-feed-id="news.daily"]');
  const art = news.querySelector("ps-artwork-card");
  assert.equal(art.heading, "Morning News");
  assert.equal(art.subtitle, "Ada Lane");
  assert.equal(art.src, "/api/v1/feeds/news.daily/artwork?v=1");
  assert.match(news.textContent, /News · Audio · YouTube/);
  assert.equal(news.querySelector("ps-status-label").status, "failed");
  assert.match(news.textContent, /12 episodes · 2 failed/);
  assert.match(news.textContent, /Last update failed/);
  assert.equal(news.querySelector("time").getAttribute("datetime"), NEWS.last_failure_at);

  const talk = page.querySelector('[data-feed-id="talk"]');
  assert.equal(talk.querySelector("ps-artwork-card").src, "", "no artwork: the card's placeholder");
  assert.equal(talk.querySelector("ps-status-label").status, "running", "an update under way");
  assert.match(talk.textContent, /Not updated yet/);
  assert.match(talk.textContent, /Video · Rumble/);

  assert.equal(page.querySelector(".ps-library-summary").textContent, "3 feeds in the collection · 1 update running.");
  assert.equal(page.querySelector(".ps-library-count").textContent, "3 of 3 feeds");
});

test("independent lifecycle flags are shown on a feed card", async () => {
  const paused = { ...NEWS, paused: true, archived: true, unpublished: true, retired: false };
  assert.deepEqual(lifecycleWords(paused), ["Paused", "Archived", "Unpublished"]);
  assert.deepEqual(lifecycleWords(NEWS), []);
  const { page } = setup({ answers: { "/api/v1/library": [library([paused, NIGHT, TALK])] } });
  await settle();
  const card = page.querySelector('[data-feed-id="news.daily"]');
  assert.match(card.querySelector(".ps-library-lifecycle").textContent, /Paused · Archived · Unpublished/);
});

test("needs attention and in production come from the data", async () => {
  const { page } = setup();
  await settle();
  const attention = section(page, "Needs attention");
  assert.equal(attention.hidden, false);
  assert.equal(attention.querySelector("a").getAttribute("href"), "/app/feeds/news%2Edaily");
  assert.match(attention.textContent, /The source answered 403\./);

  const production = section(page, "In production");
  assert.equal(production.hidden, false);
  assert.equal(production.querySelector("a").textContent, "Another Talk");
  assert.equal(production.querySelector("ps-status-label").status, "running");
  assert.equal(production.querySelector("ps-progress").value, 40);
});

test("with nothing failing or running, those sections are hidden", async () => {
  const { page } = setup({ answers: { "/api/v1/library": [library([NIGHT])], "/api/v1/operations": [operations()] } });
  await settle();
  assert.equal(section(page, "Needs attention").hidden, true);
  assert.equal(section(page, "In production").hidden, true);
  assert.equal(page.querySelector(".ps-library-summary").textContent, "1 feed in the collection · no updates running.");
  assert.equal(page.querySelector('ps-filter-chips[label="Source"]').parentElement.hidden, true, "a filter with one choice is not offered");
});

test("an empty installation offers an administrator Add feed", async () => {
  const { page, navigated } = setup({ answers: { "/api/v1/library": [library([])] } });
  await settle();
  const empty = page.querySelector(".ps-library-status ps-empty-state");
  assert.match(empty.textContent, /No feeds yet/);
  assert.ok(page.querySelector(".ps-library-content").hidden);
  button(empty, "Add feed").click();
  assert.deepEqual(navigated, ["/app/feeds/new"]);
});

test("a listener sees the empty library without an action", async () => {
  const { page } = setup({ role: LISTENER, answers: { "/api/v1/library": [library([])] } });
  await settle();
  const empty = page.querySelector("ps-empty-state");
  assert.match(empty.textContent, /has not added any feeds/);
  assert.equal(empty.querySelector("button"), null);
});

test("a failed request shows the failure with its reference, and Retry loads again", async () => {
  const { page, calls } = setup({ answers: { "/api/v1/library": [broken, library()] } });
  await settle();
  const panel = page.querySelector(".ps-library-status ps-error-panel");
  assert.match(panel.textContent, /The database is locked\./);
  assert.match(panel.textContent, /corr-42/);
  button(panel, "Try again").click();
  await settle();
  assert.equal(calls.filter((p) => p === "/api/v1/library").length, 2);
  assert.deepEqual(cards(page), ["talk", "news.daily", "new"]);
  assert.equal(page.querySelector(".ps-library-status ps-error-panel"), null);
});

test("no connection on the first load is a failure with Retry, not a blank page", async () => {
  const { page } = setup({ answers: { "/api/v1/library": [lost] } });
  await settle();
  assert.match(page.querySelector("ps-error-panel").textContent, /Podsync could not be reached\./);
});

test("an expired session leaves the page to the shell", async () => {
  const { page } = setup({ answers: { "/api/v1/library": [{ status: 401, ok: false, body: null }] } });
  await settle();
  assert.ok(page.querySelector("ps-skeleton"));
  assert.equal(page.querySelector("ps-error-panel"), null);
});

test("offline after loading keeps the library visible, labelled stale, with the banner", async () => {
  const { page, shell, visibility } = setup({ answers: { "/api/v1/library": [library(), lost, library()] } });
  await settle();
  visibility.show();
  await settle();
  assert.deepEqual(cards(page), ["talk", "news.daily", "new"], "the last loaded content stays");
  const stale = page.querySelector(".ps-library-stale");
  assert.equal(stale.hidden, false);
  assert.match(stale.textContent, /may be out of date/);
  const banner = shell.notices.querySelector('[data-state="offline"]');
  assert.ok(banner, "the shared offline banner");
  button(banner, "Retry connection").click();
  await settle();
  assert.equal(shell.notices.querySelector('[data-state="offline"]'), null, "back online: banner gone");
  assert.equal(stale.hidden, true);
});

test("a failed refresh keeps the loaded library under the failure, labelled stale", async () => {
  const { page, visibility } = setup({ answers: { "/api/v1/library": [library(), broken] } });
  await settle();
  visibility.show();
  await settle();
  assert.ok(page.querySelector(".ps-library-status ps-error-panel"));
  assert.equal(page.querySelector(".ps-library-content").hidden, false);
  assert.equal(page.querySelector(".ps-library-stale").hidden, false);
});

test("operations that cannot be read are reported in their section; the collection still shows", async () => {
  const { page } = setup({ answers: { "/api/v1/operations": [broken] } });
  await settle();
  const production = section(page, "In production");
  assert.match(production.querySelector("ps-error-panel").textContent, /The database is locked\./);
  assert.deepEqual(cards(page), ["talk", "news.daily", "new"]);
  assert.equal(page.querySelector(".ps-library-summary").textContent, "3 feeds in the collection.");
});

// --- Search, filters and sort. ---

test("the address's query sets the search, filters and sort", async () => {
  const { page } = setup({ search: "?q=n&source=youtube&source=soundcloud&sort=title-desc" });
  await settle();
  assert.equal(page.querySelector("input[type=search]").value, "n");
  assert.equal(page.querySelector("select").value, "title-desc");
  assert.equal(chip(page, "Source", "YouTube").getAttribute("aria-pressed"), "true");
  assert.equal(chip(page, "Source", "Rumble").getAttribute("aria-pressed"), "false");
  assert.deepEqual(cards(page), ["new", "news.daily"]);
  assert.equal(page.querySelector(".ps-library-count").textContent, "2 of 3 feeds");
  assert.equal(button(page, "Clear filters").hidden, false);
});

test("changing the search, a chip or the sort keeps them in the address and announces the count", async () => {
  const { page, shell, replaced } = setup();
  await settle();
  const search = page.querySelector("input[type=search]");
  search.focus();
  change(search, "talk");
  assert.deepEqual(cards(page), ["talk"]);
  assert.equal(replaced.at(-1), "?q=talk");
  await settle();
  assert.equal(shell.announcer.textContent, "1 of 3 feeds shown.");
  assert.equal(document.activeElement, search, "focus stays in the search");

  change(search, "");
  const news = chip(page, "Category", "News");
  news.focus();
  news.click();
  assert.equal(replaced.at(-1), "?category=News");
  assert.deepEqual(cards(page), ["talk", "news.daily"]);
  assert.equal(document.activeElement.textContent.includes("News"), true, "focus stays on the chip");

  change(page.querySelector("select"), "author");
  assert.equal(replaced.at(-1), "?category=News&sort=author");
  assert.deepEqual(cards(page), ["news.daily", "talk"]);
});

test("no match shows the search state; filters stay until cleared", async () => {
  const { page, shell, replaced } = setup({ search: "?category=Music" });
  await settle();
  const search = page.querySelector("input[type=search]");
  change(search, "talk");
  const results = page.querySelector(".ps-library-results");
  const state = results.querySelector('[data-state="search"]');
  assert.ok(state, "the shared search state");
  assert.match(state.textContent, /No results for “talk”/);
  assert.match(shell.announcer.textContent, /No results for “talk”/);
  assert.equal(search.value, "talk", "the query is kept");
  assert.equal(chip(page, "Category", "Music").getAttribute("aria-pressed"), "true", "the filters are kept");
  assert.equal(replaced.at(-1), "?q=talk&category=Music");

  button(state, "Clear filters").click();
  assert.equal(search.value, "");
  assert.equal(replaced.at(-1), "");
  assert.deepEqual(cards(page), ["talk", "news.daily", "new"]);
  assert.equal(document.activeElement, search);
});

test("filters alone with no match say so without a query", async () => {
  const { page } = setup({ search: "?source=vimeo" });
  await settle();
  assert.match(page.querySelector('[data-state="search"]').textContent, /No results match the current filters/);
  assert.ok(chip(page, "Source", "Vimeo"), "a filter in the address is shown even when no feed has it");
});

// --- Refreshing. ---

test("it reloads when a followed operation ends and when the tab is shown, until unmounted", async () => {
  const { view, calls, finish, visibility } = setup();
  await settle();
  const loads = () => calls.filter((p) => p === "/api/v1/library").length;
  assert.equal(loads(), 1);
  for (const fn of finish) fn({ id: "op1", label: "Update talk", state: "succeeded" });
  await settle();
  assert.equal(loads(), 2);
  visibility.visibilityState = "hidden";
  visibility.show();
  assert.equal(loads(), 2, "not while hidden");
  visibility.visibilityState = "visible";
  visibility.show();
  await settle();
  assert.equal(loads(), 3);

  view.unmount();
  assert.equal(finish.size, 0);
  assert.equal(visibility.listeners.size, 0);
});

test("unmounting removes the offline banner the Library raised", async () => {
  const { view, shell, visibility } = setup({ answers: { "/api/v1/library": [library(), lost] } });
  await settle();
  visibility.show();
  await settle();
  assert.ok(shell.notices.querySelector('[data-state="offline"]'));
  view.unmount();
  assert.equal(shell.notices.querySelector('[data-state="offline"]'), null);
});

test("an answer that arrives after unmounting draws nothing", async () => {
  const { view, page } = setup();
  view.unmount();
  await settle();
  assert.ok(page.querySelector("ps-skeleton"));
});
