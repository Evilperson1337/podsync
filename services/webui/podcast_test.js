import { change, mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { createFeeds } from "./feeds.js";
import { ADMINISTRATOR, LISTENER } from "./routes.js";
import { PAGE_SIZE, activeUpdate, countByStatus, mountPodcast, readFilters, selectEpisodes, statusOptions, writeFilters } from "./podcast.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

// Test data: what GET /api/v1/library, GET /api/feeds/{id}/episodes and GET /api/v1/operations
// answer.
const NEWS = {
  id: "news.daily",
  title: "Morning News",
  author: "Ada Lane",
  category: "News",
  provider: "youtube",
  url: "https://www.youtube.com/channel/UCmorning",
  format: "audio",
  schedule: "@every 6h0m0s",
  next_run: "2026-12-12T06:00:00Z",
  episodes: { published: 2, error: 1 },
  last_success_at: "2026-12-01T10:00:00Z",
  last_failure_at: "2026-12-02T10:00:00Z",
  last_failure: "The source answered 403.",
  artwork_url: "/api/v1/feeds/news.daily/artwork?v=1",
  rss_url: "https://pods.example/news.daily.xml",
};
const OTHER = { id: "talk", title: "Another Talk", url: "https://rumble.com/c/talk", format: "video", schedule: "", episodes: {} };

const episode = (id, title, day, status = "published", downloaded = status === "published") => ({
  id,
  title,
  pub_date: `2026-11-${String(day).padStart(2, "0")}T10:00:00Z`,
  duration: 3725,
  size: 1000,
  status,
  downloaded,
});
const EPISODES = [episode("e1", "Pilot", 1), episode("e/2 ?", "Second", 2, "error"), episode("e3", "Third", 3)];

const ok = (body) => ({ status: 200, ok: true, method: "GET", body });
const library = (feeds = [NEWS, OTHER]) => ok({ feeds });
const episodes = (list = EPISODES) => ok({ episodes: list });
const operations = (...ops) => ok({ operations: ops });
const RUNNING = { id: "op1", kind: "feed-update", label: "Update news.daily", feed_id: "news.daily", state: "running", progress: 0.4 };
const lost = { status: 0, ok: false, method: "GET", body: null };
const missing = { status: 404, ok: false, method: "GET", body: { error: { kind: "not_found", message: "feed not found" }, correlation_id: "corr-404" } };
const broken = { status: 500, ok: false, method: "GET", body: { error: { kind: "internal", message: "The database is locked." }, correlation_id: "corr-42" } };
const accepted = { status: 202, ok: true, method: "POST", body: { operation_id: "op9", queued: true } };

const EPISODES_PATH = "/api/feeds/news.daily/episodes";
const UPDATE_PATH = "/api/feeds/news.daily/update";

// setup mounts the page on a shell. answers maps an API path to its replies in order; the last
// reply repeats.
function setup({ search = "", role = ADMINISTRATOR, feedId = "news.daily", answers = {}, clipboard } = {}) {
  const queues = {
    "/api/v1/library": [library()],
    [EPISODES_PATH]: [episodes()],
    "/api/v1/operations": [operations()],
    [UPDATE_PATH]: [accepted],
    ...answers,
  };
  const calls = [];
  const api = {
    request: async (path, options = {}) => {
      calls.push(options.method ? `${options.method} ${path}` : path);
      const queue = queues[path];
      return queue.length > 1 ? queue.shift() : queue[0];
    },
  };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/feeds/news%2Edaily", search } });
  const finish = new Set();
  const tracked = [];
  const ops = { onFinish: (fn) => (finish.add(fn), () => finish.delete(fn)), track: (...args) => tracked.push(args) };
  const played = [];
  const visibility = fakeVisibility();
  const replaced = [];
  const navigated = [];
  const view = mountPodcast({
    api,
    states,
    operations: ops,
    feeds: createFeeds({ api }),
    playback: { play: (episode) => played.push(episode) },
    role,
    params: { feedId },
    search,
    replace: (s) => replaced.push(s),
    navigate: (p) => navigated.push(p),
    back: "/app/?category=News",
    visibility,
    clipboard,
    announceDelay: 0,
  });
  shell.stage.append(view.page);
  return { shell, view, page: view.page, calls, queues, replaced, navigated, finish, tracked, played, visibility };
}

function fakeVisibility() {
  const listeners = new Set();
  return {
    visibilityState: "visible",
    addEventListener: (type, fn) => type === "visibilitychange" && listeners.add(fn),
    removeEventListener: (type, fn) => listeners.delete(fn),
    listeners,
    show() {
      for (const fn of listeners) fn();
    },
  };
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0));
const rows = (page) => page.querySelectorAll("ps-episode-table tbody tr").map((tr) => tr.getAttribute("data-episode-id"));
const button = (root, text) => root.querySelectorAll("button").find((b) => b.textContent.trim() === text);
const chip = (page, text) => page.querySelector('ps-filter-chips[label="Status"]')?.querySelectorAll("button").find((b) => b.textContent.includes(text));
const fact = (page, term) => {
  const items = [...page.querySelector(".ps-podcast-facts").children];
  const at = items.findIndex((item) => item.tagName.toLowerCase() === "dt" && item.textContent === term);
  return at < 0 ? undefined : items[at + 1];
};

