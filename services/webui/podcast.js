// The Podcast details workspace (/app/feeds/:feedId): one feed's artwork, source, schedule and last
// result, the update running for it, and its episodes with search, a status filter, sort and paging.
//
// Data comes from feeds.js (GET /api/v1/library), GET /api/feeds/{id}/episodes and
// GET /api/v1/operations. Outcomes go through fromOutcome to the shared renderer
// (docs/ui/states.md); this module draws no state itself. The search, status filter and sort live
// in the address (?q=&status=&sort=). The page reloads when an operation this browser follows ends
// and when the tab is shown again; it does not poll. See docs/ui/workspaces.md.
//
// Administrator-only elements: Update now, Edit settings, and the Update now action on an empty
// feed. Everything else is for every role, so the listener version can drop just those.
import { h, uid, visuallyHidden } from "./components/base.js";
import "./components/artwork-card.js";
import "./components/episode-table.js";
import "./components/filter-chips.js";
import "./components/progress.js";
import { statusInfo } from "./components/status-label.js";
import { fromOutcome, stateOf } from "./states.js";
import { ADMINISTRATOR, href } from "./routes.js";
import { lastResult, providerLabel } from "./library.js";
import { describeSchedule } from "./schedule.js";

// --- The model: pure functions of the loaded episodes and the filters. ---

export const SORTS = [
  { id: "newest", label: "Newest first" },
  { id: "oldest", label: "Oldest first" },
];
const DEFAULT_SORT = "newest";

/** How many episodes are drawn at first, and how many more each Show more adds. */
export const PAGE_SIZE = 50;

/**
 * @typedef {{q: string, statuses: string[], sort: string}} Filters
 * @typedef {import("./feeds.js").LibraryFeed & {rss_url?: string, next_run?: string,
 *   audiobookshelf?: {directory: string, linked: number}, premium_skipped?: number}} Feed
 * @typedef {{id: string, title: string, pub_date: string, duration: number, size: number, status: string, downloaded: boolean}} Episode
 *   as GET /api/feeds/{id}/episodes returns it (docs/admin.md)
 * @typedef {{id: string, kind: string, feed_id?: string, state: string, progress: number | null}} Operation
 */

/**
 * readFilters reads the filters from a query string. Unknown sorts read as the default.
 * @param {string} search
 * @returns {Filters}
 */
export function readFilters(search) {
  const params = new URLSearchParams(search);
  const sort = params.get("sort");
  return {
    q: params.get("q") ?? "",
    statuses: [...new Set(params.getAll("status").filter(Boolean))],
    sort: SORTS.some((s) => s.id === sort) ? sort : DEFAULT_SORT,
  };
}

/**
 * writeFilters is the query string for filters ("" for none), the inverse of readFilters.
 * @param {Filters} filters
 */
export function writeFilters({ q, statuses, sort }) {
  const params = new URLSearchParams();
  if (q) params.set("q", q);
  for (const status of statuses) params.append("status", status);
  if (sort !== DEFAULT_SORT) params.set("sort", sort);
  const text = params.toString();
  return text ? `?${text}` : "";
}

/** filtering reports whether filters narrow the list (sort does not). */
export const filtering = ({ q, statuses }) => q.trim() !== "" || statuses.length > 0;

// Go's zero time is how the server writes an unknown date.
const published = (episode) => {
  const at = Date.parse(episode.pub_date ?? "");
  return Number.isNaN(at) || at <= 0 ? null : at;
};

const newestFirst = (a, b) => (published(b) ?? -Infinity) - (published(a) ?? -Infinity) || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0);

/**
 * selectEpisodes is the episodes the filters let through, in the chosen order. The search matches
 * the title or ID; the status filter matches any selected status.
 * @param {Episode[]} episodes
 * @param {Filters} filters
 */
