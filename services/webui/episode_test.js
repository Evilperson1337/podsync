import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import "./components/player.js";
import { createStateView } from "./state-view.js";
import { createFeeds } from "./feeds.js";
import { createPlayback } from "./playback.js";
import { ADMINISTRATOR, LISTENER } from "./routes.js";
import { artifactText, formatLength, formatSize, mountEpisode, paragraphs, sourceLink, traceText, unplayable } from "./episode.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

// Test data: what GET /api/v1/library and GET /api/v1/feeds/{id}/episodes/{episode} answer.
const NEWS = {
  id: "news.daily",
  title: "Morning News",
  provider: "youtube",
  url: "https://www.youtube.com/channel/UCmorning",
  format: "audio",
  schedule: "",
  episodes: { published: 2 },
  artwork_url: "/api/v1/feeds/news.daily/artwork?v=1",
};
const OTHER = { id: "talk", title: "Another Talk", url: "https://rumble.com/c/talk", format: "video", schedule: "", episodes: {} };

const EP = {
  id: "ep 1",
  title: "The weekly roundup",
  pub_date: "2026-11-27T10:00:00Z",
  duration: 6120,
  size: 52_000_000,
  status: "published",
  downloaded: true,
  media_available: true,
  description: "A conversation about the news.\n\nSecond paragraph,\nwith a line break.",
  link: "https://www.youtube.com/watch?v=ep1",
  newer: { id: "ep/2", title: "Next week" },
  older: { id: "ep 0", title: "Last week" },
  diagnostics: { file: "ep 1.mp3", processed_at: "2026-11-27T11:00:00Z", metadata_source: "provider", audiobookshelf: "/abs/News/ep 1.mp3" },
};
const FAILED = {
  ...EP,
  status: "error",
  downloaded: false,
  media_available: false,
  reason_code: "download_failed",
  diagnostics: {
    file: "ep 1.mp3",
    last_error: "GET https://api.example.com/v3/videos?… failed: 403",
    last_error_at: "2026-11-27T10:05:00Z",
    retry_count: 2,
    failure_category: "provider",
    details: { request: "https://api.example.com/x?…" },
  },
};
const CLEANED = {
  ...EP,
  status: "cleaned",
  downloaded: false,
  media_available: false,
  reason_code: "cleaned",
  diagnostics: { file: "ep 1.mp3", retry_count: 1, failure_category: "provider" },
};

const ok = (body) => ({ status: 200, ok: true, method: "GET", body });
const library = (feeds = [NEWS, OTHER]) => ok({ feeds });
const lost = { status: 0, ok: false, method: "GET", body: null };
const missing = { status: 404, ok: false, method: "GET", body: { error: { kind: "not_found", message: "episode not found" }, correlation_id: "corr-404" } };
const broken = { status: 500, ok: false, method: "GET", body: { error: { kind: "internal", message: "The database is locked." }, correlation_id: "corr-42" } };

const EPISODE_PATH = "/api/v1/feeds/news.daily/episodes/ep%201";
const TRACE_PATH = `${EPISODE_PATH}/trace`;