// --- The model. ---

test("filters round-trip through the query string, defaults left out", () => {
  const filters = { q: "pilot one", statuses: ["error", "new"], sort: "oldest" };
  const search = writeFilters(filters);
  assert.equal(search, "?q=pilot+one&status=error&status=new&sort=oldest");
  assert.deepEqual(readFilters(search), filters);
  assert.equal(writeFilters(readFilters("")), "");
  assert.deepEqual(readFilters("?sort=sideways&status=&status=error&status=error"), { q: "", statuses: ["error"], sort: "newest" });
});

test("episodes filter by title, ID or status and sort newest or oldest first", () => {
  const all = { q: "", statuses: [], sort: "newest" };
  const ids = (filters) => selectEpisodes(EPISODES, { ...all, ...filters }).map((e) => e.id);
  assert.deepEqual(ids({}), ["e3", "e/2 ?", "e1"]);
  assert.deepEqual(ids({ sort: "oldest" }), ["e1", "e/2 ?", "e3"]);
  assert.deepEqual(ids({ q: "  PILOT " }), ["e1"]);
  assert.deepEqual(ids({ q: "e3" }), ["e3"], "the ID too");
  assert.deepEqual(ids({ statuses: ["error", "new"] }), ["e/2 ?"]);
  assert.deepEqual(ids({ q: "zzz" }), []);

  const undated = { ...episode("u", "Undated", 1), pub_date: "0001-01-01T00:00:00Z" };
  assert.deepEqual(selectEpisodes([undated, ...EPISODES], all).map((e) => e.id).at(-1), "u", "an unknown date sorts as oldest");
});

test("status chips count each status in workflow order and keep a selected status the data lacks", () => {
  assert.deepEqual(countByStatus(EPISODES), [["published", 2], ["error", 1]]);
  assert.deepEqual(statusOptions(EPISODES, ["new"]), [
    { id: "new", label: "New (0)" },
    { id: "published", label: "Published (2)" },
    { id: "error", label: "Failed (1)" },
  ]);
});

test("the active update is this feed's queued or running feed update, running first", () => {
  const ops = [
    { id: "a", kind: "feed-update", feed_id: "news.daily", state: "queued" },
    { id: "b", kind: "feed-update", feed_id: "news.daily", state: "running" },
    { id: "c", kind: "feed-update", feed_id: "talk", state: "running" },
    { id: "d", kind: "signature-job", feed_id: "news.daily", state: "running" },
  ];
  assert.equal(activeUpdate(ops, "news.daily").id, "b");
  assert.equal(activeUpdate(ops.slice(0, 1), "news.daily").id, "a");
  assert.equal(activeUpdate([{ ...ops[1], state: "succeeded" }], "news.daily"), null);
});

