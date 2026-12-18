// Metadata Review Studio. Each RSS suggestion has its own decision and revision. All displayed
// values are text nodes, including source and RSS descriptions.
import { h } from "./components/base.js";
import { fromOutcome, stateOf } from "./states.js";
import { href } from "./routes.js";

export const REVIEW_PATH = "/api/v1/metadata-review";
const FIELDS = { title: "Title", description: "Description", artwork: "Artwork", author: "Author" };
const fieldName = (field) => FIELDS[field] ?? field;
const feedPath = (id) => `${REVIEW_PATH}/feeds/${encodeURIComponent(id)}`;
const decisionPath = (item) => `${feedPath(item.feed_id)}/episodes/${encodeURIComponent(item.episode_id)}/${encodeURIComponent(item.field)}`;

/** The pending queue contains fields, never only an episode count. */
export const pendingFields = (items) => items.filter((item) => item.status === "pending");

/** @returns {{title: string, heading: Element, page: Element, unmount: Function}} */
export function mountMetadataReview({ api, states, feeds, params = {}, search = "" }) {
  let mounted = true;
  let generation = 0;
  const feedId = params.feedId;
  const episodeId = params.episodeId;
  const selectedField = new URLSearchParams(search).get("field");
  const heading = h("h1", { tabindex: "-1" }, "Metadata Review Studio");
  const notice = h("div", { class: "ps-review-notice", role: "status", "aria-live": "polite" });
  const queueHost = h("div", { class: "ps-review-queue" });
  const detailHost = h("div", { class: "ps-review-detail" });
  const page = h("div", { class: "ps-page ps-review" },
    h("header", {}, h("p", { class: "ps-eyebrow" }, "Studio / Metadata review"), heading,
      h("p", { class: "ps-muted" }, "Compare each source value with the matched RSS value. Decide one field at a time.")),
    notice,
    h("div", { class: "ps-review-layout" }, h("aside", { "aria-label": "Pending review fields" }, h("h2", {}, "Pending queue"), queueHost), h("section", { "aria-label": "Review details" }, detailHost)));

  async function load() {
    const current = ++generation;
    queueHost.replaceChildren();
    detailHost.replaceChildren();
    states.render(stateOf("loading"), { host: detailHost });
    const requests = [api.request(REVIEW_PATH), feeds.load()];
    if (feedId) requests.push(api.request(feedPath(feedId)));
    const answers = await Promise.all(requests);
    if (!mounted || current !== generation) return;
    const bad = answers.find((answer) => !answer.ok);
    if (bad) {
      states.render(fromOutcome(bad) ?? stateOf("failure", { message: "Metadata review could not be loaded.", retryable: true }), { host: detailHost, onAction: load });
      return;
    }
    const [pending, library, feed] = answers;
    drawQueue(pending.body?.reviews ?? [], library.body?.feeds ?? []);
    drawDetail(library.body?.feeds ?? [], feed?.body);
  }

  function drawQueue(items, library) {
    const pending = pendingFields(items);
    if (!pending.length) {
      queueHost.replaceChildren(h("p", { class: "ps-muted" }, "No fields are waiting for a decision."));
      return;
    }
    const titles = new Map(library.map((feed) => [feed.id, feed.title]));
    queueHost.replaceChildren(h("p", { class: "ps-muted" }, `${pending.length} ${pending.length === 1 ? "field" : "fields"} awaiting review`),
      h("ul", {}, pending.map((item) => h("li", {}, h("a", { href: `${href("metadata-review-episode", { feedId: item.feed_id, episodeId: item.episode_id })}?field=${encodeURIComponent(item.field)}` },
        h("strong", {}, titles.get(item.feed_id) ?? item.feed_id), h("span", {}, ` · ${item.episode_id} · ${fieldName(item.field)}`))))));
  }

  function drawDetail(library, feed) {
    if (!feedId) {
      detailHost.replaceChildren(h("h2", {}, "Choose a podcast"), h("p", { class: "ps-muted" }, "Review is off until you enable it for a podcast. Existing RSS metadata keeps applying automatically."),
        h("ul", { class: "ps-review-feeds" }, library.map((item) => h("li", {}, h("a", { href: href("metadata-review-feed", { feedId: item.id }) }, item.title ?? item.id)))));
      return;
    }
    const title = library.find((item) => item.id === feedId)?.title ?? feedId;
    const rows = feed?.reviews ?? [];
    const selected = episodeId ? rows.filter((item) => item.episode_id === episodeId) : rows;
    if (selectedField) selected.sort((a, b) => Number(b.field === selectedField) - Number(a.field === selectedField));
    const mode = feed?.enabled ? "Review is enabled. New RSS values wait for your decision." : "RSS metadata applies automatically. Enable review to hold new suggestions for a decision after the next update.";
    const toggle = h("button", { type: "button", onclick: () => setMode(!feed?.enabled) }, feed?.enabled ? "Turn off review" : "Enable review");
    const breadcrumb = episodeId ? h("a", { href: href("metadata-review-feed", { feedId }) }, `← All reviews for ${title}`) : h("a", { href: href("metadata-review") }, "← All podcasts");
    const intro = h("section", { class: "ps-review-section" }, breadcrumb, h("h2", {}, episodeId ? `Episode ${episodeId}` : title), h("p", { class: "ps-muted" }, mode), toggle,
      feed?.enabled ? h("p", { class: "ps-muted" }, "Set an RSS metadata URL in Feed configuration, then run Update now from the podcast page to collect fresh suggestions.") : null,
      h("a", { href: href("feed-settings", { feedId }) }, "Feed configuration"),
      h("a", { href: href("feed", { feedId }) }, "Open podcast"));
    const list = selected.length ? h("div", { class: "ps-review-fields" }, selected.map((item) => fieldRow(item))) :
      h("p", { class: "ps-muted" }, feed?.enabled ? "No RSS suggestions have been found for this selection." : "Enable review, then update the podcast to collect suggestions.");
    detailHost.replaceChildren(intro, list);
  }

  function fieldRow(item) {
    const controls = ["approved", "rejected", "pending"].map((status) =>
      h("button", { type: "button", disabled: item.status === status, onclick: () => decide(item, status) },
        status === "approved" ? "Approve RSS" : status === "rejected" ? "Keep source" : "Return to pending"));
    return h("section", { class: "ps-review-field", "aria-label": `${item.episode_id} ${fieldName(item.field)}` },
      h("div", { class: "ps-review-field-head" }, h("h3", {}, fieldName(item.field)), h("span", { class: "ps-muted" }, item.status)),
      episodeId ? null : h("a", { href: href("metadata-review-episode", { feedId: item.feed_id, episodeId: item.episode_id }) }, item.episode_id),
      h("div", { class: "ps-review-compare" }, h("div", {}, h("strong", {}, "Source"), h("p", {}, item.source_value || "(empty)")),
        h("div", {}, h("strong", {}, "Matched RSS"), h("p", {}, item.candidate_value))),
      h("div", { class: "ps-review-actions" }, controls));
  }

  async function setMode(enabled) {
    notice.textContent = "Saving review setting…";
    const outcome = await api.request(feedPath(feedId), { method: "PUT", body: { enabled } });
    if (!mounted) return;
    if (!outcome.ok) { states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The setting was not saved.", retryable: true }), { host: notice }); return; }
    notice.textContent = outcome.body?.warning || (enabled ? "Review enabled. Update the podcast to collect suggestions." : "Review turned off. The next update will apply RSS metadata automatically.");
    states.announce(notice.textContent);
    await load();
  }

  async function decide(item, status) {
    notice.textContent = `Saving ${fieldName(item.field).toLowerCase()} decision…`;
    const outcome = await api.request(decisionPath(item), { method: "PUT", body: { status, revision: item.revision } });
    if (!mounted) return;
    if (!outcome.ok) {
      if (outcome.status === 409) {
        await load();
        states.render(stateOf("conflict", { serverRevision: outcome.body?.error?.current_revision ?? "", message: "The proposed value changed during an update. Review the current value before deciding.", actionLabel: "Review current value" }), { host: notice, onAction: load });
      } else {
        states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The decision was not saved.", retryable: true }), { host: notice });
      }
      return;
    }
    notice.textContent = outcome.body?.warning || `${fieldName(item.field)} decision saved and published.`;
    states.announce(notice.textContent);
    await load();
  }

  load();
  return { title: "Metadata Review Studio", heading, page, unmount: () => { mounted = false; generation++; } };
}
