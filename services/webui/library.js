// The Library workspace (/app/): what is on the air, what needs attention, what is being updated,
// and the collection of feeds as artwork cards with search, filters and sort.
//
// Data comes from feeds.js (GET /api/v1/library) and GET /api/v1/operations. Outcomes go through
// fromOutcome to the shared renderer (docs/ui/states.md); this module draws no state itself. The
// search text, filters and sort live in the address (?q=&source=&category=&sort=), so Back,
// Forward and reload keep them. The Library reloads when an operation this browser follows ends
// and when the tab is shown again; it does not poll. See docs/ui/workspaces.md.
import { h, uid, visuallyHidden } from "./components/base.js";
import "./components/artwork-card.js";
import "./components/filter-chips.js";
import "./components/status-label.js";
import "./components/progress.js";
import { fromOutcome, stateOf } from "./states.js";
import { ADMINISTRATOR, href } from "./routes.js";

// --- The model: pure functions of the loaded data and the filters. ---

export const SORTS = [
  { id: "title", label: "Title A–Z" },
  { id: "title-desc", label: "Title Z–A" },
  { id: "author", label: "Author" },
];
const DEFAULT_SORT = "title";

const PROVIDERS = { youtube: "YouTube", vimeo: "Vimeo", soundcloud: "SoundCloud", twitch: "Twitch", rumble: "Rumble" };
export const providerLabel = (id) => PROVIDERS[id] ?? id;

/**
 * @typedef {{q: string, sources: string[], categories: string[], sort: string}} Filters
 * @typedef {import("./feeds.js").LibraryFeed} LibraryFeed
 * @typedef {{id: string, kind: string, label: string, feed_id?: string, state: string, progress: number | null}} Operation
 */

/**
 * readFilters reads the filters from a query string. Unknown sorts read as the default.
 * @param {string} search
 * @returns {Filters}
 */
export function readFilters(search) {
  const params = new URLSearchParams(search);
  const sort = params.get("sort");
  const list = (name) => [...new Set(params.getAll(name).filter(Boolean))];
  return {
    q: params.get("q") ?? "",
    sources: list("source"),
    categories: list("category"),
    sort: SORTS.some((s) => s.id === sort) ? sort : DEFAULT_SORT,
  };
}

/**
 * writeFilters is the query string for filters ("" for none), the inverse of readFilters.
 * @param {Filters} filters
 */
export function writeFilters({ q, sources, categories, sort }) {
  const params = new URLSearchParams();
  if (q) params.set("q", q);
  for (const source of sources) params.append("source", source);
  for (const category of categories) params.append("category", category);
  if (sort !== DEFAULT_SORT) params.set("sort", sort);
  const text = params.toString();
  return text ? `?${text}` : "";
}

/** filtering reports whether filters narrow the list (sort does not). */
export const filtering = ({ q, sources, categories }) => q.trim() !== "" || sources.length > 0 || categories.length > 0;

const collator = new Intl.Collator(undefined, { sensitivity: "base", numeric: true });
const byTitle = (a, b) => collator.compare(a.title, b.title) || collator.compare(a.id, b.id);
const ORDERS = {
  title: byTitle,
  "title-desc": (a, b) => byTitle(b, a),
  // Feeds with no author go last.
  author: (a, b) => (!a.author - !b.author) || collator.compare(a.author ?? "", b.author ?? "") || byTitle(a, b),
};

/**
 * selectFeeds is the feeds the filters let through, in the chosen order. The search matches the
 * title, author, ID or source address; sources and categories each match any selected value.
 * @param {LibraryFeed[]} feeds
 * @param {Filters} filters
 */
export function selectFeeds(feeds, { q, sources, categories, sort }) {
  const needle = q.trim().toLocaleLowerCase();
  return feeds
    .filter(
      (feed) =>
        (sources.length === 0 || sources.includes(feed.provider ?? "")) &&
        (categories.length === 0 || categories.includes(feed.category ?? "")) &&
        (!needle || [feed.title, feed.author, feed.id, feed.url].some((text) => (text ?? "").toLocaleLowerCase().includes(needle))),
    )
    .sort(ORDERS[sort] ?? byTitle);
}

const when = (text) => {
  const at = Date.parse(text ?? "");
  return Number.isNaN(at) ? null : at;
};

/**
 * lastResult is how a feed's last update went: "failed" when its newest result is a failure,
 * "succeeded" when it is a success, "new" when it has never been updated.
 * @param {LibraryFeed} feed
 */
export function lastResult(feed) {
  const success = when(feed.last_success_at);
  const failure = when(feed.last_failure_at);
  if (failure !== null && (success === null || failure > success)) return "failed";
  return success === null ? "new" : "succeeded";
}

