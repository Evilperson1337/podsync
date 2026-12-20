import { h } from "./components/base.js";
import { fromOutcome, stateOf } from "./states.js";
import { typedConfirmation } from "./typed-confirm.js";

const FINDING_LABELS = { missing: "Missing", shared: "Shared", protected: "Protected", staged: "Staged", unknown: "Unknown" };
const FINDING_ORDER = ["missing", "shared", "protected", "staged", "unknown"];

function findingLabel(kind) {
  return FINDING_LABELS[kind] || kind;
}

function findingSummary(counts) {
  const parts = FINDING_ORDER.filter((kind) => counts?.[kind] > 0).map((kind) => `${counts[kind]} ${findingLabel(kind).toLowerCase()}`);
  for (const [kind, count] of Object.entries(counts ?? {})) {
    if (!FINDING_ORDER.includes(kind) && count > 0) parts.push(`${count} ${kind}`);
  }
  return parts.length ? parts.join(" · ") : "No findings.";
}

function findingList(findings, label) {
  return h("ul", { class: "ps-archive-findings", "aria-label": label }, findings.map((finding) =>
    h("li", {},
      h("strong", {}, findingLabel(finding.kind)),
      h("code", {}, finding.name),
      finding.title ? h("span", {}, finding.title) : null,
      finding.episode_id ? h("span", { class: "ps-muted" }, `Episode ${finding.episode_id}`) : null,
      h("span", { class: "ps-muted" }, finding.reason))));
}