export function selectEpisodes(episodes, { q, statuses, sort }) {
  const needle = q.trim().toLocaleLowerCase();
  const shown = episodes
    .filter(
      (episode) =>
        (statuses.length === 0 || statuses.includes(episode.status)) &&
        (!needle || [episode.title, episode.id].some((text) => (text ?? "").toLocaleLowerCase().includes(needle))),
    )
    .sort(newestFirst);
  return sort === "oldest" ? shown.reverse() : shown;
}

// Statuses in the order an episode moves through them, then any the table does not know.
const STATUS_ORDER = ["new", "planned", "downloading", "processing", "stored", "published", "downloaded", "error", "cleaned"];
const rank = (status) => (STATUS_ORDER.includes(status) ? STATUS_ORDER.indexOf(status) : STATUS_ORDER.length);

/**
 * countByStatus counts episodes by status, in workflow order.
 * @param {Episode[]} episodes
 * @returns {[string, number][]}
 */
export function countByStatus(episodes) {
  const counts = new Map();
  for (const { status } of episodes) counts.set(status, (counts.get(status) ?? 0) + 1);
  return [...counts].sort(([a], [b]) => rank(a) - rank(b) || (a < b ? -1 : 1));
}

/**
 * statusOptions is the status filter's chips: each status the feed's episodes have, with its count,
 * and any selected status they no longer have, so a filter in the address can be turned off.
 * @param {Episode[]} episodes
 * @param {string[]} selected
 */
export function statusOptions(episodes, selected) {
  const counts = new Map(countByStatus(episodes));
  for (const status of selected) if (!counts.has(status)) counts.set(status, 0);
  return [...counts]
    .sort(([a], [b]) => rank(a) - rank(b) || (a < b ? -1 : 1))
    .map(([id, n]) => ({ id, label: `${statusInfo(id).text} (${n})` }));
}

const ACTIVE = new Set(["queued", "running"]);

/**
 * activeUpdate is the queued or running update of a feed in the server's operation registry, or
 * null when there is none.
 * @param {Operation[]} operations
 * @param {string} feedId
 */
export function activeUpdate(operations, feedId) {
  const mine = operations.filter((op) => op.kind === "feed-update" && op.feed_id === feedId && ACTIVE.has(op.state));
  return mine.find((op) => op.state === "running") ?? mine[0] ?? null;
}

const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
const clock = new Intl.DateTimeFormat(undefined, { timeStyle: "short" });
const time = (text) => h("time", { datetime: text }, dateTime.format(new Date(text)));

const FORMATS = { audio: "Audio podcast", video: "Video podcast", custom: "Custom format" };

// --- The view. ---

/**
 * mountPodcast draws a feed's page and starts loading it.
 * @param {object} ctx
 * @param {{request: Function}} ctx.api
 * @param {{render: Function, clear: Function, announce: Function}} ctx.states the shared renderer
 * @param {{track: Function, onFinish: Function}} ctx.operations
 * @param {{load: Function}} ctx.feeds
 * @param {{play: Function}} ctx.playback
 * @param {string} ctx.role
 * @param {{feedId: string}} ctx.params
 * @param {string} ctx.search the query string the page was opened with
 * @param {(search: string) => void} ctx.replace keeps the filters in the address
 * @param {(path: string) => void} ctx.navigate
 * @param {string} ctx.back the Library's address, with the filters it last had
 * @param {{visibilityState: string, addEventListener: Function, removeEventListener: Function}} [ctx.visibility]
 * @param {{writeText: (text: string) => Promise<void>}} [ctx.clipboard]
 * @param {number} [ctx.announceDelay] milliseconds of quiet before the result count is announced
 * @returns {{title: string, heading: Element, page: Element, unmount: () => void}}
 */
