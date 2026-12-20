import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { createFeeds } from "./feeds.js";
import { ADMINISTRATOR, LISTENER } from "./routes.js";
import { RECENT, feedOperations, mountStudio, rack, recentEpisodes } from "./studio.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

// Test data: what GET /api/v1/library, GET /api/feeds/{id}/episodes and GET /api/v1/operations
// answer.
const NEWS = {
  id: "news.daily",
  title: "Morning News",
  category: "News",
  provider: "youtube",
  url: "https://www.youtube.com/channel/UCmorning",
  format: "audio",
  schedule: "@every 6h0m0s",
  next_run: "2026-12-12T06:00:00Z",
  episodes: { published: 2 },
  last_success_at: "2026-12-02T10:00:00Z",
  last_failure_at: "2026-12-01T10:00:00Z",
  artwork_url: "/api/v1/feeds/news.daily/artwork?v=1",
  rss_url: "https://pods.example/news.daily.xml",
};
const BROKEN = { id: "talk", title: "Another Talk", url: "https://rumble.com/c/talk", format: "video", schedule: "", last_failure_at: "2026-12-03T10:00:00Z", last_failure: "The source answered 403." };
const FRESH = { id: "fresh", title: "Brand New", url: "https://vimeo.com/x", format: "audio", schedule: "" };

const episode = (id, title, day, status = "published") => ({
  id,
  title,
  pub_date: `2026-11-${String(day).padStart(2, "0")}T10:00:00Z`,
  duration: 60,
  status,
  downloaded: status === "published",
});
const EPISODES = Array.from({ length: 7 }, (_, i) => episode(`e${i + 1}`, `Episode ${i + 1}`, i + 1));

const ok = (body) => ({ status: 200, ok: true, method: "GET", body });
const lost = { status: 0, ok: false, method: "GET", body: null };
const missing = { status: 404, ok: false, method: "GET", body: { error: { kind: "not_found", message: "feed not found" }, correlation_id: "c" } };
const broken = { status: 500, ok: false, method: "GET", body: { error: { kind: "internal", message: "The database is locked." }, correlation_id: "c1" } };
const accepted = { status: 202, ok: true, method: "POST", body: { operation_id: "op9", queued: true } };
const RUNNING = { id: "op1", kind: "feed-update", label: "Update Morning News", feed_id: "news.daily", state: "running", progress: 0.4 };
const SIGNATURE = { id: "op2", kind: "signature-job", label: "Scan Morning News", feed_id: "news.daily", state: "queued", progress: null };

const EPISODES_PATH = "/api/feeds/news.daily/episodes";
const UPDATE_PATH = "/api/feeds/news.daily/update";

function setup({ role = ADMINISTRATOR, feedId = "news.daily", answers = {} } = {}) {
  const queues = {
    "/api/v1/library": [ok({ feeds: [NEWS, BROKEN, FRESH] })],
    [EPISODES_PATH]: [ok({ episodes: EPISODES })],
    "/api/v1/operations": [ok({ operations: [] })],
    [UPDATE_PATH]: [accepted],
    ...answers,
  };
  const calls = [];
  const requests = [];
  const api = {
    request: async (path, options = {}) => {
      calls.push(options.method ? `${options.method} ${path}` : path);
      requests.push({ path, options });
      const queue = queues[path];
      if (!queue) throw new Error(`unexpected request ${path}`);
      return queue.length > 1 ? queue.shift() : queue[0];
    },
  };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/publishing", search: "" } });
  const finish = new Set();
  const tracked = [];
  const played = [];
  const navigated = [];
  const visibility = {
    visibilityState: "visible",
    listeners: new Set(),
    addEventListener(type, fn) {
      if (type === "visibilitychange") this.listeners.add(fn);
    },
    removeEventListener(type, fn) {
      this.listeners.delete(fn);
    },
  };
  const view = mountStudio({
    api,
    states,
    operations: { onFinish: (fn) => (finish.add(fn), () => finish.delete(fn)), track: (...args) => tracked.push(args) },
    feeds: createFeeds({ api }),
    playback: { play: (e) => played.push(e) },
    role,
    params: feedId ? { feedId } : {},
    navigate: (p) => navigated.push(p),
    visibility,
  });
  shell.stage.append(view.page);
  return { shell, view, page: view.page, calls, requests, finish, tracked, played, navigated, visibility };
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0));
const button = (root, text) => root.querySelectorAll("button").find((b) => b.textContent.trim() === text);
const fact = (page, term) => {
  const items = [...page.querySelector(".ps-podcast-facts").children];
  const at = items.findIndex((item) => item.tagName.toLowerCase() === "dt" && item.textContent === term);
  return at < 0 ? undefined : items[at + 1];
};