/** needsAttention is the feeds whose last update failed. */
export const needsAttention = (feeds) => feeds.filter((feed) => lastResult(feed) === "failed").sort(byTitle);

/** lifecycleWords lists the independent lifecycle flags a feed currently has. */
export function lifecycleWords(feed) {
  const words = [];
  if (feed.paused) words.push("Paused");
  if (feed.archived) words.push("Archived");
  if (feed.unpublished) words.push("Unpublished");
  if (feed.retired) words.push("Retired");
  return words;
}

const ACTIVE = new Set(["queued", "running"]);

/**
 * inProduction pairs each queued or running feed update with its feed, running first.
 * @param {LibraryFeed[]} feeds
 * @param {Operation[]} operations
 * @returns {{feed: LibraryFeed, operation: Operation}[]}
 */
export function inProduction(feeds, operations) {
  const byId = new Map(feeds.map((feed) => [feed.id, feed]));
  return operations
    .filter((op) => op.kind === "feed-update" && ACTIVE.has(op.state) && byId.has(op.feed_id))
    .map((operation) => ({ feed: byId.get(operation.feed_id), operation }))
    .sort((a, b) => (a.operation.state === "running" ? 0 : 1) - (b.operation.state === "running" ? 0 : 1) || byTitle(a.feed, b.feed));
}

// options lists the distinct values of a field as chip options, with any selected value the data
// no longer has, so a filter in the address is always visible and can be turned off.
function options(feeds, field, selected, label = (v) => v) {
  const values = new Set([...feeds.map((feed) => feed[field]).filter(Boolean), ...selected]);
  return [...values].map((id) => ({ id, label: label(id) })).sort((a, b) => collator.compare(a.label, b.label));
}

const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
const clock = new Intl.DateTimeFormat(undefined, { timeStyle: "short" });
const time = (text) => h("time", { datetime: text }, dateTime.format(new Date(text)));

// --- The view. ---

/**
 * mountLibrary draws the Library and starts loading it.
 * @param {object} ctx
 * @param {{request: Function}} ctx.api
 * @param {{render: Function, clear: Function, announce: Function}} ctx.states the shared renderer
 * @param {{onFinish: Function}} ctx.operations
 * @param {{load: Function}} ctx.feeds
 * @param {string} ctx.role
 * @param {string} ctx.search the query string the Library was opened with
 * @param {(search: string) => void} ctx.replace keeps the filters in the address
 * @param {(path: string) => void} ctx.navigate
 * @param {{visibilityState: string, addEventListener: Function, removeEventListener: Function}} [ctx.visibility]
 * @param {number} [ctx.announceDelay] milliseconds of quiet before the result count is announced
 * @returns {{title: string, heading: Element, page: Element, unmount: () => void}}
 */