export function mountPodcast(ctx) {
  const { api, states, role } = ctx;
  const { feedId } = ctx.params;
  const admin = role === ADMINISTRATOR;
  const visibility = ctx.visibility ?? globalThis.document;
  const clipboard = ctx.clipboard ?? globalThis.navigator?.clipboard;
  const announceDelay = ctx.announceDelay ?? 400;
  const updatePath = `/api/feeds/${encodeURIComponent(feedId)}/update`;

  let filters = readFilters(ctx.search);
  let limit = PAGE_SIZE;
  /** @type {{feed: Feed, episodes: Episode[], operation: Operation | null, at: number} | null} */
  let data = null;
  let generation = 0;
  let mounted = true;
  let offline = false;
  let announceTimer = null;

  // The header: always there, so the heading can take focus while the page loads.
  const heading = h("h1", { tabindex: "-1" }, "Podcast details");
  const art = h("ps-artwork-card");
  const artHost = h("div", { class: "ps-podcast-art", hidden: true }, art);
  const author = h("p", { class: "ps-podcast-author" });
  const facts = h("p", { class: "ps-muted" });
  const counts = h("p", { class: "ps-podcast-counts" });
  const result = h("p", { class: "ps-podcast-result" });
  const running = h("div", { class: "ps-podcast-running" });
  const updateButton = h("button", { type: "button", class: "ps-primary", onclick: () => updateNow() }, "Update now");
  const updateResult = h("div", { class: "ps-podcast-update-result" });
  const actions = admin
    ? h(
        "div",
        { class: "ps-podcast-actions" },
        updateButton,
        h("a", { class: "ps-button-link", href: href("feed-settings", { feedId }) }, "Edit settings"),
        h("a", { class: "ps-button-link", href: href("publishing-feed", { feedId }) }, "Open studio"),
        updateResult,
      )
    : null;
  const details = h("div", { class: "ps-podcast-details", hidden: true }, author, facts, counts, result, running, actions);
  const stale = h("p", { class: "ps-podcast-stale", hidden: true });
  const status = h("div", { class: "ps-podcast-status" });

  // The episodes.
  const search = h("input", { type: "search", id: uid("ps-podcast-q"), autocomplete: "off", placeholder: "Search episodes…", value: filters.q });
  const sort = h(
    "select",
    { id: uid("ps-podcast-sort") },
    SORTS.map((s) => h("option", { value: s.id, selected: s.id === filters.sort }, s.label)),
  );
  sort.value = filters.sort;
  const clear = h("button", { type: "button", hidden: !filtering(filters), onclick: () => clearFilters() }, "Clear filters");
  const chips = h("ps-filter-chips", { label: "Status" });
  const chipRow = h("div", { class: "ps-library-filter" }, h("span", { "aria-hidden": "true" }, "Status"), chips);
  const tools = h(
    "div",
    { class: "ps-podcast-tools" },
    h(
      "div",
      { class: "ps-library-tools" },
      h("div", { class: "ps-library-search" }, h("label", { for: search.id }, visuallyHidden("Search episodes")), search),
      h("div", { class: "ps-library-sort" }, h("label", { for: sort.id }, "Sort"), sort),
      clear,
    ),
    chipRow,
  );
  const count = h("p", { class: "ps-library-count" });
  const table = h("ps-episode-table", { caption: "Episodes" });
  const results = h("div", { class: "ps-podcast-results" });
  const shownCount = h("p", { class: "ps-library-count" });
  const more = h("button", { type: "button", onclick: () => showMore() }, "Show more");
  const paging = h("div", { class: "ps-podcast-paging" }, shownCount, more);

  search.addEventListener("input", () => change({ q: search.value }));
  sort.addEventListener("change", () => change({ sort: sort.value }));
  chips.addEventListener("ps-filter-change", (event) => change({ statuses: event.detail.selected }));
  table.addEventListener("ps-play-episode", (event) => play(event.detail.id));

  const episodesId = uid("ps-podcast-episodes");
  const episodes = h(
    "section",
    { class: "ps-podcast-episodes", "aria-labelledby": episodesId },
    h("div", { class: "ps-podcast-episodes-head" }, h("h2", { id: episodesId }, "Episodes"), count),
    tools,
    results,
    paging,
  );
  const sideId = uid("ps-podcast-side");
  const sideList = h("dl", { class: "ps-podcast-facts" });
  const side = h("aside", { class: "ps-podcast-side", "aria-labelledby": sideId }, h("h2", { id: sideId, class: "ps-eyebrow" }, "Source & distribution"), sideList);
  const body = h("div", { class: "ps-podcast-body", hidden: true }, episodes, side);

  const page = h(
    "div",
    { class: "ps-page ps-podcast" },
    h("a", { class: "ps-podcast-back", href: ctx.back }, h("span", { "aria-hidden": "true" }, "← "), "Library"),
    h("header", { class: "ps-podcast-hero" }, artHost, h("div", { class: "ps-podcast-intro" }, h("p", { class: "ps-eyebrow" }, "The collection / Podcast"), heading, details)),
    stale,
    status,
    body,
  );

  // --- Loading and outcomes. ---

  async function load() {
    const mine = ++generation;
    if (!data) states.render(stateOf("loading", { label: "the podcast" }), { host: status });
    const [libraryOutcome, episodesOutcome, opsOutcome] = await Promise.all([
      ctx.feeds.load(),
      api.request(`/api/feeds/${encodeURIComponent(feedId)}/episodes`),
      api.request("/api/v1/operations"),
    ]);
    if (!mounted || mine !== generation) return;
    // A 401 has already ended the session, and the shell shows why.
    if ([libraryOutcome, episodesOutcome, opsOutcome].some((outcome) => outcome.status === 401)) return;

    if (libraryOutcome.status === 0 || episodesOutcome.status === 0) {
      if (!data) return states.render(stateOf("failure", { message: "Podsync could not be reached.", retryable: true }), { host: status, onAction: load });
      // Keep what was loaded, say it is stale, and offer to try again.
      offline = true;
      showStale();
      return states.render(stateOf("offline", { lastConnected: clock.format(data.at) }), { onAction: load });
    }
    const feed = libraryOutcome.ok ? libraryOutcome.body?.feeds?.find((f) => f.id === feedId) : undefined;
    if (episodesOutcome.status === 404 || (libraryOutcome.ok && !feed)) return showNotFound();
    const state = fromOutcome(libraryOutcome) ?? (episodesOutcome.ok ? null : fromOutcome(episodesOutcome));
    if (state) {
      // What was loaded stays below the failure, labelled stale.
      if (data) showStale();
      return states.render(state, { host: status, onAction: load });
    }

    reconnected();
    const operations = opsOutcome.ok ? (opsOutcome.body?.operations ?? []) : [];
    data = { feed, episodes: episodesOutcome.body?.episodes ?? [], operation: activeUpdate(operations, feedId), at: Date.now() };
    status.replaceChildren();
    draw();
  }

  function showNotFound() {
    reconnected();
    data = null;
    artHost.hidden = true;
    details.hidden = true;
    body.hidden = true;
    heading.textContent = "Podcast not found";
    const missing = stateOf("empty", {
      heading: "There is no feed at this address",
      message: `Podsync has no feed with the ID “${feedId}”. It may have been removed, or the address may be mistyped.`,
      action: "Go to the Library",
    });
    states.render(missing, { host: status, onAction: () => ctx.navigate(ctx.back) });
  }

  function showStale() {
    stale.hidden = false;
    stale.textContent = `Showing this podcast as of ${clock.format(data.at)}. It may be out of date.`;
  }

  function reconnected() {
    stale.hidden = true;
    if (offline) states.clear("offline");
    offline = false;
  }

  // --- Drawing loaded data. ---

  function draw() {
    const { feed, episodes } = data;
    heading.textContent = feed.title;
    table.caption = `Episodes of ${feed.title}`;
    art.src = feed.artwork_url ?? "";
    art.heading = feed.title;
    artHost.hidden = false;
    details.hidden = false;
    body.hidden = false;

    author.textContent = feed.author ?? "";
    author.hidden = !feed.author;
    facts.textContent = [feed.category, FORMATS[feed.format] ?? feed.format, feed.provider && providerLabel(feed.provider)].filter(Boolean).join(" · ");
    counts.replaceChildren(
      plural(episodes.length, "episode"),
      ...countByStatus(episodes).flatMap(([s, n]) => [" · ", h("ps-status-label", { status: s }), ` ${n}`]),
      feed.premium_skipped ? ` · ${feed.premium_skipped} waiting for a Premium session` : "",
    );
    result.replaceChildren(...lastUpdate(feed));
    drawUpdate();
    drawSide(feed);
    drawEpisodes();
  }

  function lastUpdate(feed) {
    const outcome = lastResult(feed);
    if (outcome === "failed") {
      return ["Last update: ", h("ps-status-label", { status: "failed" }), " ", time(feed.last_failure_at), feed.last_failure ? ` · ${feed.last_failure}` : ""];
    }
    if (outcome === "succeeded") return ["Last update: ", h("ps-status-label", { status: "succeeded" }), " ", time(feed.last_success_at)];
    return ["Not updated yet."];
  }

  // drawUpdate shows the update queued or running for this feed, as the server last reported it.
  function drawUpdate() {
    const op = data.operation;
    if (!op) return running.replaceChildren();
    const progress = typeof op.progress === "number" ? Math.round(op.progress * 100) : null;
    running.replaceChildren(
      h("ps-status-label", { status: op.state }),
      op.state === "running" ? h("ps-progress", { label: `Update ${data.feed.title}`, value: progress }) : h("span", {}, "An update is waiting to start."),
    );
  }

  function drawSide(feed) {
    const rows = [
      [
        "Original source",
        [
          h("span", {}, feed.provider ? providerLabel(feed.provider) : "Source"),
          h(
            "a",
            { href: feed.url, target: "_blank", rel: "noopener noreferrer" },
            "Visit source",
            visuallyHidden(" (opens in a new tab)"),
            h("span", { "aria-hidden": "true" }, " ↗"),
          ),
          h("span", { class: "ps-podcast-url" }, feed.url),
        ],
      ],
      ["Feed format", FORMATS[feed.format] ?? feed.format],
      feed.rss_url && ["RSS address", rssField(feed.rss_url)],
      ["Schedule", describeSchedule(feed.schedule)],
      feed.next_run && ["Next scheduled update", time(feed.next_run)],
      feed.audiobookshelf && ["Audiobookshelf", `${feed.audiobookshelf.directory} · ${plural(feed.audiobookshelf.linked, "episode")} linked`],
    ].filter(Boolean);
    sideList.replaceChildren(...rows.flatMap(([term, value]) => [h("dt", {}, term), h("dd", {}, value)]));
  }

  function rssField(url) {
    const field = h("input", { type: "text", id: uid("ps-podcast-rss"), readonly: true, value: url, "aria-label": "RSS address" });
    const said = h("span", { class: "ps-podcast-copied" });
    const copy = async () => {
      try {
        await clipboard.writeText(url);
        said.textContent = "Copied.";
        states.announce("RSS address copied.");
      } catch {
        said.textContent = "Copy failed. Select the address to copy it.";
        states.announce("Copy failed. The address is selected; copy it with your keyboard.");
        field.focus();
        field.select?.();
      }
    };
    return [field, h("span", { class: "ps-podcast-copy" }, h("button", { type: "button", onclick: copy }, "Copy"), " ", said)];
  }

  function drawEpisodes() {
    const all = data.episodes;
    if (all.length === 0) {
      tools.hidden = true;
      paging.hidden = true;
      count.textContent = "";
      return showNoEpisodes();
    }
    tools.hidden = false;
    chips.options = statusOptions(all, filters.statuses);
    chips.selected = filters.statuses;
    chipRow.hidden = chips.options.length < 2;
    clear.hidden = !filtering(filters);

    const shown = selectEpisodes(all, filters);
    count.textContent = filtering(filters) ? `${shown.length} of ${plural(all.length, "episode")}` : plural(all.length, "episode");
    if (shown.length === 0) {
      paging.hidden = true;
      // The query and filters stay as they are until the user clears them.
      states.render(stateOf("search", { query: filters.q.trim() }), { host: results, onAction: clearFilters });
      return shown;
    }
    const visible = shown.slice(0, limit);
    table.episodes = visible.map(row);
    if (table.parentNode !== results) results.replaceChildren(table);
    paging.hidden = shown.length <= PAGE_SIZE;
    shownCount.textContent = `Showing ${visible.length} of ${shown.length}.`;
    more.hidden = visible.length >= shown.length;
    more.textContent = `Show ${Math.min(PAGE_SIZE, shown.length - visible.length)} more`;
    return shown;
  }

  function showNoEpisodes() {
    const empty = stateOf("empty", {
      heading: "No episodes yet",
      message: admin
        ? "Podsync has not found any episodes for this feed yet. Its first update may still be running; Update now checks the source again."
        : "This podcast has no episodes yet.",
      action: admin ? "Update now" : undefined,
    });
    states.render(empty, { host: results, onAction: () => updateNow() });
  }

  const row = (episode) => ({
    id: episode.id,
    title: episode.title,
    href: href("episode", { feedId, episodeId: episode.id }),
    published: published(episode) === null ? undefined : episode.pub_date,
    duration: episode.duration > 0 ? episode.duration : null,
    status: episode.status,
    playable: Boolean(episode.downloaded),
  });

  function play(episodeId) {
    const episode = data?.episodes.find((e) => e.id === episodeId);
    if (!episode?.downloaded) return;
    ctx.playback.play({ feedId, episodeId, title: episode.title || episodeId, subtitle: data.feed.title });
  }

  // --- Update now (administrators). ---

  // updateNow asks the server to update the feed now. The server answers 202 and the operation
  // center follows the update to its end; asking again is safe (the server follows an update
  // already under way), so a failed update offers Retry there.
  async function updateNow() {
    updateButton.disabled = true;
    const outcome = await api.request(updatePath, { method: "POST" });
    if (!mounted) return;
    updateButton.disabled = false;
    if (outcome.status === 401) return;
    const state = outcome.status === 0 ? stateOf("failure", { message: "Podsync could not be reached." }) : fromOutcome(outcome);
    if (state?.kind === "progress" && state.operationId) {
      updateResult.replaceChildren();
      ctx.operations.track(state.operationId, `Update ${data?.feed.title ?? feedId}`, { retry: { method: "POST", path: updatePath } });
      if (data) {
        data.operation ??= { id: state.operationId, kind: "feed-update", feed_id: feedId, state: "queued", progress: null };
        drawUpdate();
      }
      load();
    } else if (state) {
      states.render(state, { host: updateResult });
    }
  }

  // --- Filters and paging. ---

  function change(patch) {
    filters = { ...filters, ...patch };
    limit = PAGE_SIZE;
    ctx.replace(writeFilters(filters));
    if (!data || data.episodes.length === 0) return;
    const shown = drawEpisodes();
    // A search state announces itself; otherwise the count is announced once typing pauses,
    // without moving focus.
    clearTimeout(announceTimer);
    if (shown.length > 0) announceTimer = setTimeout(() => states.announce(`${shown.length} of ${plural(data.episodes.length, "episode")} shown.`), announceDelay);
  }

  function clearFilters() {
    search.value = "";
    change({ q: "", statuses: [] });
    search.focus();
  }

  // showMore draws the next page and moves focus to its first episode, so the keyboard carries on
  // where the list grew.
  function showMore() {
    const first = limit;
    limit += PAGE_SIZE;
    const shown = drawEpisodes();
    table.querySelectorAll("tbody th a")[first]?.focus();
    states.announce(`Showing ${Math.min(limit, shown.length)} of ${shown.length} episodes.`);
  }

  // --- Refreshing. ---

  const stopFinish = ctx.operations.onFinish(() => load());
  const onVisible = () => {
    if (visibility.visibilityState === "visible") load();
  };
  visibility?.addEventListener("visibilitychange", onVisible);

  load();

  return {
    title: "Podcast details",
    heading,
    page,
    unmount() {
      mounted = false;
      clearTimeout(announceTimer);
      stopFinish();
      visibility?.removeEventListener("visibilitychange", onVisible);
      if (offline) states.clear("offline");
    },
  };
}