// --- The view, in each state. ---

test("loading shows a skeleton, then the feed's header, facts and episodes", async () => {
  const { page, calls } = setup();
  assert.ok(page.querySelector(".ps-podcast-status ps-skeleton"), "loading");
  assert.ok(page.querySelector(".ps-podcast-body").hidden);
  assert.equal(page.querySelector("h1").textContent, "Podcast details");
  await settle();
  assert.deepEqual(calls.sort(), [EPISODES_PATH, "/api/v1/library", "/api/v1/operations"]);
  assert.equal(page.querySelector(".ps-podcast-status").children.length, 0);

  assert.equal(page.querySelector("h1").textContent, "Morning News");
  assert.equal(page.querySelector(".ps-podcast-author").textContent, "Ada Lane");
  assert.equal(page.querySelector("ps-artwork-card").src, "/api/v1/feeds/news.daily/artwork?v=1");
  assert.match(page.querySelector(".ps-podcast-details").textContent, /News · Audio podcast · YouTube/);
  assert.equal(page.querySelector(".ps-podcast-counts").textContent, "3 episodes · Published 2 · Failed 1");
  assert.match(page.querySelector(".ps-podcast-result").textContent, /Last update: Failed .* · The source answered 403\./);
  assert.equal(fact(page, "Schedule").textContent, "Every 6 hours");
  assert.equal(fact(page, "Next scheduled update").querySelector("time").getAttribute("datetime"), "2026-12-12T06:00:00Z");
  assert.equal(fact(page, "Feed format").textContent, "Audio podcast");

  const source = fact(page, "Original source").querySelector("a");
  assert.equal(source.getAttribute("href"), "https://www.youtube.com/channel/UCmorning");
  assert.equal(source.getAttribute("target"), "_blank");
  assert.equal(source.getAttribute("rel"), "noopener noreferrer");
  assert.match(source.textContent, /opens in a new tab/);

  assert.deepEqual(rows(page), ["e3", "e/2 ?", "e1"], "newest first");
  assert.equal(page.querySelector(".ps-library-count").textContent, "3 episodes");
  assert.equal(page.querySelector(".ps-podcast-back").getAttribute("href"), "/app/?category=News", "back to the Library as it was left");
});

test("episodes link to Episode details by encoded stable ID, and Play needs downloaded media", async () => {
  const { page, played } = setup();
  await settle();
  const second = page.querySelector('[data-episode-id="e/2 ?"]');
  assert.equal(second.querySelector("th a").getAttribute("href"), "/app/feeds/news%2Edaily/episodes/e%2F2%20%3F");
  assert.equal(second.querySelector("button").hasAttribute("disabled"), true, "not downloaded");
  assert.match(second.textContent, /Not downloaded yet/);

  page.querySelector('[data-episode-id="e3"] button').click();
  assert.deepEqual(played, [{ feedId: "news.daily", episodeId: "e3", title: "Third", subtitle: "Morning News" }]);
});

test("an administrator gets Update now and Edit settings; a listener gets neither", async () => {
  const admin = setup();
  await settle();
  assert.ok(button(admin.page, "Update now"));
  assert.equal(admin.page.querySelector(".ps-podcast-actions a").getAttribute("href"), "/app/feeds/news%2Edaily/settings");
  reset();

  const listener = setup({ role: LISTENER });
  await settle();
  assert.equal(listener.page.querySelector(".ps-podcast-actions"), null);
  assert.equal(button(listener.page, "Update now"), undefined);
  assert.equal(listener.page.querySelector("h1").textContent, "Morning News", "the rest of the page is the same");
});

test("an unknown feed shows not found, never an empty page", async () => {
  const { page, navigated } = setup({ feedId: "gone", answers: { "/api/feeds/gone/episodes": [missing] } });
  await settle();
  assert.equal(page.querySelector("h1").textContent, "Podcast not found");
  const state = page.querySelector(".ps-podcast-status ps-empty-state");
  assert.match(state.textContent, /no feed with the ID “gone”/);
  assert.ok(page.querySelector(".ps-podcast-body").hidden);
  button(state, "Go to the Library").click();
  assert.deepEqual(navigated, ["/app/?category=News"]);
});