export function mountLibrary(ctx) {
  const { api, states, role } = ctx;
  const visibility = ctx.visibility ?? globalThis.document;
  const announceDelay = ctx.announceDelay ?? 400;

  let filters = readFilters(ctx.search);
  /** @type {{feeds: LibraryFeed[], operations: Operation[] | null, at: number} | null} */
  let data = null;
  let generation = 0;
  let mounted = true;
  let offline = false;
  let announceTimer = null;

  const heading = h("h1", { tabindex: "-1" }, "On the air.");
  const summary = h("p", { class: "ps-library-summary" });
  const stale = h("p", { class: "ps-library-stale", hidden: true });
  const status = h("div", { class: "ps-library-status" });

  const attentionList = h("ul", { class: "ps-library-list" });
  const attention = section("Needs attention", attentionList);
  const productionHost = h("div");
  const production = section("In production", productionHost);

  const search = h("input", { type: "search", id: uid("ps-library-q"), autocomplete: "off", placeholder: "Search titles, authors or addresses…", value: filters.q });
  const sort = h(
    "select",
    { id: uid("ps-library-sort") },
    SORTS.map((s) => h("option", { value: s.id, selected: s.id === filters.sort }, s.label)),
  );
  sort.value = filters.sort;
  const clear = h("button", { type: "button", hidden: !filtering(filters), onclick: () => clearFilters() }, "Clear filters");
  const sources = h("ps-filter-chips", { label: "Source" });
  const categories = h("ps-filter-chips", { label: "Category" });
  const count = h("p", { class: "ps-library-count" });
  const grid = h("div", { class: "ps-library-results" });

  search.addEventListener("input", () => change({ q: search.value }));
  sort.addEventListener("change", () => change({ sort: sort.value }));
  sources.addEventListener("ps-filter-change", (event) => change({ sources: event.detail.selected }));
  categories.addEventListener("ps-filter-change", (event) => change({ categories: event.detail.selected }));

  const collection = section(
    "The collection",
    h(
      "div",
      { class: "ps-library-tools" },
      h("div", { class: "ps-library-search" }, h("label", { for: search.id }, visuallyHidden("Search feeds")), search),
      h("div", { class: "ps-library-sort" }, h("label", { for: sort.id }, "Sort"), sort),
      clear,
    ),
    h("div", { class: "ps-library-filters" }, filterRow("Source", sources), filterRow("Category", categories)),
    count,
    grid,
  );
  const content = h("div", { class: "ps-library-content", hidden: true }, attention, production, collection);

  const page = h(
    "div",
    { class: "ps-page ps-library" },
    h("header", { class: "ps-library-head" }, h("p", { class: "ps-eyebrow" }, "Library"), heading, h("p", { class: "ps-muted" }, "Your sources, translated into podcasts."), summary, stale),
    status,
    content,
  );

  // filterRow shows a chip group with a visible caption; the group's own label names it for
  // assistive technology, so the caption is hidden from it.
  function filterRow(caption, chips) {
    return h("div", { class: "ps-library-filter" }, h("span", { "aria-hidden": "true" }, caption), chips);
  }

  function section(title, ...children) {
    const id = uid("ps-library-section");
    return h("section", { class: "ps-library-section", "aria-labelledby": id }, h("h2", { id }, title), ...children);
  }

  // --- Loading and outcomes. ---

  async function load() {
    const mine = ++generation;
    if (!data) states.render(stateOf("loading", { label: "the library" }), { host: status });
    const [outcome, opsOutcome] = await Promise.all([ctx.feeds.load(), api.request("/api/v1/operations")]);
    if (!mounted || mine !== generation) return;
    // A 401 has already ended the session, and the shell shows why.
    if (outcome.status === 401 || opsOutcome.status === 401) return;

    if (outcome.status === 0) {
      if (!data) return states.render(stateOf("failure", { message: "Podsync could not be reached.", retryable: true }), { host: status, onAction: load });
      // Keep what was loaded, say it is stale, and offer to try again.
      offline = true;
      showStale();
      return states.render(stateOf("offline", { lastConnected: clock.format(data.at) }), { onAction: load });
    }
    const state = fromOutcome(outcome, { items: (body) => body?.feeds ?? [] });
    if (state?.kind === "empty") return showEmpty();
    if (state) {
      // What was loaded stays below the failure, labelled stale.
      if (data) showStale();
      return states.render(state, { host: status, onAction: load });
    }

    reconnected();
    data = { feeds: outcome.body.feeds, operations: opsOutcome.ok ? (opsOutcome.body?.operations ?? []) : null, at: Date.now() };
    status.replaceChildren();
    content.hidden = false;
    draw(opsOutcome);
  }

  function showEmpty() {
    reconnected();
    data = null;
    content.hidden = true;
    summary.textContent = "No feeds in the collection yet.";
    const admin = role === ADMINISTRATOR;
    const empty = stateOf("empty", {
      heading: "No feeds yet",
      message: admin ? "Add a YouTube, Vimeo, SoundCloud, Twitch or Rumble address and Podsync turns it into a podcast." : "An administrator has not added any feeds yet.",
      action: admin ? "Add feed" : undefined,
    });
    states.render(empty, { host: status, onAction: () => ctx.navigate(href("add-feed")) });
  }

  function showStale() {
    stale.hidden = false;
    stale.textContent = `Showing the library as of ${clock.format(data.at)}. It may be out of date.`;
  }

  function reconnected() {
    stale.hidden = true;
    if (offline) states.clear("offline");
    offline = false;
  }

  // --- Drawing loaded data. ---

  function draw(opsOutcome) {
    const { feeds, operations } = data;
    const active = operations ? inProduction(feeds, operations) : [];
    const running = new Map(active.map(({ feed, operation }) => [feed.id, operation.state]));

    const parts = [`${plural(feeds.length, "feed")} in the collection`];
    if (operations) parts.push(active.length === 0 ? "no updates running" : `${plural(active.length, "update")} running`);
    summary.textContent = parts.join(" · ") + ".";

    const failing = needsAttention(feeds);
    attention.hidden = failing.length === 0;
    attentionList.replaceChildren(...failing.map(attentionItem));

    if (!operations) {
      production.hidden = false;
      const state = opsOutcome.status === 0 ? stateOf("failure", { message: "Podsync could not be reached.", retryable: true }) : fromOutcome(opsOutcome);
      states.render(state ?? stateOf("failure", { message: "Something went wrong." }), { host: productionHost, onAction: load });
    } else {
      production.hidden = active.length === 0;
      productionHost.replaceChildren(h("ul", { class: "ps-library-list" }, active.map(productionItem)));
    }

    drawCollection(running);
  }

  function drawCollection(running = currentRunning()) {
    const { feeds } = data;
    sources.options = options(feeds, "provider", filters.sources, providerLabel);
    sources.selected = filters.sources;
    sources.parentElement.hidden = sources.options.length < 2;
    categories.options = options(feeds, "category", filters.categories);
    categories.selected = filters.categories;
    categories.parentElement.hidden = categories.options.length < 2;
    clear.hidden = !filtering(filters);

    const shown = selectFeeds(feeds, filters);
    count.textContent = `${shown.length} of ${plural(feeds.length, "feed")}`;
    if (shown.length === 0) {
      // The query and filters stay as they are until the user clears them.
      states.render(stateOf("search", { query: filters.q.trim() }), { host: grid, onAction: clearFilters });
      return 0;
    }
    grid.replaceChildren(h("ul", { class: "ps-library-grid" }, shown.map((feed) => card(feed, running.get(feed.id)))));
    return shown.length;
  }

  function currentRunning() {
    return new Map((data.operations ? inProduction(data.feeds, data.operations) : []).map(({ feed, operation }) => [feed.id, operation.state]));
  }

  const feedLink = (feed, attrs = {}) => h("a", { href: href("feed", { feedId: feed.id }), ...attrs }, feed.title);

  function card(feed, updating) {
    const total = Object.values(feed.episodes ?? {}).reduce((sum, n) => sum + n, 0);
    const failed = feed.episodes?.error ?? 0;
    const result = lastResult(feed);
    const facts = [feed.category, feed.format === "video" ? "Video" : "Audio", feed.provider && providerLabel(feed.provider)].filter(Boolean).join(" · ");
    return h(
      "li",
      { class: "ps-library-card", "data-feed-id": feed.id },
      h(
        "a",
        { class: "ps-library-cover", href: href("feed", { feedId: feed.id }) },
        h("ps-artwork-card", { src: feed.artwork_url ?? "", heading: feed.title, subtitle: feed.author ?? "" }),
      ),
      h("p", { class: "ps-muted" }, facts),
      h("p", { class: "ps-library-state" }, h("ps-status-label", { status: updating ?? result }), " ", plural(total, "episode") + (failed ? ` · ${failed} failed` : "")),
      lifecycleWords(feed).length ? h("p", { class: "ps-library-lifecycle" }, lifecycleWords(feed).join(" · ")) : null,
      h("p", { class: "ps-muted" }, updated(feed, result)),
    );
  }

  function updated(feed, result) {
    if (result === "failed") return ["Last update failed ", time(feed.last_failure_at)];
    if (result === "succeeded") return ["Updated ", time(feed.last_success_at)];
    return "Not updated yet";
  }

  function attentionItem(feed) {
    return h(
      "li",
      { class: "ps-library-row" },
      h("ps-status-label", { status: "failed" }),
      h("div", {}, feedLink(feed), h("p", { class: "ps-muted" }, feed.last_failure || "The last update failed.", " · ", time(feed.last_failure_at))),
    );
  }

  function productionItem({ feed, operation }) {
    const progress = typeof operation.progress === "number" ? Math.round(operation.progress * 100) : null;
    return h(
      "li",
      { class: "ps-library-row" },
      h("ps-status-label", { status: operation.state }),
      h("div", {}, feedLink(feed), operation.state === "running" && h("ps-progress", { label: `Update ${feed.title}`, value: progress })),
    );
  }

  // --- Filters. ---

  function change(patch) {
    filters = { ...filters, ...patch };
    ctx.replace(writeFilters(filters));
    if (!data) return;
    const shown = drawCollection();
    // A search state announces itself; otherwise the count is announced once typing pauses,
    // without moving focus.
    clearTimeout(announceTimer);
    if (shown > 0) announceTimer = setTimeout(() => states.announce(`${shown} of ${plural(data.feeds.length, "feed")} shown.`), announceDelay);
  }

  function clearFilters() {
    search.value = "";
    change({ q: "", sources: [], categories: [] });
    search.focus();
  }

  // --- Refreshing. ---

  const stopFinish = ctx.operations.onFinish(() => load());
  const onVisible = () => {
    if (visibility.visibilityState === "visible") load();
  };
  visibility?.addEventListener("visibilitychange", onVisible);

  load();

  return {
    title: "Library",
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
