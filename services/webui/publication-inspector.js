import { h } from "./components/base.js";
import { href } from "./routes.js";
import { fromOutcome, stateOf } from "./states.js";

const STATES = { published: "Confirmed published", failed: "Failed publication", staged: "Outcome unknown" };
export const revisionLabel = (revision) => `#${revision.id} · ${STATES[revision.state] ?? revision.state} · ${new Date(revision.created_at).toLocaleString()}`;

export function mountPublicationInspector({ api, states, feeds, params = {}, kind = "rss", search = "", replace }) {
  const feedId = params.feedId ?? "";
  const chosen = Boolean(feedId) || kind === "opml";
  const query = new URLSearchParams(search);
  let before = query.get("before") || "";
  let after = query.get("after") || "";
  let selectionSpecified = query.has("before") || query.has("after");
  let mounted = true;
  let generation = 0;
  // rebuildToken is the plain confirmation token of the revisions on screen (pkg/safeguard).
  let rebuildToken = "";
  let comparisonGeneration = 0;
  let toolsDrawn = false;
  const heading = h("h1", { tabindex: "-1" }, "Publication Inspector");
  const message = h("div", { role: "status", "aria-live": "polite" });
  const controls = h("div", { class: "ps-publication-controls" });
  const content = h("div", { class: "ps-publication-content" });
  const tools = h("div", {});
  const page = h("div", { class: "ps-page ps-publication" }, heading,
    h("p", { class: "ps-muted" }, "Inspect retained publication bytes. Only confirmed published revisions have a successful storage result; an interrupted publication has an unknown outcome."), message, controls, content, tools);

  function failure(outcome, host, retry) {
    return states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The publication request could not be completed." }), { host, onAction: retry });
  }

  async function compare() {
    const mine = ++comparisonGeneration;
    selectionSpecified = true;
    const next = new URLSearchParams();
    if (before) next.set("before", before);
    if (after) next.set("after", after);
    replace?.(next.size ? `?${next}` : "");
    if (!after) return;
    const path = before ? `/api/v1/publications/compare?before=${encodeURIComponent(before)}&after=${encodeURIComponent(after)}` : `/api/v1/publications/${encodeURIComponent(after)}`;
    const outcome = await api.request(path);
    if (!mounted || mine !== comparisonGeneration) return;
    if (!outcome.ok) return failure(outcome, content, compare);
    if (!before) {
      const revision = outcome.body;
      content.replaceChildren(h("h2", {}, revisionLabel(revision)), h("p", {}, `SHA-256: ${revision.sha256}`), h("pre", {}, revision.content));
      return;
    }
    const result = outcome.body;
    const xml = (label, text) => h("section", {}, h("h3", {}, label), h("pre", {}, text || "(empty)"));
    content.replaceChildren(h("h2", {}, result.changed ? "Publication bytes changed" : "Publication bytes are identical"),
      h("p", { class: "ps-muted" }, "The comparison trims identical leading and trailing lines. Unchanged lines between separate edits may still appear in the changed region."),
      h("div", { class: "ps-publication-compare" }, xml(`Before: ${revisionLabel(result.before)}`, result.removed), xml(`After: ${revisionLabel(result.after)}`, result.added)),
      h("details", {}, h("summary", {}, "Full revision XML and checksums"), h("p", {}, `Before SHA-256: ${result.before.sha256}`), xml("Before XML", result.before.content), h("p", {}, `After SHA-256: ${result.after.sha256}`), xml("After XML", result.after.content)));
  }

  function drawRevisions(revisions) {
    if (!revisions.some((revision) => String(revision.id) === after)) after = String(revisions[0]?.id ?? "");
    if ((!selectionSpecified || before) && !revisions.some((revision) => String(revision.id) === before)) before = String(revisions[1]?.id ?? "");
    const select = (label, current, changed) => h("label", {}, label, h("select", { "aria-label": label, onchange: (event) => { changed(event.target.value); compare(); } },
      label === "Before revision" ? h("option", { value: "", selected: current === "" }, "View one revision") : null,
      revisions.map((revision) => h("option", { value: revision.id, selected: String(revision.id) === current }, revisionLabel(revision)))));
    controls.replaceChildren(select("Before revision", before, (value) => { before = value; }), select("After revision", after, (value) => { after = value; }));
    if (!revisions.length) {
      controls.replaceChildren();
      content.replaceChildren();
      states.render(stateOf("empty", { heading: "No retained revisions", message: "A revision is captured on the next publication. Rebuild a feed's RSS to create one now." }), { host: content });
    } else compare();
  }

  function drawTools(url) {
    const rebuildHost = h("div", {});
    const rebuild = h("button", { type: "button", onclick: () => {
      const confirm = h("button", { type: "button", class: "ps-primary", onclick: async () => {
        confirm.disabled = true;
        const outcome = await api.request(`/api/v1/feeds/${encodeURIComponent(feedId)}/publications/rebuild`, { method: "POST", body: { confirmed: true, token: rebuildToken } });
        if (!mounted) return;
        confirm.disabled = false;
        if (!outcome.ok) return failure(outcome, rebuildHost, load);
        rebuildHost.replaceChildren();
        message.textContent = "This feed's RSS was rebuilt. No other feed or OPML was rebuilt.";
        states.announce(message.textContent);
        before = "";
        after = "";
        selectionSpecified = false;
        await load();
      } }, "Confirm rebuild");
      rebuildHost.replaceChildren(h("p", {}, "Rebuild only this feed's RSS from its stored episodes and current settings? This publishes a new revision without syncing or downloading media."), confirm, h("button", { type: "button", onclick: () => { rebuildHost.replaceChildren(); rebuild.focus(); } }, "Cancel"));
      confirm.focus();
    } }, "Rebuild this feed's RSS");
    const target = h("input", { type: "url", value: url, required: true, "aria-label": "Probe URL" });
    const probeHost = h("div", { role: "status" });
    const probe = h("button", { type: "submit" }, "Probe URL");
    const form = h("form", { onsubmit: async (event) => {
      event.preventDefault();
      probe.disabled = true;
      const outcome = await api.request("/api/v1/publications/probe", { method: "POST", body: { url: target.value } });
      if (!mounted) return;
      probe.disabled = false;
      if (!outcome.ok) return failure(outcome, probeHost, () => {});
      const result = outcome.body;
      probeHost.replaceChildren(h("p", {}, `Probe returned HTTP ${result.status}. ${result.content_type || "No content type"}. ${result.bytes} bytes${result.truncated ? " sampled; response exceeds the 2 MB limit" : " read"}.`),
        ...(result.sha256 ? [h("p", {}, `Response SHA-256: ${result.sha256}`)] : []));
    } }, h("label", {}, "Probe URL", target), probe);
    tools.replaceChildren(h("section", {}, h("h2", {}, "Publication tools"), ...(kind === "rss" ? [rebuild, rebuildHost] : []),
      h("p", { class: "ps-muted" }, "Probes are restricted to deployment-approved origins. Private addresses need an explicit CIDR exception. No sign-in credentials are sent to the destination."), form, probeHost));
  }

  async function load() {
    const mine = ++generation;
    const library = await feeds.load();
    if (!mounted || mine !== generation) return;
    if (!library.ok) return failure(library, content, load);
    const items = library.body?.feeds ?? [];
    if (!chosen) {
      const links = items.map((feed) => h("li", {}, h("a", { href: href("publication-feed", { feedId: feed.id }) }, feed.title || feed.id)));
      content.replaceChildren(h("h2", {}, "Choose a publication"), h("ul", { class: "ps-publication-chooser" }, links), h("p", {}, h("a", { class: "ps-publication-opml", href: href("publication-opml") }, "Global OPML")));
      return;
    }
    heading.textContent = kind === "opml" ? "Publication Inspector · OPML" : `Publication Inspector · ${items.find((feed) => feed.id === feedId)?.title || feedId}`;
    const selected = items.find((feed) => feed.id === feedId);
    const base = kind === "opml" ? items.find((feed) => feed.rss_url)?.rss_url : selected?.rss_url;
    if (!toolsDrawn) {
      drawTools(base ? (kind === "opml" ? new URL("podsync.opml", base).href : base) : "");
      toolsDrawn = true;
    }
    const outcome = await api.request(`/api/v1/publications?kind=${kind}${feedId ? `&feed_id=${encodeURIComponent(feedId)}` : ""}`);
    if (!mounted || mine !== generation) return;
    if (!outcome.ok) return failure(outcome, content, load);
    rebuildToken = outcome.body?.token ?? "";
    drawRevisions(outcome.body?.revisions ?? []);
  }

  states.render(stateOf("loading"), { host: content });
  load();
  return { title: "Publication Inspector", heading, page, unmount() { mounted = false; generation++; comparisonGeneration++; } };
}