test("a feed the library no longer lists is not found even if its episodes answer", async () => {
  const { page } = setup({ answers: { "/api/v1/library": [library([OTHER])] } });
  await settle();
  assert.equal(page.querySelector("h1").textContent, "Podcast not found");
});

test("a feed with no episodes says so; an administrator can update it from there", async () => {
  const { page, calls } = setup({ answers: { [EPISODES_PATH]: [episodes([])] } });
  await settle();
  const empty = page.querySelector(".ps-podcast-results ps-empty-state");
  assert.match(empty.textContent, /No episodes yet/);
  assert.match(empty.textContent, /first update may still be running/);
  assert.ok(page.querySelector(".ps-podcast-tools").hidden, "nothing to search");
  assert.equal(page.querySelector("h1").textContent, "Morning News", "the header still shows");
  button(empty, "Update now").click();
  await settle();
  assert.ok(calls.includes(`POST ${UPDATE_PATH}`));
});

test("a listener sees an empty feed without an action", async () => {
  const { page } = setup({ role: LISTENER, answers: { [EPISODES_PATH]: [episodes([])] } });
  await settle();
  const empty = page.querySelector("ps-empty-state");
  assert.match(empty.textContent, /no episodes yet/);
  assert.equal(empty.querySelector("button"), null);
});

test("a failed request shows the failure with its reference, and Retry loads again", async () => {
  const { page, calls } = setup({ answers: { [EPISODES_PATH]: [broken, episodes()] } });
  await settle();
  const panel = page.querySelector(".ps-podcast-status ps-error-panel");
  assert.match(panel.textContent, /The database is locked\./);
  assert.match(panel.textContent, /corr-42/);
  button(panel, "Try again").click();
  await settle();
  assert.equal(calls.filter((p) => p === EPISODES_PATH).length, 2);
  assert.deepEqual(rows(page), ["e3", "e/2 ?", "e1"]);
  assert.equal(page.querySelector(".ps-podcast-status ps-error-panel"), null);
});

test("no connection on the first load is a failure with Retry, not a blank page", async () => {
  const { page } = setup({ answers: { [EPISODES_PATH]: [lost] } });
  await settle();
  assert.match(page.querySelector("ps-error-panel").textContent, /Podsync could not be reached\./);
});

test("an expired session leaves the page to the shell", async () => {
  const { page } = setup({ answers: { "/api/v1/operations": [{ status: 401, ok: false, body: null }] } });
  await settle();
  assert.ok(page.querySelector("ps-skeleton"));
  assert.equal(page.querySelector("ps-error-panel"), null);
});

test("offline after loading keeps the page visible, labelled stale, with the banner", async () => {
  const { page, shell, visibility } = setup({ answers: { [EPISODES_PATH]: [episodes(), lost, episodes()] } });
  await settle();
  visibility.show();
  await settle();
  assert.deepEqual(rows(page), ["e3", "e/2 ?", "e1"], "the last loaded content stays");
  const stale = page.querySelector(".ps-podcast-stale");
  assert.equal(stale.hidden, false);
  assert.match(stale.textContent, /may be out of date/);
  const banner = shell.notices.querySelector('[data-state="offline"]');
  button(banner, "Retry connection").click();
  await settle();
  assert.equal(shell.notices.querySelector('[data-state="offline"]'), null, "back online: banner gone");
  assert.equal(stale.hidden, true);
});

// --- Search, filters, sort and paging. ---

test("the address's query sets the search, status filter and sort", async () => {
  const { page } = setup({ search: "?status=published&sort=oldest" });
  await settle();
  assert.equal(page.querySelector("select").value, "oldest");
  assert.equal(chip(page, "Published").getAttribute("aria-pressed"), "true");
  assert.equal(chip(page, "Failed").getAttribute("aria-pressed"), "false");
  assert.deepEqual(rows(page), ["e1", "e3"]);
  assert.equal(page.querySelector(".ps-library-count").textContent, "2 of 3 episodes");
  assert.equal(button(page, "Clear filters").hidden, false);
});

