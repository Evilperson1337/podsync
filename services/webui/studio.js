// Publishing Studio: one feed's publication at a glance, and the way in to the rest of its work.
// /app/publishing lists the feeds so one can be chosen; /app/publishing/:feedId is the studio of
// that feed: how its last update went, what runs for it now, its newest episodes, and links to its
// configuration, its episodes and audio processing.
//
// Everything is read from what the other workspaces read: GET /api/v1/library (feeds.js),
// GET /api/feeds/{id}/episodes and GET /api/v1/operations. No endpoint is new. Outcomes go through
// fromOutcome and stateOf to the shared renderer; this module draws no state itself. The page is
// for administrators (routes.js): Update now is built only for them, and the server refuses every
// request of another role. It reloads when a followed operation ends and when the tab is shown
// again, and never polls.
import { h, uid, visuallyHidden } from "./components/base.js";
import "./components/artwork-card.js";
import "./components/episode-table.js";
import "./components/progress.js";
import "./components/status-label.js";
import { fromOutcome, stateOf } from "./states.js";
import { ADMINISTRATOR, href } from "./routes.js";
import { lastResult, providerLabel } from "./library.js";
import { describeSchedule } from "./schedule.js";
import { activeUpdate, countByStatus, selectEpisodes } from "./podcast.js";

/** How many of the newest episodes the studio lists; the rest are on Podcast details. */
export const RECENT = 5;

const ACTIVE = new Set(["queued", "running"]);

/**
 * recentEpisodes is the feed's newest episodes, newest first.
 * @param {{id: string, pub_date?: string}[]} episodes
 */
export const recentEpisodes = (episodes) => selectEpisodes(episodes, { q: "", statuses: [], sort: "newest" }).slice(0, RECENT);

/**
 * feedOperations is the queued and running operations that work on a feed, running first: its
 * updates and its audio processing jobs.
 * @param {{feed_id?: string, state: string}[]} operations
 * @param {string} feedId
 */
export function feedOperations(operations, feedId) {
  const mine = operations.filter((op) => op.feed_id === feedId && ACTIVE.has(op.state));
  return [...mine.filter((op) => op.state === "running"), ...mine.filter((op) => op.state !== "running")];
}

/**
 * rack pairs each feed with what it is doing now: "running" or "queued" when an update of it is in
 * the registry, else how its last update went ("failed", "succeeded" or "new"). Feeds keep the
 * Library's order.
 * @param {{id: string}[]} feeds
 * @param {{kind: string, feed_id?: string, state: string}[]} operations
 */
export function rack(feeds, operations) {
  return feeds.map((feed) => ({ feed, status: activeUpdate(operations, feed.id)?.state ?? lastResult(feed) }));
}

const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
const clock = new Intl.DateTimeFormat(undefined, { timeStyle: "short" });
const time = (text) => h("time", { datetime: text }, dateTime.format(new Date(text)));
const FORMATS = { audio: "Audio podcast", video: "Video podcast", custom: "Custom format" };

// Audio processing is in the current interface until its own workspace exists.
const PROCESSING_ADDRESS = "/#signatures";

/**
 * mountStudio draws the studio of the feed in params.feedId, or the list of feeds to choose from
 * when there is none, and starts loading it.
 * @param {object} ctx
 * @param {{request: Function}} ctx.api
 * @param {{render: Function, clear: Function, announce: Function}} ctx.states the shared renderer
 * @param {{track: Function, onFinish: Function}} ctx.operations
 * @param {{load: Function}} ctx.feeds
 * @param {{play: Function}} ctx.playback
 * @param {string} ctx.role
 * @param {{feedId?: string}} ctx.params
 * @param {(path: string) => void} ctx.navigate
 * @param {{visibilityState: string, addEventListener: Function, removeEventListener: Function}} [ctx.visibility]
 * @returns {{title: string, heading: Element, page: Element, unmount: () => void}}
 */
