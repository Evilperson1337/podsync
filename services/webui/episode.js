// The Episode details workspace (/app/feeds/:feedId/episodes/:episodeId): one episode's title,
// release facts, show notes and source, Play in the shell's player, the episodes either side of it,
// and, for administrators, what Podsync recorded while processing it.
//
// Data comes from feeds.js (GET /api/v1/library, for the feed's title and artwork) and
// GET /api/v1/feeds/{id}/episodes/{episode}. Administrators also load the Decision Trace
// (GET .../episodes/{episode}/trace) and, for a failed or cleaned episode, can preview a recovery
// (GET .../episodes/{episode}/recovery-preview) and start it (POST /api/feeds/{id}/signature-jobs,
// kind "recover"). Outcomes go through fromOutcome to the shared renderer (docs/ui/states.md); this
// module draws no state itself. The page reloads when an operation this browser follows ends and
// when the tab is shown again; it does not poll. See docs/ui/workspaces.md.
//
// Administrator-only elements: the Diagnostics disclosure (diagnostics()), the Decision trace
// section (trace) and the Recovery section (recovery). Everything else is for every role, so the
// listener version can drop just those.
import { h, uid, visuallyHidden } from "./components/base.js";
import "./components/artwork-card.js";
import "./components/status-label.js";
import { fromOutcome, stateOf } from "./states.js";
import { ADMINISTRATOR, href } from "./routes.js";
import { providerLabel } from "./library.js";

/**
 * @typedef {import("./feeds.js").LibraryFeed} Feed
 * @typedef {{id: string, title: string}} EpisodeRef
 * @typedef {object} Episode as GET /api/v1/feeds/{id}/episodes/{episode} returns it (docs/admin.md)
 * @property {string} id
 * @property {string} title
 * @property {string} pub_date
 * @property {number} duration seconds
 * @property {number} size bytes
 * @property {string} status
 * @property {boolean} downloaded
 * @property {boolean} media_available
 * @property {string} [description]
 * @property {string} [link]
 * @property {string} [access_level]
 * @property {string} [reason_code]
 * @property {EpisodeRef} [newer]
 * @property {EpisodeRef} [older]
 * @property {Record<string, any>} [diagnostics] administrators only
 *
 * @typedef {object} TraceEntry one point of the Decision Trace (docs/admin.md)
 * @property {string} at
 * @property {"run" | "decision" | "review" | "job" | "download" | "hook"} kind
 * @property {string} event
 * @property {string} [reason]
 * @property {string} [detail]
 * @property {string} [source]
 * @property {string} [execution_id]
 * @property {string} [field]
 * @property {string} [actor]
 * @property {string} [job_kind]
 * @property {string} [failure_category]
 * @property {object} [evidence]
 */

// --- The model: pure functions of one loaded episode. ---

/**
 * formatLength is an episode's length in words: "1h 42m", "42 min" or "45 s". null when unknown.
 * @param {number} seconds
 */
export function formatLength(seconds) {
  if (typeof seconds !== "number" || !Number.isFinite(seconds) || seconds <= 0) return null;
  const total = Math.round(seconds);
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  if (hours > 0) return minutes > 0 ? `${hours}h ${minutes}m` : `${hours}h`;
  return minutes > 0 ? `${minutes} min` : `${total} s`;
}

const UNITS = ["bytes", "KB", "MB", "GB", "TB"];

/**
 * formatSize is a file size in decimal units: "52 MB", "1.5 GB". null when unknown.
 * @param {number} bytes
 */
export function formatSize(bytes) {
  if (typeof bytes !== "number" || !Number.isFinite(bytes) || bytes <= 0) return null;
  let value = bytes;
  let unit = 0;
  while (value >= 1000 && unit < UNITS.length - 1) {
    value /= 1000;
    unit += 1;
  }
  return `${unit === 0 ? value : Number(value < 10 ? value.toFixed(1) : value.toFixed(0))} ${UNITS[unit]}`;
}