test("changing the search, a chip or the sort keeps them in the address and announces the count", async () => {
  const { page, shell, replaced } = setup();
  await settle();
  const search = page.querySelector("input[type=search]");
  search.focus();
  change(search, "third");
  assert.deepEqual(rows(page), ["e3"]);
  assert.equal(replaced.at(-1), "?q=third");
  await settle();
  assert.equal(shell.announcer.textContent, "1 of 3 episodes shown.");
  assert.equal(document.activeElement, search, "focus stays in the search");

  change(search, "");
  const failed = chip(page, "Failed");
  failed.focus();
  failed.click();
  assert.equal(replaced.at(-1), "?status=error");
  assert.deepEqual(rows(page), ["e/2 ?"]);

  change(page.querySelector("select"), "oldest");
  assert.equal(replaced.at(-1), "?status=error&sort=oldest");
});

test("no match shows the search state; filters stay until cleared", async () => {
  const { page, replaced } = setup({ search: "?status=error" });
  await settle();
  const search = page.querySelector("input[type=search]");
  change(search, "pilot");
  const state = page.querySelector('.ps-podcast-results [data-state="search"]');
  assert.match(state.textContent, /No results for “pilot”/);
  assert.equal(chip(page, "Failed").getAttribute("aria-pressed"), "true", "the filter is kept");

  button(state, "Clear filters").click();
  assert.equal(replaced.at(-1), "");
  assert.deepEqual(rows(page), ["e3", "e/2 ?", "e1"]);
  assert.equal(document.activeElement, search);
});

test("thousands of episodes draw a page at a time; Show more adds the next and moves focus to it", async () => {
  const many = Array.from({ length: 2 * PAGE_SIZE + 20 }, (_, i) => ({ ...episode(`m${i}`, `Episode ${i}`, 1), pub_date: new Date(Date.UTC(2026, 0, 1) + i * 86_400_000).toISOString() }));
  const { page, shell } = setup({ answers: { [EPISODES_PATH]: [episodes(many)] } });
  await settle();
  assert.equal(rows(page).length, PAGE_SIZE);
  assert.equal(rows(page)[0], `m${many.length - 1}`, "newest first");
  assert.equal(page.querySelector(".ps-podcast-paging .ps-library-count").textContent, `Showing ${PAGE_SIZE} of 120.`);

  button(page, "Show 50 more").click();
  assert.equal(rows(page).length, 2 * PAGE_SIZE);
  assert.equal(document.activeElement.textContent, `Episode ${many.length - 1 - PAGE_SIZE}`, "focus on the first new episode");
  assert.equal(shell.announcer.textContent, "Showing 100 of 120 episodes.");

  button(page, "Show 20 more").click();
  assert.equal(rows(page).length, 120);
  assert.equal(page.querySelector(".ps-podcast-paging button").hidden, true, "nothing more to show");

  change(page.querySelector("select"), "oldest");
  assert.equal(rows(page).length, PAGE_SIZE, "a new order starts from the first page");
});

// --- Update now. ---

test("Update now tracks the accepted update, shows it in the header and reloads when it ends", async () => {
  const { page, calls, tracked, finish } = setup({ answers: { "/api/v1/operations": [operations(), operations({ ...RUNNING, id: "op9" }), operations()] } });
  await settle();
  button(page, "Update now").click();
  await settle();
  assert.ok(calls.includes(`POST ${UPDATE_PATH}`));
  assert.deepEqual(tracked, [["op9", "Update Morning News", { retry: { method: "POST", path: UPDATE_PATH } }]], "the operation center follows it, with Retry");
  const running = page.querySelector(".ps-podcast-running");
  assert.equal(running.querySelector("ps-status-label").status, "running", "read back from the operation registry");
  assert.equal(running.querySelector("ps-progress").value, 40);

  const loads = calls.filter((p) => p === EPISODES_PATH).length;
  for (const fn of finish) fn({ id: "op9", label: "Update Morning News", state: "succeeded" });
  await settle();
  assert.equal(calls.filter((p) => p === EPISODES_PATH).length, loads + 1, "the page reloads when the update ends");
  assert.equal(running.children.length, 0);
});