export function mountMediaArchive({ api, states, feeds, operations, search = "", replace }) {
  const query = new URLSearchParams(search);
  let filter = query.get("q") || "";
  let feedId = query.get("feed") || "";
  let inventory = null;
  let limit = 50;
  let mounted = true;
  let generation = 0;
  let previewGeneration = 0;
  const heading = h("h1", { tabindex: "-1" }, "Media Archive");
  const notice = h("div", { role: "status" });
  const findingsHost = h("div", {});
  const objectsHost = h("div", {});
  const previewHost = h("div", {});
  const cleanupNotice = h("div", { role: "status" });
  const feedHost = h("div", {});
  const scan = h("button", { type: "button", class: "ps-primary", onclick: scanStorage }, "Scan checksums");
  const searchInput = h("input", { type: "search", value: filter, "aria-label": "Search storage objects", oninput: (event) => { filter = event.target.value; limit = 50; keepQuery(); drawInventory(); } });
  const searchLabel = h("label", { hidden: true }, "Search storage objects", searchInput);
  const page = h("div", { class: "ps-page ps-media-archive" },
    h("header", { class: "ps-media-archive-head" },
      h("p", { class: "ps-eyebrow" }, "Manage / Archive"),
      heading,
      h("p", { class: "ps-muted" }, "Read the storage inventory and its SHA-256 checksums. A scan reads every object and may take time; it changes no media."),
      h("div", { class: "ps-media-archive-actions" }, scan)),
    notice,
    h("section", { "aria-labelledby": "archive-findings-heading" }, h("h2", { id: "archive-findings-heading" }, "Findings"), findingsHost),
    h("section", { "aria-labelledby": "archive-inventory-heading" }, h("h2", { id: "archive-inventory-heading" }, "Storage inventory"),
      searchLabel, objectsHost),
    h("section", { "aria-labelledby": "archive-cleanup-heading" }, h("h2", { id: "archive-cleanup-heading" }, "Storage cleanup"), feedHost, cleanupNotice, previewHost),
    h("section", { "aria-labelledby": "archive-migration-heading" }, h("h2", { id: "archive-migration-heading" }, "Move local storage to S3"),
      h("p", {}, "Stop Podsync and prepare a copy of its configuration with the destination S3 storage section and serve = podsync. The offline command copies, verifies and switches storage last. It keeps all source files."),
      h("pre", { class: "ps-media-archive-command" }, "podsync --config config.toml --migrate-storage destination.toml\npodsync --config config.toml --migrate-storage destination.toml --apply"),
      h("p", { class: "ps-muted" }, "Repeat the same command to resume after an interruption. This flow keeps all source files; source deletion is not available here.")));

  function keepQuery() {
    const next = new URLSearchParams();
    if (filter) next.set("q", filter);
    if (feedId) next.set("feed", feedId);
    replace?.(next.size ? `?${next}` : "");
  }

  function showFailure(outcome, host, retry) {
    states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The archive request could not be completed." }), { host, onAction: retry });
  }

  function drawFindings() {
    const all = inventory?.findings ?? [];
    const needle = filter.toLocaleLowerCase();
    const visible = all.filter((finding) => `${finding.name} ${finding.title ?? ""} ${finding.reason ?? ""} ${finding.kind}`.toLocaleLowerCase().includes(needle));
    findingsHost.replaceChildren(
      h("p", { class: "ps-muted" }, `${findingSummary(inventory.finding_counts ?? {})} · findings are separate from episode lifecycle.`),
      visible.length ? findingList(visible, "Storage findings") : h("p", {}, "No matching findings."));
  }

  function drawInventory() {
    if (!inventory?.scanned_at) {
      searchLabel.hidden = true;
      objectsHost.replaceChildren();
      findingsHost.replaceChildren(h("p", { class: "ps-muted" }, "Scan storage to classify findings. The scan cache is cleared on server restart."));
      return states.render(stateOf("empty", { heading: "No completed inventory", message: "Scan storage to read object checksums. The scan cache is cleared on server restart." }), { host: objectsHost });
    }
    searchLabel.hidden = false;
    drawFindings();
    const items = (inventory.objects ?? []).filter((item) => item.name.toLocaleLowerCase().includes(filter.toLocaleLowerCase()));
    const rows = items.slice(0, limit).map((item) => h("li", {}, h("strong", {}, item.name), h("span", { class: "ps-muted" }, `${item.size} bytes`), h("code", {}, item.sha256)));
    objectsHost.replaceChildren(h("p", { class: "ps-muted" }, `Inventory as of ${new Date(inventory.scanned_at).toLocaleString()} · ${inventory.objects.length} objects · ${inventory.bytes} bytes. Files may have changed since this scan.`),
      items.length ? h("ul", { class: "ps-archive-objects", "aria-label": "Storage inventory" }, rows) : h("p", {}, "No matching objects."),
      ...(items.length > limit ? [h("button", { type: "button", onclick: () => { limit += 50; drawInventory(); } }, "Show more")] : []));
  }

  async function scanStorage() {
    scan.disabled = true;
    const outcome = await api.request("/api/v1/media-archive/scan", { method: "POST" });
    if (!mounted) return;
    scan.disabled = false;
    if (!outcome.ok) return showFailure(outcome, notice, scanStorage);
    notice.replaceChildren(h("p", {}, "Storage scan accepted. The previous inventory stays until this scan completes."));
    if (outcome.body?.operation_id) operations.track(outcome.body.operation_id, "Scan storage checksums");
  }

  async function previewCleanup() {
    const mine = ++previewGeneration;
    if (!feedId) { previewHost.replaceChildren(); return; }
    states.render(stateOf("loading"), { host: previewHost });
    const outcome = await api.request(`/api/v1/feeds/${encodeURIComponent(feedId)}/archive/cleanup-preview`);
    if (!mounted || mine !== previewGeneration) return;
    if (!outcome.ok) return showFailure(outcome, previewHost, previewCleanup);
    const plan = outcome.body;
    const count = plan.candidates.length;
    const findings = plan.findings ?? [];
    previewHost.replaceChildren(h("p", {}, `${count} candidates · ${plan.bytes} bytes of media`),
      h("p", { class: "ps-muted" }, plan.warning),
      h("section", { class: "ps-archive-cleanup" }, h("h3", {}, "Findings"),
        h("p", { class: "ps-muted" }, findingSummary(plan.finding_counts ?? {})),
        findings.length ? findingList(findings, "Cleanup findings") : h("p", {}, "No storage findings for this feed.")),
      h("ul", { class: "ps-archive-objects", "aria-label": "Cleanup candidates" }, plan.candidates.map((item) => h("li", {}, h("strong", {}, item.title || item.episode_id), h("span", {}, item.name), h("span", {}, item.missing ? "Already missing" : `${item.size} bytes`), item.sha256 ? h("code", {}, item.sha256) : null))),
      count
        ? h("section", { class: "ps-archive-cleanup" }, h("h3", {}, "Delete these files"),
          h("p", {}, `This deletes the media of the ${count} episodes above, ${plan.bytes} bytes, and rebuilds the feed. The episodes stay in its history as cleaned. It cannot be undone.`),
          typedConfirmation({ confirm: plan.confirm, actionLabel: `Delete ${count} files`, onConfirm: (typed) => runCleanup(plan, typed) }))
        : h("p", {}, "Nothing to clean up."));
  }

  // runCleanup sends the plan's token and the typed feed ID. A changed plan (409) is drawn again.
  async function runCleanup(plan, typed) {
    cleanupNotice.replaceChildren();
    const outcome = await api.request(`/api/v1/feeds/${encodeURIComponent(plan.feed_id)}/archive/cleanup`, { method: "POST", body: { token: plan.token, confirm: typed } });
    if (!mounted) return;
    if (!outcome.ok) {
      await previewCleanup();
      if (!mounted) return;
      if (outcome.status === 409 || outcome.status === 422) {
        return states.render(stateOf("failure", { message: outcome.body?.error?.message ?? "The cleanup was refused.", correlationId: outcome.body?.correlation_id ?? "" }), { host: cleanupNotice });
      }
      return showFailure(outcome, cleanupNotice, previewCleanup);
    }
    const done = `Deleted ${outcome.body.deleted} files, ${outcome.body.bytes} bytes.`;
    await previewCleanup();
    cleanupNotice.replaceChildren(h("p", {}, done));
    states.announce(done);
  }

  async function load() {
    const mine = ++generation;
    const [snapshot, library] = await Promise.all([api.request("/api/v1/media-archive"), feeds.load()]);
    if (!mounted || mine !== generation) return;
    if (!snapshot.ok || !library.ok) return showFailure(!snapshot.ok ? snapshot : library, notice, load);
    inventory = snapshot.body;
    drawInventory();
    const select = h("select", { "aria-label": "Preview cleanup for podcast", onchange: (event) => { feedId = event.target.value; keepQuery(); cleanupNotice.replaceChildren(); previewCleanup(); } },
      h("option", { value: "", selected: !feedId }, "Choose a podcast"),
      (library.body?.feeds ?? []).map((feed) => h("option", { value: feed.id, selected: feed.id === feedId }, feed.title || feed.id)));
    feedHost.replaceChildren(h("label", {}, "Preview cleanup for podcast", select));
    if (feedId) previewCleanup();
  }

  const stop = operations.onFinish(load);
  states.render(stateOf("loading"), { host: objectsHost });
  load();
  return { title: "Media Archive", heading, page, unmount() { mounted = false; generation++; previewGeneration++; stop(); } };
}