/**
 * paragraphs splits untrusted text into paragraphs at blank lines. The text stays text: it is
 * never parsed as markup and never turned into links.
 * @param {string} text
 * @returns {string[]}
 */
export function paragraphs(text) {
  return String(text ?? "")
    .replace(/\r\n?/g, "\n")
    .split(/\n[ \t]*\n/)
    .map((part) => part.trim())
    .filter(Boolean);
}

/**
 * sourceLink is the address of the episode's page at its source, when it is an http or https
 * address; anything else (javascript:, data:, a relative path) is not a link.
 * @param {string} [link]
 * @returns {string | null}
 */
export function sourceLink(link) {
  try {
    const url = new URL(String(link ?? ""));
    return url.protocol === "https:" || url.protocol === "http:" ? url.href : null;
  } catch {
    return null;
  }
}

/**
 * unplayable is why the episode cannot be played here, as {reason, detail}, or null when its media
 * is on this server.
 * @param {Episode} episode
 */
export function unplayable(episode) {
  if (episode.media_available) return null;
  if (episode.status === "cleaned") {
    return { reason: "Removed from storage", detail: "Podsync removed this episode's media under the feed's clean-up setting. Its details are kept, but it can no longer be played here." };
  }
  if (episode.downloaded) {
    return { reason: "Media file missing", detail: "The episode is marked as downloaded, but its media file is not in this server's storage, so it cannot be played here." };
  }
  const failed = episode.status === "error" ? " The last attempt to download it failed." : "";
  return { reason: "Not downloaded yet", detail: `Podsync has not downloaded this episode's media, so it cannot be played yet.${failed}` };
}

// Go's zero time is how the server writes an unknown date.
const known = (text) => {
  const at = Date.parse(text ?? "");
  return Number.isNaN(at) || at <= 0 ? null : at;
};

const date = new Intl.DateTimeFormat(undefined, { dateStyle: "medium" });
const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
const clock = new Intl.DateTimeFormat(undefined, { timeStyle: "short" });
const time = (text, format = dateTime) => h("time", { datetime: text }, format.format(new Date(text)));

const FORMATS = { audio: "Audio", video: "Video", custom: "Custom format" };
const ACCESS = { public: "Public", premium: "Premium" };

const RUN_EVENTS = { started: "Run started", succeeded: "Run succeeded", failed: "Run failed" };
const REVIEW_EVENTS = { approved: "approved", rejected: "rejected", pending: "returned to pending" };
const JOB_KINDS = { check: "Signature check", scan: "Signature scan", apply: "Signature rule applied", reprocess: "Reprocess", reprocess_feed: "Podcast reprocess", recover: "Recovery" };
const JOB_STATES = { done: "finished", failed: "failed", canceled: "was canceled" };
const capitalized = (text) => text.charAt(0).toUpperCase() + text.slice(1);

/**
 * traceText puts one Decision Trace entry into words: a title, and the detail under it.
 * Every value from the server is drawn as text.
 * @param {TraceEntry} entry
 * @returns {{title: string, detail: string}}
 */