// --- The model. ---

test("the recent episodes are the newest few, newest first", () => {
  assert.equal(RECENT, 5);
  assert.deepEqual(recentEpisodes(EPISODES).map((e) => e.id), ["e7", "e6", "e5", "e4", "e3"]);
  assert.deepEqual(recentEpisodes([]), []);
});

test("a feed's operations are its queued and running work, running first", () => {
  const ops = [
    SIGNATURE,
    RUNNING,
    { ...RUNNING, id: "other", feed_id: "talk" },
    { ...RUNNING, id: "done", state: "succeeded" },
  ];
  assert.deepEqual(feedOperations(ops, "news.daily").map((op) => op.id), ["op1", "op2"]);
  assert.deepEqual(feedOperations([], "news.daily"), []);
});

test("the rack says what each feed is doing, else how its last update went", () => {
  const states = rack([NEWS, BROKEN, FRESH], [{ ...RUNNING, feed_id: "fresh", state: "queued" }]).map(({ feed, status }) => [feed.id, status]);
  assert.deepEqual(states, [["news.daily", "succeeded"], ["talk", "failed"], ["fresh", "queued"]]);
});

// --- A feed's studio. ---

test("loading shows a skeleton, then the feed's status, recent episodes and ways on", async () => {
  const { page, calls } = setup({ answers: { "/api/v1/operations": [ok({ operations: [RUNNING, SIGNATURE] })] } });
  assert.ok(page.querySelector(".ps-studio-status ps-skeleton"), "loading");
  await settle();
  assert.deepEqual(calls.sort(), [EPISODES_PATH, "/api/v1/library", "/api/v1/operations"]);
  assert.equal(page.querySelector(".ps-studio-status").children.length, 0);
  assert.equal(page.querySelector("h1").textContent, "Morning News");
  assert.match(page.querySelector(".ps-podcast-intro").textContent, /News · Audio podcast · YouTube/);
  assert.equal(page.querySelector("ps-artwork-card").src, "/api/v1/feeds/news.daily/artwork?v=1");
  assert.equal(page.querySelector(".ps-podcast-back").getAttribute("href"), "/app/publishing");

  assert.match(fact(page, "Last update").textContent, /Succeeded/);
  assert.equal(fact(page, "Schedule").textContent, "Every 6 hours");
  assert.equal(fact(page, "Next scheduled update").querySelector("time").getAttribute("datetime"), "2026-12-12T06:00:00Z");
  assert.match(fact(page, "Episodes").textContent, /7 episodes.*Published 7/);

  const jobs = page.querySelectorAll(".ps-studio-jobs li");
  assert.equal(jobs.length, 2, "an update and a processing job");
  assert.ok(jobs[0].querySelector("ps-progress"), "the running one shows progress");
  assert.equal(jobs[1].querySelector("ps-progress"), null, "the queued one waits");

  const rows = page.querySelectorAll("ps-episode-table tbody tr").map((tr) => tr.getAttribute("data-episode-id"));
  assert.deepEqual(rows, ["e7", "e6", "e5", "e4", "e3"]);

  const links = page.querySelectorAll(".ps-studio-entries a").map((a) => [a.textContent.replace(" →", ""), a.getAttribute("href")]);
  assert.deepEqual(links, [
    ["Configuration", "/app/feeds/news%2Edaily/settings"],
    ["Episodes", "/app/feeds/news%2Edaily"],
    ["Processing", "/#signatures"],
  ]);
  assert.equal(page.querySelector('a[href="https://pods.example/news.daily.xml"]').getAttribute("rel"), "noopener noreferrer");
});