test("an update already running shows in the header on load", async () => {
  const { page } = setup({ answers: { "/api/v1/operations": [operations(RUNNING)] } });
  await settle();
  const progress = page.querySelector(".ps-podcast-running ps-progress");
  assert.equal(progress.label, "Update Morning News");
  assert.equal(progress.value, 40);
});

test("a refused Update now shows its safe message beside the button", async () => {
  const refused = { status: 404, ok: false, method: "POST", body: { error: { kind: "not_found", message: "Feed not found." }, correlation_id: "corr-9" } };
  const { page, tracked } = setup({ answers: { [UPDATE_PATH]: [refused] } });
  await settle();
  button(page, "Update now").click();
  await settle();
  assert.match(page.querySelector(".ps-podcast-update-result ps-error-panel").textContent, /Feed not found\./);
  assert.deepEqual(tracked, []);
  assert.equal(button(page, "Update now").disabled, false);
});

// --- The RSS address. ---

test("Copy puts the RSS address on the clipboard and announces it", async () => {
  const copied = [];
  const { page, shell } = setup({ clipboard: { writeText: async (text) => copied.push(text) } });
  await settle();
  const rss = fact(page, "RSS address");
  assert.equal(rss.querySelector("input").value, "https://pods.example/news.daily.xml");
  button(rss, "Copy").click();
  await settle();
  assert.deepEqual(copied, ["https://pods.example/news.daily.xml"]);
  assert.equal(shell.announcer.textContent, "RSS address copied.");
});

test("a failed copy says so and selects the address to copy by hand", async () => {
  const { page, shell } = setup({ clipboard: { writeText: async () => Promise.reject(new Error("denied")) } });
  await settle();
  const rss = fact(page, "RSS address");
  button(rss, "Copy").click();
  await settle();
  assert.match(shell.announcer.textContent, /Copy failed/);
  assert.equal(document.activeElement, rss.querySelector("input"));
});

test("an Audiobookshelf export and episodes waiting for Premium are shown when the feed has them", async () => {
  const { page } = setup({ answers: { "/api/v1/library": [library([{ ...NEWS, audiobookshelf: { directory: "Morning News", linked: 2 }, premium_skipped: 4 }])] } });
  await settle();
  assert.equal(fact(page, "Audiobookshelf").textContent, "Morning News · 2 episodes linked");
  assert.match(page.querySelector(".ps-podcast-counts").textContent, /· 4 waiting for a Premium session$/);
  reset();

  const plain = setup();
  await settle();
  assert.equal(fact(plain.page, "Audiobookshelf"), undefined);
  assert.doesNotMatch(plain.page.querySelector(".ps-podcast-counts").textContent, /Premium/);
});

test("without a known public address there is no RSS row", async () => {
  const { page } = setup({ answers: { "/api/v1/library": [library([{ ...NEWS, rss_url: undefined }])] } });
  await settle();
  assert.equal(fact(page, "RSS address"), undefined);
});

// --- Refresh and lifecycle. ---

test("reloads when the tab is shown again; unmount stops listening and drops late answers", async () => {
  const { page, calls, view, finish, visibility } = setup();
  await settle();
  visibility.show();
  await settle();
  assert.equal(calls.filter((p) => p === EPISODES_PATH).length, 2);

  visibility.show();
  view.unmount();
  await settle();
  assert.equal(finish.size, 0);
  assert.equal(visibility.listeners.size, 0);
  assert.deepEqual(rows(page), ["e3", "e/2 ?", "e1"], "a late answer draws nothing new");
});