export function mountStudio(ctx) {
  const { api, states, role } = ctx;
  const feedId = ctx.params?.feedId;
  const admin = role === ADMINISTRATOR;
  const visibility = ctx.visibility ?? globalThis.document;
  const updatePath = feedId === undefined ? "" : `/api/feeds/${encodeURIComponent(feedId)}/update`;
  const reprocessPath = feedId === undefined ? "" : `/api/feeds/${encodeURIComponent(feedId)}/reprocess-preview`;
  const jobsPath = feedId === undefined ? "" : `/api/feeds/${encodeURIComponent(feedId)}/signature-jobs`;

  /** @type {{feeds: object[], feed?: object, episodes: object[], operations: object[], at: number} | null} */
  let data = null;
  let generation = 0;
  let mounted = true;
  let offline = false;

  const heading = h("h1", { tabindex: "-1" }, "Publishing Studio");
  const status = h("div", { class: "ps-studio-status" });
  const stale = h("p", { class: "ps-studio-stale", hidden: true });
  const body = h("div", { class: "ps-studio-body", hidden: true });

  // The header of a feed's studio is always there, so the heading can take focus while it loads.
  const art = h("ps-artwork-card");
  const artHost = h("div", { class: "ps-podcast-art ps-studio-art", hidden: true }, art);
  const facts = h("p", { class: "ps-muted" });
  const updateButton = h("button", { type: "button", class: "ps-primary", onclick: () => updateNow() }, "Update now");
  const reprocessButton = h("button", { type: "button", onclick: () => previewReprocess() }, "Preview reprocess");
  const updateResult = h("div", { class: "ps-studio-update-result" });
  const reprocessHost = h("div", { class: "ps-studio-reprocess" });
  const rss = h("span", {});
  const actions = h("div", { class: "ps-podcast-actions" }, admin ? updateButton : null, admin ? reprocessButton : null, rss, admin ? updateResult : null);
  const intro = h("div", { class: "ps-podcast-intro" }, h("p", { class: "ps-eyebrow" }, feedId === undefined ? "Publishing" : "Studio / Production"), heading, facts, feedId === undefined ? null : actions);
  const hero = h("header", { class: "ps-podcast-hero" }, artHost, intro);
  const back = feedId === undefined ? null : h("a", { class: "ps-podcast-back", href: href("publishing") }, h("span", { "aria-hidden": "true" }, "← "), "Publishing Studio");
  const page = h("div", { class: "ps-page ps-studio" }, back, hero, admin ? reprocessHost : null, stale, status, body);

  // --- The feed list, when no feed is chosen. ---

  function drawRack() {
    const items = rack(data.feeds, data.operations).map(({ feed, status: state }) => {
      const total = Object.values(feed.episodes ?? {}).reduce((sum, count) => sum + (Number(count) || 0), 0);
      const meta = `${describeSchedule(feed.schedule)} · ${plural(total, "episode")}`;
      return h(
        "li",
        {},
        h("a", { href: href("publishing-feed", { feedId: feed.id }) }, feed.title),
        h("ps-status-label", { status: state }),
        h("span", { class: "ps-studio-rack-meta" }, meta),
        feed.last_failure && state === "failed" ? h("span", { class: "ps-studio-rack-failure ps-muted" }, feed.last_failure) : null,
      );
    });
    body.replaceChildren(h("ul", { class: "ps-studio-rack", "aria-label": "Feeds" }, items));
  }

  // --- One feed's studio. ---

  function drawFeed() {
    const { feed, episodes } = data;
    heading.textContent = feed.title;
    art.src = feed.artwork_url ?? "";
    art.heading = feed.title;
    artHost.hidden = false;
    facts.textContent = [feed.category, FORMATS[feed.format] ?? feed.format, feed.provider && providerLabel(feed.provider)].filter(Boolean).join(" · ");
    rss.replaceChildren(
      feed.rss_url ? h("a", { class: "ps-button-link", href: feed.rss_url, target: "_blank", rel: "noopener noreferrer" }, "RSS", visuallyHidden(" (opens in a new tab)"), h("span", { "aria-hidden": "true" }, " ↗")) : "",
    );
    body.replaceChildren(h("div", { class: "ps-podcast-body" }, h("div", { class: "ps-studio-main" }, publication(feed, episodes), production(feed), recent(feed, episodes)), entries(feed)));
  }

  function section(title, ...content) {
    const id = uid("ps-studio-section");
    return h("section", { class: "ps-studio-section", "aria-labelledby": id }, h("h2", { id }, title), ...content);
  }

  function publication(feed, episodes) {
    const outcome = lastResult(feed);
    const last =
      outcome === "failed"
        ? [h("ps-status-label", { status: "failed" }), " ", time(feed.last_failure_at), feed.last_failure ? ` · ${feed.last_failure}` : ""]
        : outcome === "succeeded"
          ? [h("ps-status-label", { status: "succeeded" }), " ", time(feed.last_success_at)]
          : ["Not updated yet."];
    const counts = countByStatus(episodes).map(([s, n]) => h("span", { class: "ps-studio-count" }, h("ps-status-label", { status: s }), ` ${n}`));
    const rows = [
      ["Last update", last],
      ["Episodes", episodes.length === 0 ? "None yet" : [plural(episodes.length, "episode"), h("div", { class: "ps-studio-counts" }, counts)]],
      feed.premium_skipped ? ["Waiting for a Premium session", plural(feed.premium_skipped, "episode")] : null,
      ["Schedule", describeSchedule(feed.schedule)],
      feed.next_run ? ["Next scheduled update", time(feed.next_run)] : null,
    ].filter(Boolean);
    return section("Publication status", h("dl", { class: "ps-podcast-facts" }, rows.flatMap(([term, value]) => [h("dt", {}, term), h("dd", {}, value)])));
  }

  function production(feed) {
    const running = feedOperations(data.operations, feed.id);
    if (running.length === 0) return section("In production", h("p", { class: "ps-muted" }, "Nothing is running for this feed."));
    const items = running.map((op) => {
      const progress = typeof op.progress === "number" ? Math.round(op.progress * 100) : null;
      return h(
        "li",
        {},
        h("ps-status-label", { status: op.state }),
        h("div", {}, h("span", {}, op.label || "Working"), op.state === "running" ? h("ps-progress", { label: op.label || `Working on ${feed.title}`, value: progress }) : null),
      );
    });
    return section("In production", h("ul", { class: "ps-studio-jobs" }, items));
  }

  function recent(feed, episodes) {
    if (episodes.length === 0) {
      const host = h("div", {});
      states.render(
        stateOf("empty", {
          heading: "No episodes yet",
          message: admin ? "Podsync has not found any episodes for this feed. Update it to look for them." : "Podsync has not found any episodes for this feed.",
          action: admin ? "Update now" : undefined,
        }),
        { host, onAction: () => updateNow() },
      );
      return section("Recent episodes", host);
    }
    const table = h("ps-episode-table", { caption: `Recent episodes of ${feed.title}` });
    table.episodes = recentEpisodes(episodes).map((episode) => ({
      id: episode.id,
      title: episode.title,
      href: href("episode", { feedId: feed.id, episodeId: episode.id }),
      published: episode.pub_date && !episode.pub_date.startsWith("0001-") ? episode.pub_date : undefined,
      duration: episode.duration > 0 ? episode.duration : null,
      status: episode.status,
      playable: Boolean(episode.downloaded),
    }));
    table.addEventListener("ps-play-episode", (event) => {
      const episode = episodes.find((e) => e.id === event.detail.id);
      if (episode?.downloaded) ctx.playback.play({ feedId: feed.id, episodeId: episode.id, title: episode.title || episode.id, subtitle: feed.title });
    });
    return section("Recent episodes", table, h("p", {}, h("a", { href: href("feed", { feedId: feed.id }) }, `All ${plural(episodes.length, "episode")}`, h("span", { "aria-hidden": "true" }, " →"))));
  }

  // The ways on from here: each is a page that already exists.
  function entries(feed) {
    const id = uid("ps-studio-entries");
    const link = (to, label, hint, attrs = {}) => h("li", {}, h("a", { href: to, ...attrs }, label, h("span", { "aria-hidden": "true" }, " →")), h("span", { class: "ps-muted" }, hint));
    return h(
      "aside",
      { class: "ps-podcast-side", "aria-labelledby": id },
      h("h2", { id, class: "ps-eyebrow" }, "Work on this feed"),
      h(
        "ul",
        { class: "ps-studio-entries" },
        link(href("feed-settings", { feedId: feed.id }), "Configuration", "Source, schedule, retention and quality."),
        link(href("feed", { feedId: feed.id }), "Episodes", "Search, filter and play every episode."),
        link(PROCESSING_ADDRESS, "Processing", "Audio clips and trimming rules, in the current interface."),
      ),
    );
  }

  // updateNow asks the server to update the feed now. The server answers 202 and the operation
  // center follows the update; asking again is safe, because the server follows an update already
  // under way.
  async function updateNow() {
    updateButton.disabled = true;
    const outcome = await api.request(updatePath, { method: "POST" });
    if (!mounted) return;
    updateButton.disabled = false;
    if (outcome.status === 401) return;
    const state = outcome.status === 0 ? stateOf("failure", { message: "Podsync could not be reached." }) : fromOutcome(outcome);
    if (state?.kind === "progress" && state.operationId) {
      updateResult.replaceChildren();
      ctx.operations.track(state.operationId, `Update ${data?.feed?.title ?? feedId}`, { retry: { method: "POST", path: updatePath } });
      load();
    } else if (state) {
      states.render(state, { host: updateResult });
    }
  }

  async function previewReprocess() {
    reprocessButton.disabled = true;
    const outcome = await api.request(reprocessPath);
    if (!mounted) return;
    reprocessButton.disabled = false;
    if (!outcome.ok) return states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The reprocess preview could not be loaded." }), { host: reprocessHost, onAction: previewReprocess });
    const plan = outcome.body;
    const episodes = plan?.episodes ?? [];
    const apply = h("button", { type: "button", class: "ps-primary", onclick: () => startReprocess(plan, apply) }, `Reprocess ${episodes.length} downloaded ${episodes.length === 1 ? "episode" : "episodes"}`);
    reprocessHost.replaceChildren(h("section", { class: "ps-studio-section", "aria-label": "Reprocess preview" },
      h("h2", {}, "Reprocess preview"),
      h("p", {}, `The stored media for ${plural(episodes.length, "episode")} would be replaced with a new download using the current settings.`),
      h("p", { class: "ps-muted" }, plan?.warning ?? ""),
      h("ul", {}, episodes.map((episode) => h("li", {}, episode.title || episode.id, ` (${episode.id})`))),
      episodes.length ? apply : h("p", {}, "No downloaded episodes can be reprocessed."),
      h("button", { type: "button", onclick: () => reprocessHost.replaceChildren() }, "Cancel")));
  }

  async function startReprocess(plan, button) {
    button.disabled = true;
    const outcome = await api.request(jobsPath, { method: "POST", body: { kind: "reprocess_feed", preview_token: plan.token } });
    if (!mounted) return;
    button.disabled = false;
    if (!outcome.ok) return states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "Reprocessing could not be started." }), { host: reprocessHost, onAction: previewReprocess });
    reprocessHost.replaceChildren(h("p", { role: "status" }, `Reprocessing ${plural(plan.episodes.length, "episode")} has started.`));
    states.announce(`Reprocessing ${plural(plan.episodes.length, "episode")} has started.`);
    if (outcome.body?.operation_id) ctx.operations.track(outcome.body.operation_id, `Reprocess ${data?.feed?.title ?? feedId}`);
  }

  // --- Loading and outcomes. ---

  async function load() {
    const mine = ++generation;
    if (!data) states.render(stateOf("loading", { label: feedId === undefined ? "the feeds" : "the studio" }), { host: status });
    const [libraryOutcome, episodesOutcome, opsOutcome] = await Promise.all([
      ctx.feeds.load(),
      feedId === undefined ? null : api.request(`/api/feeds/${encodeURIComponent(feedId)}/episodes`),
      api.request("/api/v1/operations"),
    ]);
    if (!mounted || mine !== generation) return;
    // A 401 has already ended the session, and the shell shows why.
    if ([libraryOutcome, episodesOutcome, opsOutcome].some((outcome) => outcome?.status === 401)) return;

    if (libraryOutcome.status === 0 || episodesOutcome?.status === 0) {
      if (!data) return states.render(stateOf("failure", { message: "Podsync could not be reached.", retryable: true }), { host: status, onAction: load });
      // Keep what was loaded, say it is stale, and offer to try again.
      offline = true;
      stale.hidden = false;
      stale.textContent = `Showing the studio as of ${clock.format(data.at)}. It may be out of date.`;
      return states.render(stateOf("offline", { lastConnected: clock.format(data.at) }), { onAction: load });
    }
    const feeds = libraryOutcome.ok ? (libraryOutcome.body?.feeds ?? []) : [];
    const feed = feedId === undefined ? undefined : feeds.find((f) => f.id === feedId);
    if (feedId !== undefined && (episodesOutcome.status === 404 || (libraryOutcome.ok && !feed))) return showNotFound();

    const state = feedId === undefined ? fromOutcome(libraryOutcome, { items: (b) => b?.feeds ?? [] }) : (fromOutcome(libraryOutcome) ?? (episodesOutcome.ok ? null : fromOutcome(episodesOutcome)));
    if (state?.kind === "empty") return showNoFeeds();
    if (state) {
      if (data) {
        stale.hidden = false;
        stale.textContent = `Showing the studio as of ${clock.format(data.at)}. It may be out of date.`;
      }
      return states.render(state, { host: status, onAction: load });
    }

    reconnected();
    data = { feeds, feed, episodes: episodesOutcome?.body?.episodes ?? [], operations: opsOutcome.ok ? (opsOutcome.body?.operations ?? []) : [], at: Date.now() };
    status.replaceChildren();
    body.hidden = false;
    if (feedId === undefined) drawRack();
    else drawFeed();
  }

  function showNotFound() {
    reconnected();
    data = null;
    body.hidden = true;
    heading.textContent = "Feed not found";
    artHost.hidden = true;
    facts.textContent = "";
    rss.replaceChildren();
    const missing = stateOf("empty", {
      heading: "There is no feed at this address",
      message: `Podsync has no feed with the ID “${feedId}”. It may have been removed, or the address may be mistyped.`,
      action: "Choose a feed",
    });
    states.render(missing, { host: status, onAction: () => ctx.navigate(href("publishing")) });
  }

  function showNoFeeds() {
    reconnected();
    data = null;
    body.hidden = true;
    const empty = stateOf("empty", { heading: "No feeds yet", message: "Add a feed and its studio appears here.", action: "Add feed" });
    states.render(empty, { host: status, onAction: () => ctx.navigate(href("add-feed")) });
  }

  function reconnected() {
    stale.hidden = true;
    if (offline) states.clear("offline");
    offline = false;
  }

  // --- Refreshing. ---

  const stopFinish = ctx.operations.onFinish(() => load());
  const onVisible = () => {
    if (visibility.visibilityState === "visible") load();
  };
  visibility?.addEventListener("visibilitychange", onVisible);

  load();

  return {
    title: "Publishing Studio",
    heading,
    page,
    unmount() {
      mounted = false;
      stopFinish();
      visibility?.removeEventListener("visibilitychange", onVisible);
      if (offline) states.clear("offline");
    },
  };
}