test("a failed last update is shown with its reason; nothing running says so", async () => {
  const { page } = setup({ feedId: "talk", answers: { "/api/feeds/talk/episodes": [ok({ episodes: [] })] } });
  await settle();
  assert.match(fact(page, "Last update").textContent, /Failed .* · The source answered 403\./);
  assert.equal(fact(page, "Episodes").textContent, "None yet");
  assert.match(page.textContent, /Nothing is running for this feed/);
  assert.match(page.textContent, /No episodes yet/, "the shared empty state");
});

test("Play needs downloaded media and plays with the feed's title", async () => {
  const eps = [episode("a", "A", 1), episode("b", "B", 2, "error")];
  const { page, played } = setup({ answers: { [EPISODES_PATH]: [ok({ episodes: eps })] } });
  await settle();
  assert.equal(page.querySelector('[data-episode-id="b"] button').hasAttribute("disabled"), true);
  page.querySelector('[data-episode-id="a"] button').click();
  assert.deepEqual(played, [{ feedId: "news.daily", episodeId: "a", title: "A", subtitle: "Morning News" }]);
});

test("Update now queues the update and follows it", async () => {
  const { page, calls, tracked } = setup();
  await settle();
  button(page, "Update now").click();
  await settle();
  assert.ok(calls.includes(`POST ${UPDATE_PATH}`));
  assert.deepEqual(tracked, [["op9", "Update Morning News", { retry: { method: "POST", path: UPDATE_PATH } }]]);
});

test("reprocess shows every planned episode before a write request", async () => {
  const previewPath = "/api/feeds/news.daily/reprocess-preview";
  const jobPath = "/api/feeds/news.daily/signature-jobs";
  const { page, calls, requests, tracked } = setup({ answers: {
    [previewPath]: [ok({ feed_id: "news.daily", episodes: [{ id: "a", title: "First" }, { id: "b", title: "Second" }], token: "revision-1", warning: "Cuts may differ." })],
    [jobPath]: [accepted],
  } });
  await settle();
  button(page, "Preview reprocess").click();
  await settle();
  assert.ok(calls.includes(previewPath));
  assert.ok(!calls.includes(`POST ${jobPath}`), "the preview makes no write request");
  assert.match(page.querySelector(".ps-studio-reprocess").textContent, /First/);
  assert.match(page.querySelector(".ps-studio-reprocess").textContent, /Second/);
  button(page, "Reprocess 2 downloaded episodes").click();
  await settle();
  assert.ok(calls.includes(`POST ${jobPath}`));
  assert.deepEqual(requests.find((request) => request.path === jobPath).options.body, { kind: "reprocess_feed", preview_token: "revision-1" });
  assert.deepEqual(tracked, [["op9", "Reprocess Morning News"]]);
});

test("a listener's page offers no Update now", async () => {
  const { page } = setup({ role: LISTENER });
  await settle();
  assert.equal(button(page, "Update now"), undefined);
  assert.equal(button(page, "Preview reprocess"), undefined);
  assert.equal(page.querySelector("h1").textContent, "Morning News");
});

test("an unknown feed shows not found with the way to the feed list", async () => {
  const { page, navigated } = setup({ feedId: "gone", answers: { "/api/feeds/gone/episodes": [missing] } });
  await settle();
  assert.equal(page.querySelector("h1").textContent, "Feed not found");
  const state = page.querySelector(".ps-studio-status ps-empty-state");
  assert.match(state.textContent, /no feed with the ID “gone”/);
  assert.ok(page.querySelector(".ps-studio-body").hidden);
  button(state, "Choose a feed").click();
  assert.deepEqual(navigated, ["/app/publishing"]);
});