export function traceText(entry) {
  switch (entry.kind) {
    case "run":
      return { title: RUN_EVENTS[entry.event] ?? `Run ${entry.event}`, detail: entry.detail ?? "" };
    case "decision":
      return {
        title: entry.reason ? capitalized(entry.reason) : entry.event,
        detail: [entry.event, entry.source && `decided by ${entry.source}`, entry.failure_category && `category ${entry.failure_category}`].filter(Boolean).join(" · "),
      };
    case "review": {
      const field = entry.field ?? "value";
      if (entry.event === "proposed") return { title: `New ${field} proposed for review`, detail: entry.detail ?? "" };
      return { title: `${capitalized(field)} ${REVIEW_EVENTS[entry.event] ?? entry.event}`, detail: entry.actor ? `by ${entry.actor}` : "" };
    }
    case "job":
      return { title: `${JOB_KINDS[entry.job_kind] ?? "Job"} ${JOB_STATES[entry.event] ?? entry.event}`, detail: entry.detail ?? "" };
    case "download": {
      const evidence = entry.evidence ?? {};
      const download = evidence.download ?? {};
      const settings = download.settings ?? {};
      const parts = [];
      const downloader = download.downloader ?? {};
      if (downloader.binary || downloader.version) parts.push(`Downloader: ${[downloader.binary, downloader.version].filter(Boolean).join(" ")}`);
      if (downloader.dependencies?.length) parts.push(`Dependencies: ${downloader.dependencies.join(", ")}`);
      if (download.args?.length) parts.push(`Args: ${download.args.join(" ")}`);
      const config = [
        settings.source_url && `source ${settings.source_url}`,
        settings.provider && `provider ${settings.provider}`,
        settings.format && `format ${settings.format}`,
        settings.quality && `quality ${settings.quality}`,
        settings.max_height && `max height ${settings.max_height}`,
        settings.custom_format && `custom format ${settings.custom_format.youtube_dl_format} (${settings.custom_format.extension})`,
        settings.youtube_dl_args?.length && `youtube_dl_args ${settings.youtube_dl_args.join(" ")}`,
        settings.page_size && `page size ${settings.page_size}`,
        settings.playlist_sort && `playlist sort ${settings.playlist_sort}`,
        ...Object.entries(settings.filters ?? {}).filter(([, value]) => value).map(([key, value]) => `filter ${key} ${value}`),
      ].filter(Boolean);
      if (config.length) parts.push(`Settings: ${config.join(" · ")}`);
      if (evidence.error) parts.push(`Error: ${evidence.error}`);
      return { title: (evidence.outcome ?? entry.event) === "failed" ? "Download failed" : "Download succeeded", detail: parts.join(" · ") };
    }
    case "hook": {
      const evidence = entry.evidence ?? {};
      const hook = evidence.hook ?? {};
      const index = typeof hook.index === "number" ? hook.index + 1 : "?";
      const name = hook.name ? ` "${hook.name}"` : "";
      const status = (hook.outcome ?? entry.event) === "failed" ? "failed" : "succeeded";
      const detail = [
        hook.list,
        hook.mode && `${hook.mode} mode`,
        hook.shell && `shell ${hook.shell}`,
        typeof hook.timeout_seconds === "number" && `timeout ${hook.timeout_seconds}s`,
        evidence.error,
      ].filter(Boolean).join(" · ");
      return { title: `Hook ${index}${name} ${status}`, detail };
    }
    default:
      return { title: entry.event, detail: entry.detail ?? "" };
  }
}

const ARTIFACTS = { media: "Media file", feed_xml: "Feed XML", audiobookshelf: "Audiobookshelf link" };
const CHANGES = { write: "written", reuse: "reused; it is already in storage", rebuild: "rebuilt; only this episode's entry changes", link: "linked" };

/**
 * artifactText says what a recovery does to one file.
 * @param {{kind: string, path: string, change: string}} artifact
 */
export function artifactText(artifact) {
  return `${ARTIFACTS[artifact.kind] ?? artifact.kind} ${artifact.path}: ${CHANGES[artifact.change] ?? artifact.change}`;
}

// --- The view. ---

/**
 * mountEpisode draws an episode's page and starts loading it.
 * @param {object} ctx
 * @param {{request: Function}} ctx.api
 * @param {{render: Function, clear: Function, announce: Function}} ctx.states the shared renderer
 * @param {{onFinish: Function, track?: Function}} ctx.operations
 * @param {{load: Function}} ctx.feeds
 * @param {{play: Function, pause: Function, resume: Function, current: object | null, playing: boolean, onChange: Function}} ctx.playback
 * @param {string} ctx.role
 * @param {{feedId: string, episodeId: string}} ctx.params
 * @param {(path: string) => void} ctx.navigate
 * @param {string} ctx.back the podcast's address, with the episode filters it last had
 * @param {string} ctx.library the Library's address, with the filters it last had
 * @param {{visibilityState: string, addEventListener: Function, removeEventListener: Function}} [ctx.visibility]
 * @returns {{title: string, heading: Element, page: Element, unmount: () => void}}
 */