// setup mounts the page on a shell with the real player and playback, as app.js builds them.
// answers maps an API path to its replies in order; the last reply repeats.
function setup({ role = ADMINISTRATOR, feedId = "news.daily", episodeId = "ep 1", answers = {}, before } = {}) {
  const queues = { "/api/v1/library": [library()], [EPISODE_PATH]: [ok(EP)], [TRACE_PATH]: [ok({ entries: [], truncated: false })], ...answers };
  const calls = [];
  const posts = [];
  const tracked = [];
  const api = {
    // A GET is keyed by its path, any other method by "METHOD path".
    request: async (path, { method = "GET", body } = {}) => {
      const key = method === "GET" ? path : `${method} ${path}`;
      calls.push(key);
      if (body !== undefined) posts.push({ key, body });
      const queue = queues[key] ?? [{ status: 200, ok: true, body: {} }];
      return queue.length > 1 ? queue.shift() : queue[0];
    },
  };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/feeds/news%2Edaily/episodes/ep%201", search: "" } });
  const player = document.createElement("ps-player");
  shell.player.append(player);
  const playback = createPlayback({ player, api, view: states, mediaSession: null });
  before?.(playback);
  const finish = new Set();
  const visibility = fakeVisibility();
  const navigated = [];
  const view = mountEpisode({
    api,
    states,
    operations: { onFinish: (fn) => (finish.add(fn), () => finish.delete(fn)), track: (id, label) => tracked.push({ id, label }) },
    feeds: createFeeds({ api }),
    playback,
    role,
    params: { feedId, episodeId },
    navigate: (p) => navigated.push(p),
    back: "/app/feeds/news%2Edaily?status=error",
    library: "/app/?category=News",
    visibility,
  });
  shell.stage.append(view.page);
  return { shell, view, page: view.page, calls, posts, tracked, navigated, finish, visibility, player, playback, audio: player.querySelector("audio") };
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
const button = (root, text) => root.querySelectorAll("button").find((b) => b.textContent.trim() === text);
const playButton = (page) => page.querySelector(".ps-episode-play button");
const fact = (list, term) => {
  const items = [...list.children];
  const at = items.findIndex((item) => item.tagName.toLowerCase() === "dt" && item.textContent === term);
  return at < 0 ? undefined : items[at + 1];
};
// The release facts: the side's first list (the diagnostics list follows it).
const release = (page) => page.querySelector(".ps-episode-side dl");

// --- The model. ---

test("lengths read as hours and minutes, minutes, or seconds", () => {
  assert.equal(formatLength(6120), "1h 42m");
  assert.equal(formatLength(7200), "2h");
  assert.equal(formatLength(2530), "42 min");
  assert.equal(formatLength(45), "45 s");
  for (const unknown of [0, -5, NaN, Infinity, undefined, "60"]) assert.equal(formatLength(unknown), null, String(unknown));
});

test("sizes read in decimal units, with one decimal under ten", () => {
  assert.equal(formatSize(999), "999 bytes");
  assert.equal(formatSize(1000), "1 KB");
  assert.equal(formatSize(52_000_000), "52 MB");
  assert.equal(formatSize(5_250_000), "5.3 MB");
  assert.equal(formatSize(1_500_000_000), "1.5 GB");
  assert.equal(formatSize(3_000_000_000_000_000), "3000 TB");
  for (const unknown of [0, -1, NaN, undefined]) assert.equal(formatSize(unknown), null, String(unknown));
});

test("show notes split into paragraphs at blank lines and stay text", () => {
  assert.deepEqual(paragraphs("One\r\n\r\nTwo\nlines\n \n\nThree  "), ["One", "Two\nlines", "Three"]);
  assert.deepEqual(paragraphs(""), []);
  assert.deepEqual(paragraphs(undefined), []);
  assert.deepEqual(paragraphs("<script>x</script>"), ["<script>x</script>"]);
});

test("only http and https addresses are links to the source", () => {
  assert.equal(sourceLink("https://www.youtube.com/watch?v=1"), "https://www.youtube.com/watch?v=1");
  assert.equal(sourceLink("http://example.com/a b"), "http://example.com/a%20b");
  for (const unsafe of ["javascript:alert(1)", "JAVASCRIPT:alert(1)", "data:text/html,x", "/relative", "", undefined, "vbscript:x"]) {
    assert.equal(sourceLink(unsafe), null, String(unsafe));
  }
});

test("an episode that cannot be played says why", () => {
  assert.equal(unplayable(EP), null);
  assert.equal(unplayable({ ...EP, status: "cleaned", downloaded: false, media_available: false }).reason, "Removed from storage");
  assert.equal(unplayable({ ...EP, media_available: false }).reason, "Media file missing");
  assert.equal(unplayable({ ...EP, status: "new", downloaded: false, media_available: false }).reason, "Not downloaded yet");
  assert.match(unplayable(FAILED).detail, /last attempt to download it failed/);
});

// --- The view, in each state. ---

test("loading shows a skeleton, then the episode from the encoded address", async () => {
  const { page, calls } = setup();
  assert.ok(page.querySelector(".ps-episode-status ps-skeleton"), "loading");
  assert.ok(page.querySelector(".ps-episode-body").hidden);
  assert.equal(page.querySelector("h1").textContent, "Episode details");
  await settle();
  assert.deepEqual(calls.sort(), [EPISODE_PATH, TRACE_PATH, "/api/v1/library"], "an administrator's page loads the trace too");
  assert.equal(page.querySelector(".ps-episode-status").children.length, 0);
  assert.equal(page.querySelector(".ps-episode-body").hidden, false);

  assert.equal(page.querySelector("h1").textContent, "The weekly roundup");
  assert.equal(page.querySelector(".ps-episode-intro .ps-eyebrow").textContent, "Morning News / Episode");
  assert.equal(page.querySelector("ps-artwork-card").src, "/api/v1/feeds/news.daily/artwork?v=1");
  const meta = page.querySelector(".ps-episode-meta");
  assert.equal(meta.querySelector("time").getAttribute("datetime"), "2026-11-27T10:00:00Z");
  assert.match(meta.textContent, / · 1h 42m · Published$/);
  assert.equal(meta.querySelector("ps-status-label").status, "published");

  const facts = release(page);
  assert.equal(fact(facts, "Length").textContent, "1h 42m");
  assert.equal(fact(facts, "Media").textContent, "Audio · 52 MB" + "Stored on this server");
  const source = fact(facts, "Original source").querySelector("a");
  assert.equal(source.getAttribute("href"), "https://www.youtube.com/watch?v=ep1");
  assert.equal(source.getAttribute("target"), "_blank");
  assert.equal(source.getAttribute("rel"), "noopener noreferrer");
  assert.match(source.textContent, /opens in a new tab/);
});

test("the back link returns to the podcast with its filters, and neighbours link by encoded ID", async () => {
  const { page } = setup();
  await settle();
  assert.equal(page.querySelector(".ps-episode-back").getAttribute("href"), "/app/feeds/news%2Edaily?status=error");
  const links = page.querySelectorAll(".ps-episode-neighbours a");
  assert.deepEqual(
    links.map((a) => a.getAttribute("href")),
    ["/app/feeds/news%2Edaily/episodes/ep%2F2", "/app/feeds/news%2Edaily/episodes/ep%200"],
  );
  assert.match(links[0].textContent, /Newer episode.*Next week/);
  assert.match(links[1].textContent, /Older episode.*Last week/);
});

test("an episode with no neighbours shows no episode navigation", async () => {
  const { page } = setup({ answers: { [EPISODE_PATH]: [ok({ ...EP, newer: undefined, older: undefined })] } });
  await settle();
  assert.equal(page.querySelector(".ps-episode-neighbours").hidden, true);
});

test("show notes are drawn as text, a paragraph each, and hostile markup stays inert", async () => {
  const hostile = '<script>alert("x")</script>\n\n<img src=x onerror="alert(1)"> <a href="javascript:alert(2)">click</a>';
  const { page } = setup({ answers: { [EPISODE_PATH]: [ok({ ...EP, description: hostile, link: "javascript:alert(3)" })] } });
  await settle();
  const notes = page.querySelectorAll(".ps-episode-description p");
  assert.deepEqual(
    notes.map((p) => p.textContent),
    ['<script>alert("x")</script>', '<img src=x onerror="alert(1)"> <a href="javascript:alert(2)">click</a>'],
  );
  assert.ok(notes.every((p) => p.children.length === 0), "each paragraph is text only");
  assert.equal(page.querySelector("script"), null);
  assert.equal(page.querySelectorAll("img").length, page.querySelectorAll("ps-artwork-card img").length, "the only image is the artwork");
  assert.ok(!page.querySelectorAll("a").some((a) => /javascript:/i.test(a.getAttribute("href") ?? "")), "no javascript: link");
  assert.match(fact(release(page), "Original source").textContent, /No source address recorded/);
});

test("the paragraphs of the show notes keep their line breaks", async () => {
  const { page } = setup();
  await settle();
  assert.deepEqual(
    page.querySelectorAll(".ps-episode-description p").map((p) => p.textContent),
    ["A conversation about the news.", "Second paragraph,\nwith a line break."],
  );
});

test("an episode without show notes says so", async () => {
  const { page } = setup({ answers: { [EPISODE_PATH]: [ok({ ...EP, description: "  " })] } });
  await settle();
  assert.equal(page.querySelector(".ps-episode-description").textContent, "This episode has no show notes.");
});

// --- Diagnostics: administrators only. ---

test("an administrator sees diagnostics, open for a failed episode", async () => {
  const { page } = setup({ answers: { [EPISODE_PATH]: [ok(FAILED)] } });
  await settle();
  const details = page.querySelector("details.ps-episode-diagnostics");
  assert.ok(details);
  assert.ok(details.hasAttribute("open"), "open when the episode failed");
  assert.equal(details.querySelector("summary").textContent, "Diagnostics");
  const list = details.querySelector("dl");
  assert.match(fact(list, "State").textContent, /Failed error/);
  assert.match(fact(list, "Failure").textContent, /videos\?… failed: 403/);
  assert.equal(fact(list, "Failure").querySelector("time").getAttribute("datetime"), "2026-11-27T10:05:00Z");
  assert.equal(fact(list, "Attempts").textContent, "Retried 2 times");
  assert.equal(fact(list, "Failure category").textContent, "provider");
  assert.equal(fact(list, "Reason code").textContent, "download_failed");
  assert.equal(fact(list, "Detail: request").textContent, "https://api.example.com/x?…");
  assert.match(fact(list, "Media file").textContent, /ep 1\.mp3Not in this server's storage/);
  assert.equal(fact(list, "Episode ID").textContent, "ep 1");
});

test("diagnostics are closed for an episode that did not fail, and show its files", async () => {
  const { page } = setup();
  await settle();
  const details = page.querySelector("details.ps-episode-diagnostics");
  assert.equal(details.hasAttribute("open"), false);
  const list = details.querySelector("dl");
  assert.match(fact(list, "Media file").textContent, /On this server's storage/);
  assert.equal(fact(list, "Audiobookshelf link").textContent, "/abs/News/ep 1.mp3");
  assert.equal(fact(list, "Metadata from").textContent, "provider");
  assert.ok(fact(list, "Last processed").querySelector("time"));
  assert.equal(fact(list, "Failure"), undefined, "no failure row without a failure");
});

test("a listener sees no diagnostics", async () => {
  const { page } = setup({ role: LISTENER, answers: { [EPISODE_PATH]: [ok(FAILED)] } });
  await settle();
  assert.equal(page.querySelector("details"), null);
  assert.ok(!page.textContent.includes("Diagnostics"));
  assert.ok(!page.textContent.includes("403"));
  assert.equal(page.querySelector("h1").textContent, "The weekly roundup", "the rest of the page is the same");
});

// --- Play, following the shell's player. ---

test("Play plays the episode in the shell's player and the button follows the player", async () => {
  const { page, shell, player, audio, playback } = setup();
  await settle();
  const play = playButton(page);
  assert.equal(play.textContent, "Play");
  assert.equal(play.disabled, false);

  play.click();
  await settle();
  assert.equal(audio.src, "/api/feeds/news.daily/episodes/ep%201/media");
  assert.match(player.textContent, /The weekly roundup/);
  assert.match(player.textContent, /Morning News/, "the feed's title is the subtitle");
  assert.equal(playback.playing, true);
  assert.equal(play.textContent, "Pause");
  assert.equal(page.querySelector(".ps-episode-play-note").textContent, "Playing in the player.");
  assert.equal(shell.announcer.textContent, "Playing The weekly roundup.");

  play.click();
  assert.equal(audio.paused, true);
  assert.equal(play.textContent, "Resume");
  assert.equal(shell.announcer.textContent, "Paused The weekly roundup.");

  play.click();
  await settle();
  assert.equal(audio.paused, false, "Resume carries on");
  assert.equal(play.textContent, "Pause");

  player.querySelector(".ps-player-toggle").click();
  assert.equal(play.textContent, "Resume", "the player's own Pause is followed");

  await playback.play({ feedId: "talk", episodeId: "x", title: "Other", subtitle: "Another Talk" });
  assert.equal(play.textContent, "Play", "another episode in the player");
  playback.stop();
  assert.equal(play.textContent, "Play");
});

test("opening the episode that is already playing shows Pause", async () => {
  const { page } = setup({ before: (playback) => playback.play({ feedId: "news.daily", episodeId: "ep 1", title: "The weekly roundup", subtitle: "Morning News" }) });
  await settle();
  assert.equal(playButton(page).textContent, "Pause");
});

for (const [name, episode, reason, detail] of [
  ["not downloaded", { ...EP, status: "new", downloaded: false, media_available: false }, "Not downloaded yet", /has not downloaded/],
  ["removed from storage", { ...EP, status: "cleaned", downloaded: false, media_available: false }, "Removed from storage", /clean-up setting/],
  ["downloaded with its file gone", { ...EP, media_available: false }, "Media file missing", /not in this server's storage/],
]) {
  test(`Play is disabled, with the reason, for an episode ${name}`, async () => {
    const { page, audio } = setup({ answers: { [EPISODE_PATH]: [ok(episode)] } });
    await settle();
    const play = playButton(page);
    assert.equal(play.disabled, true);
    const note = page.querySelector(`#${play.getAttribute("aria-describedby")}`);
    assert.equal(note.querySelector("strong").textContent, `${reason}. `);
    assert.match(note.textContent, detail);
    assert.match(fact(release(page), "Media").textContent, new RegExp(reason));
    play.click();
    assert.equal(audio.hasAttribute("src"), false, "nothing plays");
  });
}

// --- Not found, failure, offline. ---

test("an unknown episode of a known feed is not found, with the way back to the podcast", async () => {
  const { page, navigated } = setup({ answers: { [EPISODE_PATH]: [missing] } });
  await settle();
  assert.equal(page.querySelector("h1").textContent, "Episode not found");
  const state = page.querySelector(".ps-episode-status ps-empty-state");
  assert.match(state.textContent, /Morning News has no episode with the ID “ep 1”/);
  assert.ok(page.querySelector(".ps-episode-body").hidden);
  button(state, "Go to the podcast").click();
  assert.deepEqual(navigated, ["/app/feeds/news%2Edaily?status=error"]);
});

test("an unknown feed is not found, with the way back to the Library", async () => {
  const { page, navigated } = setup({ feedId: "gone", answers: { "/api/v1/feeds/gone/episodes/ep%201": [missing] } });
  await settle();
  assert.equal(page.querySelector("h1").textContent, "Podcast not found");
  const state = page.querySelector(".ps-episode-status ps-empty-state");
  assert.match(state.textContent, /no feed with the ID “gone”/);
  button(state, "Go to the Library").click();
  assert.deepEqual(navigated, ["/app/?category=News"]);
});

test("a feed the Library no longer lists is not found even if the episode answers", async () => {
  const { page } = setup({ answers: { "/api/v1/library": [library([OTHER])] } });
  await settle();
  assert.equal(page.querySelector("h1").textContent, "Podcast not found");
});

test("a failed request shows the failure with its reference, and Retry loads again", async () => {
  const { page, calls } = setup({ answers: { [EPISODE_PATH]: [broken, ok(EP)] } });
  await settle();
  const panel = page.querySelector(".ps-episode-status ps-error-panel");
  assert.match(panel.textContent, /The database is locked\./);
  assert.match(panel.textContent, /corr-42/);
  button(panel, "Try again").click();
  await settle();
  assert.equal(calls.filter((p) => p === EPISODE_PATH).length, 2);
  assert.equal(page.querySelector("h1").textContent, "The weekly roundup");
  assert.equal(page.querySelector(".ps-episode-status ps-error-panel"), null);
});

test("no connection on the first load is a failure with Retry, not a blank page", async () => {
  const { page } = setup({ answers: { [EPISODE_PATH]: [lost] } });
  await settle();
  const panel = page.querySelector("ps-error-panel");
  assert.match(panel.textContent, /Podsync could not be reached\./);
  assert.ok(button(panel, "Try again"));
});

test("an expired session leaves the page to the shell", async () => {
  const { page } = setup({ answers: { [EPISODE_PATH]: [{ status: 401, ok: false, body: null }] } });
  await settle();
  assert.ok(page.querySelector("ps-skeleton"));
  assert.equal(page.querySelector("ps-error-panel"), null);
});

test("offline after loading keeps the page visible, labelled stale, with the banner", async () => {
  const { page, shell, visibility } = setup({ answers: { [EPISODE_PATH]: [ok(EP), lost, ok(EP)] } });
  await settle();
  visibility.show();
  await settle();
  assert.equal(page.querySelector("h1").textContent, "The weekly roundup", "the last loaded content stays");
  const stale = page.querySelector(".ps-episode-stale");
  assert.equal(stale.hidden, false);
  assert.match(stale.textContent, /may be out of date/);
  const banner = shell.notices.querySelector('[data-state="offline"]');
  button(banner, "Retry connection").click();
  await settle();
  assert.equal(shell.notices.querySelector('[data-state="offline"]'), null, "back online: banner gone");
  assert.equal(stale.hidden, true);
});

// --- Refresh and lifecycle. ---

test("reloads when an operation ends and when the tab is shown again", async () => {
  const { page, calls, finish, visibility } = setup({ answers: { [EPISODE_PATH]: [ok(FAILED), ok(EP)] } });
  await settle();
  assert.equal(playButton(page).disabled, true);
  for (const fn of finish) fn();
  await settle();
  assert.equal(playButton(page).disabled, false, "the episode downloaded meanwhile");
  visibility.show();
  await settle();
  assert.equal(calls.filter((p) => p === EPISODE_PATH).length, 3);
});

test("unmount stops listening and drops late answers", async () => {
  const { page, view, finish, visibility, playback } = setup();
  view.unmount();
  await settle();
  assert.ok(page.querySelector("ps-skeleton"), "a late answer draws nothing");
  assert.equal(finish.size, 0);
  assert.equal(visibility.listeners.size, 0);
  await playback.play({ feedId: "news.daily", episodeId: "ep 1", title: "x", subtitle: "y" });
  assert.equal(playButton(page).textContent, "Play", "the player is no longer followed");
});

// --- Administrators: the Decision Trace and recovery. ---

const RECOVERY_PATH = `${EPISODE_PATH}/recovery-preview`;
const JOBS_KEY = "POST /api/feeds/news.daily/signature-jobs";
const TRACE = {
  truncated: false,
  entries: [
    { at: "2026-11-27T10:00:00Z", kind: "run", event: "started", execution_id: "run-1" },
    { at: "2026-11-27T10:00:01Z", kind: "decision", event: "download_failed", reason: "episode download failed", source: "error", execution_id: "run-1" },
    { at: "2026-11-27T10:00:02Z", kind: "run", event: "failed", detail: "feed update failed", execution_id: "run-1" },
    { at: "2026-11-27T11:00:00Z", kind: "review", event: "approved", field: "title", actor: "josh" },
    { at: "2026-11-27T12:00:00Z", kind: "job", event: "done", job_kind: "reprocess" },
  ],
};
const PLAN = {
  feed_id: "news.daily",
  episode_id: "ep 1",
  title: "The weekly roundup",
  current: { status: "error", reason_code: "download_failed", reason: "episode download failed", last_error: "HTTP Error 503", retry_count: 2 },
  recovered: { status: "published", reason_code: "downloaded", reason: "episode media downloaded successfully", retry_count: 2 },
  artifacts: [
    { kind: "media", path: "news.daily/ep 1.mp3", change: "write" },
    { kind: "feed_xml", path: "news.daily.xml", change: "rebuild" },
  ],
  warning: "No other episode changes.",
  token: "token-1",
};
const CLEANED_PLAN = {
  ...PLAN,
  current: { status: "cleaned", retry_count: 1 },
  recovered: { status: "published", reason_code: "downloaded", reason: "episode media downloaded successfully", retry_count: 1 },
  warning: "Recovery downloads this cleaned episode again from its source with the feed's current settings. If the download fails, the episode stays cleaned and the attempt is added to its history. No other episode changes.",
  token: "token-cleaned",
};
const traceSection = (page) => page.querySelector(".ps-episode-trace");
const recoverySection = (page) => page.querySelector(".ps-episode-recovery");

test("trace entries read as words, with the record's own text as detail", () => {
  assert.deepEqual(traceText(TRACE.entries[0]), { title: "Run started", detail: "" });
  assert.deepEqual(traceText(TRACE.entries[1]), { title: "Episode download failed", detail: "download_failed · decided by error" });
  assert.deepEqual(traceText(TRACE.entries[2]), { title: "Run failed", detail: "feed update failed" });
  assert.deepEqual(traceText(TRACE.entries[3]), { title: "Title approved", detail: "by josh" });
  assert.deepEqual(traceText({ kind: "review", event: "proposed", field: "description", detail: "<b>new</b>" }), { title: "New description proposed for review", detail: "<b>new</b>" });
  assert.deepEqual(traceText({ kind: "job", event: "failed", job_kind: "recover", detail: "recovery failed: 503" }), { title: "Recovery failed", detail: "recovery failed: 503" });
  assert.equal(artifactText(PLAN.artifacts[1]), "Feed XML news.daily.xml: rebuilt; only this episode's entry changes");
});

const EVIDENCE_TRACE = {
  truncated: false,
  entries: [
    { at: "2026-11-27T10:00:00Z", kind: "run", event: "started", execution_id: "run-evidence-1" },
    {
      at: "2026-11-27T10:00:01Z",
      kind: "download",
      event: "failed",
      execution_id: "run-evidence-1",
      failure_category: "provider",
      evidence: {
        kind: "download",
        outcome: "failed",
        error: "GET https://api.example/v?… failed",
        failure_category: "provider",
        reason_code: "download_failed",
        download: {
          downloader: { binary: "/opt/yt-dlp", version: "2026.12.12", dependencies: ["ffmpeg 6.1"], timeout_seconds: 600 },
          args: ["--format", "bestaudio", "--password", "***", "https://video.example/watch?…"],
          settings: {
            feed_id: "news.daily",
            provider: "youtube",
            source_url: "https://youtube.com/channel/news?…",
            format: "audio",
            quality: "high",
            max_height: 720,
            youtube_dl_args: ["--embed-subs", "Authorization: ***"],
            filters: { title: "news" },
            page_size: 10,
            playlist_sort: "desc",
          },
        },
      },
    },
    {
      at: "2026-11-27T10:00:02Z",
      kind: "hook",
      event: "failed",
      execution_id: "run-evidence-1",
      failure_category: "hook",
      evidence: {
        kind: "hook",
        outcome: "failed",
        error: "hook failed https://hook.example/notify?…",
        failure_category: "hook",
        reason_code: "hook_failed",
        hook: {
          list: "post_episode_download",
          index: 0,
          name: "notify",
          mode: "direct",
          timeout_seconds: 30,
          outcome: "failed",
          error: "hook failed https://hook.example/notify?…",
          failure_category: "hook",
          reason_code: "hook_failed",
        },
      },
    },
    {
      at: "2026-11-27T10:00:03Z",
      kind: "decision",
      event: "hook_failed",
      reason: "Post-download hook 1 failed",
      source: "error",
      failure_category: "hook",
      execution_id: "run-evidence-1",
    },
  ],
};

test("download and hook evidence read as words with their settings and outcome", () => {
  const download = traceText(EVIDENCE_TRACE.entries[1]);
  assert.equal(download.title, "Download failed");
  assert.match(download.detail, /Downloader: \/opt\/yt-dlp 2026\.12\.12/);
  assert.match(download.detail, /Dependencies: ffmpeg 6\.1/);
  assert.match(download.detail, /Args: --format bestaudio --password \*\*\*/);
  assert.match(download.detail, /Settings: source https:\/\/youtube\.com\/channel\/news\?… · provider youtube · format audio · quality high/);
  assert.match(download.detail, /filter title news/);
  assert.match(download.detail, /Error: GET https:\/\/api\.example\/v\?… failed/);
  const hook = traceText(EVIDENCE_TRACE.entries[2]);
  assert.equal(hook.title, 'Hook 1 "notify" failed');
  assert.equal(hook.detail, "post_episode_download · direct mode · timeout 30s · hook failed https://hook.example/notify?…");
  assert.equal(traceText(EVIDENCE_TRACE.entries[3]).detail, "hook_failed · decided by error · category hook");
});

test("the decision trace shows evidence, hook failures and the execution ID as text", async () => {
  const { page } = setup({ answers: { [TRACE_PATH]: [ok(EVIDENCE_TRACE)] } });
  await settle();
  await settle();
  const section = traceSection(page);
  const text = section.textContent;
  assert.match(text, /Download failed/);
  assert.match(text, /\/opt\/yt-dlp 2026\.12\.12/);
  assert.match(text, /ffmpeg 6\.1/);
  assert.match(text, /--format bestaudio/);
  assert.match(text, /format audio · quality high/);
  assert.match(text, /Hook 1 "notify" failed/);
  assert.match(text, /post_episode_download · direct mode · timeout 30s/);
  const executions = [...section.querySelectorAll(".ps-episode-trace-execution")].map((node) => node.textContent);
  assert.deepEqual(executions, ["Execution run-evidence-1", "Execution run-evidence-1", "Execution run-evidence-1", "Execution run-evidence-1"]);
  assert.ok(!text.includes("SYNTHETIC"));
  assert.equal(section.querySelector("img"), null);
});

test("an administrator sees the decision trace oldest first, drawn as text", async () => {
  const hostile = { at: "2026-11-27T13:00:00Z", kind: "review", event: "proposed", field: "title", detail: "<img src=x onerror=alert(1)>" };
  const { page, calls } = setup({ answers: { [TRACE_PATH]: [ok({ ...TRACE, entries: [...TRACE.entries, hostile] })] } });
  await settle();
  await settle();
  assert.ok(calls.includes(TRACE_PATH));
  const section = traceSection(page);
  assert.equal(section.querySelector("h2").textContent, "Decision trace");
  const items = [...section.querySelectorAll("li")];
  assert.deepEqual(
    items.map((li) => li.querySelector(".ps-episode-trace-title").textContent),
    ["Run started", "Episode download failed", "Run failed", "Title approved", "Reprocess finished", "New title proposed for review"],
  );
  assert.equal(items[0].querySelector("time").getAttribute("datetime"), "2026-11-27T10:00:00Z");
  assert.equal(section.querySelector("img"), null, "a proposed value stays text");
  assert.equal(items[5].querySelector(".ps-episode-trace-detail").textContent, "<img src=x onerror=alert(1)>");
  assert.ok([...section.querySelectorAll("p")].find((p) => p.textContent === "Older entries are not shown.").hidden, "nothing was left out");
});

test("an episode with no history shows the empty state in the trace, and a truncated one says so", async () => {
  const { page } = setup({ answers: { [TRACE_PATH]: [ok({ entries: [], truncated: false })] } });
  await settle();
  await settle();
  const section = traceSection(page);
  assert.equal(section.querySelectorAll("li").length, 0);
  assert.match(section.textContent, /No history for this episode/);

  reset();
  const long = setup({ answers: { [TRACE_PATH]: [ok({ ...TRACE, truncated: true })] } });
  await settle();
  await settle();
  assert.match(traceSection(long.page).textContent, /Older entries are not shown\./);
});

test("a failed trace request shows the failure with Retry in the trace, and the page stays", async () => {
  const { page, calls } = setup({ answers: { [TRACE_PATH]: [broken, ok(TRACE)] } });
  await settle();
  await settle();
  const section = traceSection(page);
  assert.match(section.textContent, /The database is locked\./);
  assert.equal(page.querySelector(".ps-episode-body").hidden, false);
  button(section, "Try again").click();
  await settle();
  assert.equal(calls.filter((c) => c === TRACE_PATH).length, 2);
  assert.equal(section.querySelectorAll("li").length, TRACE.entries.length);
});

test("a listener sees no trace and no recovery, and asks for neither", async () => {
  const { page, calls } = setup({ role: LISTENER, answers: { [EPISODE_PATH]: [ok({ ...FAILED, diagnostics: undefined })] } });
  await settle();
  await settle();
  assert.equal(traceSection(page), null);
  assert.equal(recoverySection(page), null);
  assert.ok(!calls.includes(TRACE_PATH));
});

test("recovery is offered for a failed or cleaned episode, not a downloaded one", async () => {
  const done = setup({ answers: { [TRACE_PATH]: [ok(TRACE)] } });
  await settle();
  assert.equal(recoverySection(done.page).hidden, true);
  reset();
  const failed = setup({ answers: { [EPISODE_PATH]: [ok(FAILED)], [TRACE_PATH]: [ok(TRACE)] } });
  await settle();
  assert.equal(recoverySection(failed.page).hidden, false);
  reset();
  const cleaned = setup({ answers: { [EPISODE_PATH]: [ok(CLEANED)], [TRACE_PATH]: [ok(TRACE)] } });
  await settle();
  assert.equal(recoverySection(cleaned.page).hidden, false);
});

test("an administrator previews and recovers a cleaned episode, which can play afterwards", async () => {
  const { page, posts, tracked, finish, audio } = setup({
    answers: {
      [EPISODE_PATH]: [ok(CLEANED), ok(EP)],
      [TRACE_PATH]: [ok(TRACE)],
      [RECOVERY_PATH]: [ok(CLEANED_PLAN)],
      [JOBS_KEY]: [{ status: 202, ok: true, method: "POST", body: { id: "job-10", operation_id: "op-10" } }],
    },
  });
  await settle();
  const play = playButton(page);
  assert.equal(play.disabled, true, "cleaned episode media is absent");
  assert.match(page.querySelector(`#${play.getAttribute("aria-describedby")}`).textContent, /Removed from storage/);
  const section = recoverySection(page);
  assert.equal(section.hidden, false);

  button(section, "Preview recovery").click();
  await settle();
  assert.equal(posts.length, 0, "the preview changes nothing");
  const stateRows = section.querySelectorAll("tbody tr")[0].querySelectorAll("ps-status-label");
  assert.equal(stateRows[0].status, "cleaned");
  assert.equal(stateRows[1].status, "published");
  assert.match(section.textContent, /cleaned episode again from its source with the feed's current settings/);
  assert.match(section.textContent, /stays cleaned/);

  button(section, "Recover episode").click();
  await settle();
  assert.deepEqual(posts, [{ key: JOBS_KEY, body: { kind: "recover", episode_id: "ep 1", preview_token: "token-cleaned" } }]);
  assert.deepEqual(tracked, [{ id: "op-10", label: "Recover The weekly roundup" }]);

  for (const fn of finish) fn();
  await settle();
  assert.equal(playButton(page).disabled, false, "the recovered media can be played");
  assert.equal(playButton(page).textContent, "Play");
  assert.match(fact(release(page), "Media").textContent, /Stored on this server/);
  playButton(page).click();
  await settle();
  assert.equal(audio.src, "/api/feeds/news.daily/episodes/ep%201/media");
});

test("the recovery preview shows now and after, and the files, before anything is posted", async () => {
  const { page, posts, tracked, calls } = setup({
    answers: {
      [EPISODE_PATH]: [ok(FAILED)],
      [TRACE_PATH]: [ok(TRACE)],
      [RECOVERY_PATH]: [ok(PLAN)],
      [JOBS_KEY]: [{ status: 202, ok: true, method: "POST", body: { id: "job-9", operation_id: "op-9" } }],
    },
  });
  await settle();
  const section = recoverySection(page);
  button(section, "Preview recovery").click();
  await settle();
  assert.ok(calls.includes(RECOVERY_PATH));
  assert.equal(posts.length, 0, "the preview changes nothing");
  const rows = [...section.querySelectorAll("tbody tr")].map((tr) => [...tr.children].map((cell) => cell.textContent.trim()));
  assert.equal(rows[0][0], "State");
  assert.equal(section.querySelectorAll("tbody tr")[0].querySelectorAll("ps-status-label")[1].status, "published");
  assert.deepEqual(rows[1], ["Reason", "episode download failed", "episode media downloaded successfully"]);
  assert.deepEqual(rows[2], ["Last error", "HTTP Error 503", "None"]);
  assert.deepEqual(rows[3], ["Attempts", "2", "2"]);
  assert.deepEqual([...section.querySelectorAll("li")].map((li) => li.textContent), [
    "Media file news.daily/ep 1.mp3: written",
    "Feed XML news.daily.xml: rebuilt; only this episode's entry changes",
  ]);
  assert.match(section.textContent, /No other episode changes\./);

  button(section, "Recover episode").click();
  await settle();
  assert.deepEqual(posts, [{ key: JOBS_KEY, body: { kind: "recover", episode_id: "ep 1", preview_token: "token-1" } }]);
  assert.deepEqual(tracked, [{ id: "op-9", label: "Recover The weekly roundup" }]);
  assert.match(section.querySelector("[role=status]").textContent, /Recovery of The weekly roundup has started\./);
});

test("Cancel withdraws the recovery preview and posts nothing", async () => {
  const { page, posts } = setup({ answers: { [EPISODE_PATH]: [ok(FAILED)], [TRACE_PATH]: [ok(TRACE)], [RECOVERY_PATH]: [ok(PLAN)] } });
  await settle();
  const section = recoverySection(page);
  button(section, "Preview recovery").click();
  await settle();
  button(section, "Cancel").click();
  assert.equal(section.querySelector("table"), null);
  assert.equal(posts.length, 0);
});

test("a stale recovery preview is refused and says to preview again", async () => {
  const conflict = { status: 409, ok: false, method: "POST", body: { error: { kind: "conflict", message: "changed" }, correlation_id: "c" } };
  const { page, tracked } = setup({ answers: { [EPISODE_PATH]: [ok(FAILED)], [TRACE_PATH]: [ok(TRACE)], [RECOVERY_PATH]: [ok(PLAN)], [JOBS_KEY]: [conflict] } });
  await settle();
  const section = recoverySection(page);
  button(section, "Preview recovery").click();
  await settle();
  button(section, "Recover episode").click();
  await settle();
  assert.equal(section.querySelector("table"), null, "the stale preview is withdrawn");
  assert.match(section.querySelector("[role=status]").textContent, /changed since the preview\. Nothing was changed; preview the recovery again\./);
  assert.deepEqual(tracked, []);
});

test("a refused recovery preview shows the server's reason in the section", async () => {
  const refused = { status: 422, ok: false, method: "GET", body: { error: { kind: "invalid", message: "the feed's filters now exclude this episode" }, correlation_id: "c" } };
  const { page } = setup({ answers: { [EPISODE_PATH]: [ok(FAILED)], [TRACE_PATH]: [ok(TRACE)], [RECOVERY_PATH]: [refused] } });
  await settle();
  const section = recoverySection(page);
  button(section, "Preview recovery").click();
  await settle();
  assert.match(section.textContent, /the feed's filters now exclude this episode/);
});

test("a cleaned episode without a media address shows the server's refusal in the section", async () => {
  const refused = { status: 422, ok: false, method: "GET", body: { error: { kind: "invalid", message: "this episode has no media address to download from" }, correlation_id: "c" } };
  const { page } = setup({ answers: { [EPISODE_PATH]: [ok(CLEANED)], [TRACE_PATH]: [ok(TRACE)], [RECOVERY_PATH]: [refused] } });
  await settle();
  const section = recoverySection(page);
  assert.equal(section.hidden, false);
  button(section, "Preview recovery").click();
  await settle();
  assert.match(section.textContent, /this episode has no media address to download from/);
});