test("a server failure is the shared failure state with Retry; no connection says so", async () => {
  const failing = setup({ answers: { "/api/v1/library": [broken, ok({ feeds: [NEWS] })] } });
  await settle();
  const state = failing.page.querySelector(".ps-studio-status ps-error-panel");
  assert.match(state.textContent, /The database is locked/);
  button(state, "Try again").click();
  await settle();
  assert.equal(failing.page.querySelector("h1").textContent, "Morning News");
  reset();

  const lonely = setup({ answers: { "/api/v1/library": [lost] } });
  await settle();
  assert.match(lonely.page.querySelector(".ps-studio-status").textContent, /Podsync could not be reached/);
});

test("losing the connection after loading keeps the studio, labelled stale, with the offline banner", async () => {
  const { page, shell, visibility } = setup({ answers: { "/api/v1/library": [ok({ feeds: [NEWS] }), lost, ok({ feeds: [NEWS] })] } });
  await settle();
  for (const fn of visibility.listeners) fn();
  await settle();
  assert.equal(page.querySelector("h1").textContent, "Morning News", "what was loaded stays");
  assert.match(page.querySelector(".ps-studio-stale").textContent, /may be out of date/);
  const banner = shell.notices.querySelector('[data-state="offline"]');
  assert.ok(banner, "the offline banner");
  button(banner, "Retry connection").click();
  await settle();
  assert.equal(shell.notices.querySelector('[data-state="offline"]'), null);
  assert.equal(page.querySelector(".ps-studio-stale").hidden, true, "cleared on the next success");
});

test("an operation that ends reloads the studio; unmount stops the reloads", async () => {
  const { calls, finish, view, visibility } = setup();
  await settle();
  const before = calls.length;
  for (const fn of finish) fn();
  await settle();
  assert.ok(calls.length > before);
  view.unmount();
  assert.equal(finish.size, 0);
  assert.equal(visibility.listeners.size, 0);
});

// --- With no feed chosen. ---

test("without a feed the studio lists every feed with its status, linking to its studio", async () => {
  const { page } = setup({ feedId: null, answers: { "/api/v1/operations": [ok({ operations: [{ ...RUNNING, feed_id: "fresh", id: "x" }] })] } });
  await settle();
  assert.equal(page.querySelector("h1").textContent, "Publishing Studio");
  const items = page.querySelectorAll(".ps-studio-rack li").map((li) => [li.querySelector("a").textContent, li.querySelector("a").getAttribute("href"), li.querySelector("ps-status-label").status]);
  assert.deepEqual(items, [
    ["Morning News", "/app/publishing/news%2Edaily", "succeeded"],
    ["Another Talk", "/app/publishing/talk", "failed"],
    ["Brand New", "/app/publishing/fresh", "running"],
  ]);
  assert.match(page.querySelector(".ps-studio-rack").textContent, /The source answered 403/);
  const metas = page.querySelectorAll(".ps-studio-rack li .ps-studio-rack-meta").map((node) => node.textContent);
  assert.deepEqual(metas, ["Every 6 hours · 2 episodes", "Not scheduled · 0 episodes", "Not scheduled · 0 episodes"]);
});

test("with no feeds the studio is the shared empty state with Add feed", async () => {
  const { page, navigated } = setup({ feedId: null, answers: { "/api/v1/library": [ok({ feeds: [] })] } });
  await settle();
  const state = page.querySelector(".ps-studio-status ps-empty-state");
  assert.match(state.textContent, /No feeds yet/);
  button(state, "Add feed").click();
  assert.deepEqual(navigated, ["/app/feeds/new"]);
});