export function mountEpisode(ctx) {
  const { api, states, playback } = ctx;
  const { feedId, episodeId } = ctx.params;
  const admin = ctx.role === ADMINISTRATOR;
  const visibility = ctx.visibility ?? globalThis.document;
  const episodePath = `/api/v1/feeds/${encodeURIComponent(feedId)}/episodes/${encodeURIComponent(episodeId)}`;
  const tracePath = `${episodePath}/trace`;
  const recoveryPath = `${episodePath}/recovery-preview`;
  const jobsPath = `/api/feeds/${encodeURIComponent(feedId)}/signature-jobs`;

  /** @type {{feed: Feed, episode: Episode, at: number} | null} */
  let data = null;
  let generation = 0;
  let mounted = true;
  let offline = false;

  // The header: always there, so the heading can take focus while the page loads.
  const heading = h("h1", { tabindex: "-1" }, "Episode details");
  const art = h("ps-artwork-card");
  const artHost = h("div", { class: "ps-episode-art", hidden: true }, art);
  const eyebrow = h("p", { class: "ps-eyebrow" }, "Episode");
  const meta = h("p", { class: "ps-episode-meta", hidden: true });
  const stale = h("p", { class: "ps-episode-stale", hidden: true });
  const status = h("div", { class: "ps-episode-status" });

  // Listen: Play in the shell's player, or why the episode cannot be played.
  const playButton = h("button", { type: "button", class: "ps-primary", onclick: () => togglePlay() }, "Play");
  const playNote = h("p", { id: uid("ps-episode-play-note"), class: "ps-episode-play-note" });
  playButton.setAttribute("aria-describedby", playNote.id);
  const listenId = uid("ps-episode-listen");
  const listen = h(
    "section",
    { class: "ps-episode-listen", "aria-labelledby": listenId },
    h("h2", { id: listenId, class: "ps-eyebrow" }, "Listen"),
    h("div", { class: "ps-episode-play" }, playButton, playNote),
  );

  // Show notes and the episodes either side.
  const notesId = uid("ps-episode-notes");
  const description = h("div", { class: "ps-episode-description" });
  const notes = h(
    "section",
    { class: "ps-episode-notes", "aria-labelledby": notesId },
    h("p", { class: "ps-eyebrow" }, "The episode / Show notes"),
    h("h2", { id: notesId }, "About this episode"),
    description,
  );
  const neighbours = h("nav", { class: "ps-episode-neighbours", "aria-label": "Other episodes" });

  // Administrators only: the Decision Trace, and recovery for a failed or cleaned episode.
  const traceId = uid("ps-episode-trace");
  const traceHost = h("div", { class: "ps-episode-trace-host" });
  const traceList = h("ol", { class: "ps-episode-trace-list" });
  const traceNote = h("p", { class: "ps-muted", hidden: true }, "Older entries are not shown.");
  const trace = h(
    "section",
    { class: "ps-episode-trace", "aria-labelledby": traceId },
    h("p", { class: "ps-eyebrow" }, "Activity"),
    h("h2", { id: traceId }, "Decision trace"),
    traceHost,
    traceNote,
    traceList,
  );
  const recoveryId = uid("ps-episode-recovery");
  const recoverButton = h("button", { type: "button", onclick: () => previewRecovery() }, "Preview recovery");
  const recoveryHost = h("div", { class: "ps-episode-recovery-host" });
  const recovery = h(
    "section",
    { class: "ps-episode-recovery", "aria-labelledby": recoveryId, hidden: true },
    h("h2", { id: recoveryId }, "Recover this episode"),
    h("p", {}, "Download this episode again from its source with the feed's current settings, without changing any other episode. Nothing changes until you confirm the preview."),
    recoverButton,
    recoveryHost,
  );

  const sideId = uid("ps-episode-side");
  const facts = h("dl", { class: "ps-podcast-facts" });
  const diagnosticsHost = h("div", { class: "ps-episode-diagnostics-host" });
  const side = h(
    "aside",
    { class: "ps-episode-side", "aria-labelledby": sideId },
    h("p", { class: "ps-eyebrow" }, "Episode information"),
    h("h2", { id: sideId }, "Release details"),
    facts,
    diagnosticsHost,
  );
  const body = h("div", { class: "ps-episode-body", hidden: true }, h("div", { class: "ps-episode-main" }, listen, notes, neighbours, admin ? recovery : null, admin ? trace : null), side);

  const page = h(
    "div",
    { class: "ps-page ps-episode" },
    h("a", { class: "ps-episode-back", href: ctx.back }, h("span", { "aria-hidden": "true" }, "← "), "Back to podcast"),
    h("header", { class: "ps-episode-hero" }, artHost, h("div", { class: "ps-episode-intro" }, eyebrow, heading, meta)),
    stale,
    status,
    body,
  );

  // --- Loading and outcomes. ---

  async function load() {
    const mine = ++generation;
    if (!data) states.render(stateOf("loading", { label: "the episode" }), { host: status });
    const [libraryOutcome, episodeOutcome] = await Promise.all([ctx.feeds.load(), api.request(episodePath)]);
    if (!mounted || mine !== generation) return;
    // A 401 has already ended the session, and the shell shows why.
    if (libraryOutcome.status === 401 || episodeOutcome.status === 401) return;

    if (libraryOutcome.status === 0 || episodeOutcome.status === 0) {
      if (!data) return states.render(stateOf("failure", { message: "Podsync could not be reached.", retryable: true }), { host: status, onAction: load });
      // Keep what was loaded, say it is stale, and offer to try again.
      offline = true;
      showStale();
      return states.render(stateOf("offline", { lastConnected: clock.format(data.at) }), { onAction: load });
    }
    const feed = libraryOutcome.ok ? libraryOutcome.body?.feeds?.find((f) => f.id === feedId) : undefined;
    if (libraryOutcome.ok && !feed) return showNotFound(null);
    if (feed && episodeOutcome.status === 404) return showNotFound(feed);
    const state = fromOutcome(libraryOutcome) ?? (episodeOutcome.ok ? null : fromOutcome(episodeOutcome));
    if (state) {
      // What was loaded stays below the failure, labelled stale.
      if (data) showStale();
      return states.render(state, { host: status, onAction: load });
    }

    reconnected();
    data = { feed, episode: episodeOutcome.body, at: Date.now() };
    status.replaceChildren();
    draw();
  }

  // showNotFound explains an address that names no feed (feed is null) or no episode of the feed.
  function showNotFound(feed) {
    reconnected();
    data = null;
    artHost.hidden = true;
    meta.hidden = true;
    body.hidden = true;
    eyebrow.textContent = feed ? `${feed.title} / Episode` : "Episode";
    heading.textContent = feed ? "Episode not found" : "Podcast not found";
    const missing = feed
      ? stateOf("empty", {
          heading: "There is no episode at this address",
          message: `${feed.title} has no episode with the ID “${episodeId}”. It may have been removed, or the address may be mistyped.`,
          action: "Go to the podcast",
        })
      : stateOf("empty", {
          heading: "There is no feed at this address",
          message: `Podsync has no feed with the ID “${feedId}”. It may have been removed, or the address may be mistyped.`,
          action: "Go to the Library",
        });
    states.render(missing, { host: status, onAction: () => ctx.navigate(feed ? ctx.back : ctx.library) });
  }

  function showStale() {
    stale.hidden = false;
    stale.textContent = `Showing this episode as of ${clock.format(data.at)}. It may be out of date.`;
  }

  function reconnected() {
    stale.hidden = true;
    if (offline) states.clear("offline");
    offline = false;
  }

  // --- Drawing loaded data. ---

  function draw() {
    const { feed, episode } = data;
    heading.textContent = episode.title || episode.id;
    eyebrow.textContent = `${feed.title} / Episode`;
    art.src = feed.artwork_url ?? "";
    art.heading = feed.title;
    artHost.hidden = false;
    meta.hidden = false;
    body.hidden = false;

    const published = known(episode.pub_date);
    meta.replaceChildren(
      ...[published && time(episode.pub_date, date), formatLength(episode.duration), h("ps-status-label", { status: episode.status })]
        .filter(Boolean)
        .flatMap((part, i) => (i === 0 ? [part] : [" · ", part])),
    );

    const parts = paragraphs(episode.description);
    description.replaceChildren(...(parts.length > 0 ? parts.map((text) => h("p", {}, text)) : [h("p", { class: "ps-muted" }, "This episode has no show notes.")]));

    neighbours.replaceChildren(
      ...[
        episode.newer && neighbour(episode.newer, "Newer episode", "← ", "", "ps-episode-newer"),
        episode.older && neighbour(episode.older, "Older episode", "", " →", "ps-episode-older"),
      ].filter(Boolean),
    );
    neighbours.hidden = !episode.newer && !episode.older;

    drawFacts(feed, episode);
    drawPlay();
    diagnosticsHost.replaceChildren(...(admin && episode.diagnostics ? [diagnostics(episode)] : []));
    if (admin) {
      recovery.hidden = episode.status !== "error" && episode.status !== "cleaned";
      if (recovery.hidden) recoveryHost.replaceChildren();
      loadTrace();
    }
  }

  // --- Administrators: the Decision Trace and recovery. ---

  async function loadTrace() {
    const mine = generation;
    if (!traceList.children.length) states.render(stateOf("loading", { label: "the decision trace" }), { host: traceHost });
    const outcome = await api.request(tracePath);
    if (!mounted || mine !== generation || outcome.status === 401) return;
    let state = fromOutcome(outcome, { items: (body) => body?.entries ?? null });
    if (state?.kind === "empty") {
      state = stateOf("empty", { heading: "No history for this episode", message: "Podsync records each update and job that decides something about this episode. History is kept for the retention period, 90 days by default." });
    }
    traceNote.hidden = !(outcome.ok && outcome.body?.truncated);
    if (state) {
      traceList.replaceChildren();
      return states.render(state, { host: traceHost, onAction: loadTrace });
    }
    traceHost.replaceChildren();
    traceList.replaceChildren(
      ...outcome.body.entries.map((entry) => {
        const { title, detail } = traceText(entry);
        return h(
          "li",
          { class: `ps-episode-trace-${entry.kind}` },
          time(entry.at),
          h(
            "div",
            { class: "ps-episode-trace-body" },
            h("span", { class: "ps-episode-trace-title" }, title),
            entry.execution_id ? h("span", { class: "ps-episode-trace-execution" }, `Execution ${entry.execution_id}`) : null,
            detail ? h("span", { class: "ps-episode-trace-detail" }, detail) : null,
          ),
        );
      }),
    );
  }

  async function previewRecovery() {
    recoverButton.disabled = true;
    const outcome = await api.request(recoveryPath);
    if (!mounted) return;
    recoverButton.disabled = false;
    if (outcome.status === 401) return;
    if (!outcome.ok) return states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The recovery preview could not be loaded." }), { host: recoveryHost, onAction: previewRecovery });
    const plan = outcome.body;
    const row = (label, now, after) => h("tr", {}, h("th", { scope: "row" }, label), h("td", {}, now), h("td", {}, after));
    const apply = h("button", { type: "button", class: "ps-primary", onclick: () => startRecovery(plan, apply) }, "Recover episode");
    recoveryHost.replaceChildren(
      h(
        "section",
        { class: "ps-episode-recovery-preview", "aria-label": "Recovery preview" },
        h("h3", {}, "Recovery preview"),
        h(
          "table",
          {},
          h("caption", {}, `What changes for ${plan.title || plan.episode_id}`),
          h("thead", {}, h("tr", {}, h("td", {}), h("th", { scope: "col" }, "Now"), h("th", { scope: "col" }, "After recovery"))),
          h(
            "tbody",
            {},
            row("State", h("ps-status-label", { status: plan.current.status }), h("ps-status-label", { status: plan.recovered.status })),
            row("Reason", plan.current.reason || plan.current.reason_code || "None", plan.recovered.reason || plan.recovered.reason_code || "None"),
            row("Last error", plan.current.last_error || "None", plan.recovered.last_error || "None"),
            row("Attempts", String(plan.current.retry_count), String(plan.recovered.retry_count)),
          ),
        ),
        h("p", {}, "Files:"),
        h("ul", {}, (plan.artifacts ?? []).map((artifact) => h("li", {}, artifactText(artifact)))),
        h("p", { class: "ps-muted" }, plan.warning ?? ""),
        h("div", { class: "ps-podcast-actions" }, apply, h("button", { type: "button", onclick: () => recoveryHost.replaceChildren() }, "Cancel")),
      ),
    );
  }

  async function startRecovery(plan, button) {
    button.disabled = true;
    const outcome = await api.request(jobsPath, { method: "POST", body: { kind: "recover", episode_id: episodeId, preview_token: plan.token } });
    if (!mounted) return;
    button.disabled = false;
    if (outcome.status === 401) return;
    if (outcome.status === 409) {
      const said = "This episode changed since the preview. Nothing was changed; preview the recovery again.";
      recoveryHost.replaceChildren(h("p", { role: "status" }, said));
      return states.announce(said);
    }
    if (!outcome.ok) return states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The recovery could not be started." }), { host: recoveryHost, onAction: previewRecovery });
    const title = plan.title || plan.episode_id;
    recoveryHost.replaceChildren(h("p", { role: "status" }, `Recovery of ${title} has started.`));
    states.announce(`Recovery of ${title} has started.`);
    if (outcome.body?.operation_id) ctx.operations.track(outcome.body.operation_id, `Recover ${title}`);
  }

  function neighbour(ref, label, before, after, side) {
    return h(
      "a",
      { class: `ps-button-link ${side}`, href: href("episode", { feedId, episodeId: ref.id }) },
      h("span", { class: "ps-episode-neighbour-label" }, label),
      h(
        "span",
        { class: "ps-episode-neighbour-title" },
        before && h("span", { "aria-hidden": "true" }, before),
        ref.title || ref.id,
        after && h("span", { "aria-hidden": "true" }, after),
      ),
    );
  }

  function drawFacts(feed, episode) {
    const link = sourceLink(episode.link);
    const why = unplayable(episode);
    const rows = [
      known(episode.pub_date) && ["Published", time(episode.pub_date)],
      ["Length", formatLength(episode.duration) ?? "Not known"],
      [
        "Media",
        [
          h("span", {}, [FORMATS[feed.format] ?? feed.format, formatSize(episode.size)].filter(Boolean).join(" · ")),
          h("span", { class: "ps-podcast-url" }, why ? why.reason : "Stored on this server"),
        ],
      ],
      episode.access_level && ["Access", ACCESS[episode.access_level] ?? episode.access_level],
      [
        "Original source",
        [
          h("span", {}, feed.provider ? providerLabel(feed.provider) : "Source"),
          link
            ? h(
                "a",
                { href: link, target: "_blank", rel: "noopener noreferrer" },
                "Visit episode source",
                visuallyHidden(" (opens in a new tab)"),
                h("span", { "aria-hidden": "true" }, " ↗"),
              )
            : h("span", { class: "ps-podcast-url" }, "No source address recorded."),
        ],
      ],
    ].filter(Boolean);
    facts.replaceChildren(...rows.flatMap(([term, value]) => [h("dt", {}, term), h("dd", {}, value)]));
  }

  // diagnostics is the administrators' view of what Podsync recorded while processing the episode.
  // It is open when the episode failed, since that is when it is wanted.
  function diagnostics(episode) {
    const d = episode.diagnostics;
    const rows = [
      ["State", [h("ps-status-label", { status: episode.status }), " ", h("code", {}, episode.status)]],
      d.last_error && ["Failure", [h("span", {}, d.last_error), d.last_error_at && h("span", { class: "ps-podcast-url" }, "At ", time(d.last_error_at))]],
      d.retry_count > 0 && ["Attempts", `Retried ${d.retry_count} ${d.retry_count === 1 ? "time" : "times"}`],
      d.failure_category && ["Failure category", d.failure_category],
      episode.reason_code && ["Reason code", h("code", {}, episode.reason_code)],
      d.reason && ["Reason", d.reason],
      d.decision_source && ["Decided by", d.decision_source],
      ...Object.entries(d.details ?? {}).map(([key, value]) => [`Detail: ${key}`, value]),
      ["Media file", [h("code", {}, d.file), h("span", { class: "ps-podcast-url" }, episode.media_available ? "On this server's storage" : "Not in this server's storage")]],
      d.audiobookshelf && ["Audiobookshelf link", h("code", {}, d.audiobookshelf)],
      d.processed_at && ["Last processed", time(d.processed_at)],
      d.metadata_source && ["Metadata from", d.metadata_source],
      ["Episode ID", h("code", {}, episode.id)],
    ].filter(Boolean);
    return h(
      "details",
      { class: "ps-episode-diagnostics", open: episode.status === "error" },
      h("summary", {}, "Diagnostics"),
      h("dl", { class: "ps-podcast-facts" }, rows.flatMap(([term, value]) => [h("dt", {}, term), h("dd", {}, value)])),
    );
  }

  // --- Play, following the shell's player. ---

  const isCurrent = () => playback.current?.feedId === feedId && playback.current?.episodeId === episodeId;

  // drawPlay names the button for what it will do: Play, Pause or Resume this episode in the player.
  function drawPlay() {
    if (!data) return;
    const why = unplayable(data.episode);
    playButton.disabled = Boolean(why);
    if (why) {
      playButton.textContent = "Play";
      playNote.replaceChildren(h("strong", {}, `${why.reason}. `), why.detail);
    } else if (isCurrent()) {
      playButton.textContent = playback.playing ? "Pause" : "Resume";
      playNote.textContent = playback.playing ? "Playing in the player." : "Paused in the player.";
    } else {
      playButton.textContent = "Play";
      playNote.textContent = "Plays in the player, which keeps playing while you move around Podsync.";
    }
  }

  function togglePlay() {
    if (!data || unplayable(data.episode)) return;
    const title = data.episode.title || episodeId;
    if (isCurrent() && playback.playing) {
      playback.pause();
      states.announce(`Paused ${title}.`);
    } else if (isCurrent()) {
      playback.resume();
      states.announce(`Playing ${title}.`);
    } else {
      playback.play({ feedId, episodeId, title, subtitle: data.feed.title });
      states.announce(`Playing ${title}.`);
    }
  }

  // --- Refreshing. ---

  const stopPlayback = playback.onChange(drawPlay);
  const stopFinish = ctx.operations.onFinish(() => load());
  const onVisible = () => {
    if (visibility.visibilityState === "visible") load();
  };
  visibility?.addEventListener("visibilitychange", onVisible);

  load();

  return {
    title: "Episode details",
    heading,
    page,
    unmount() {
      mounted = false;
      stopPlayback();
      stopFinish();
      visibility?.removeEventListener("visibilitychange", onVisible);
      if (offline) states.clear("offline");
    },
  };
}
