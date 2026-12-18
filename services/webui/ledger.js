// Episode inventory and reversible administrator choices. Values from the API are text nodes.
import { h } from "./components/base.js";
import "./components/status-label.js";
import { href } from "./routes.js";
import { fromOutcome, stateOf } from "./states.js";

const PAGE_SIZE = 50;
const ACTIONS = {
  protect: ["Protect", "Keep this episode's media even when it falls outside the cleanup policy."],
  unprotect: ["Unprotect", "Restore normal cleanup. A future cleanup run may remove this episode's media."],
  unpublish: ["Unpublish", "Remove this episode from RSS. Its media is retained for undo. Existing downloads and media links remain usable."],
  undo_unpublish: ["Undo unpublish", "Return this episode to RSS using its current metadata and stored media."],
};

export function selectLedgerEpisodes(items, { q = "", status = "", policy = "" } = {}) {
  const text = q.trim().toLocaleLowerCase();
  return items.filter((item) => (!text || `${item.title} ${item.id} ${item.reason_code ?? ""}`.toLocaleLowerCase().includes(text)) &&
    (!status || item.status === status) && (!policy || (policy === "protected" ? item.protected : policy === "unpublished" ? item.unpublished : false)));
}

export function mountLedger({ api, states, feeds, params = {}, search = "", replace }) {
  const feedId = params.feedId;
  const query = new URLSearchParams(search);
  const filters = { q: query.get("q") ?? "", status: query.get("status") ?? "", policy: query.get("policy") ?? "" };
  let items = [];
  let limit = PAGE_SIZE;
  let mounted = true;
  let generation = 0;
  let busy = false;
  const heading = h("h1", { tabindex: "-1" }, "Episode Ledger");
  const notice = h("div", { role: "status", "aria-live": "polite", tabindex: "-1" });
  const confirmation = h("div", { class: "ps-ledger-confirm" });
  const host = h("div", {});
  const content = h("div", {});
  const page = h("div", { class: "ps-page ps-ledger" }, h("header", {}, h("p", { class: "ps-eyebrow" }, "Manage / Episodes"), heading,
    h("p", { class: "ps-muted" }, "Inspect every episode's lifecycle. Protection prevents cleanup; unpublish keeps media for undo.")), notice, confirmation, host, content);

  function updateFilters() {
    const next = new URLSearchParams();
    for (const [key, value] of Object.entries(filters)) if (value) next.set(key, value);
    replace?.(next.size ? `?${next}` : "");
    limit = PAGE_SIZE;
    drawRows();
  }

  function drawFilters() {
    const searchInput = h("input", { type: "search", value: filters.q, "aria-label": "Search episodes", oninput: (event) => { filters.q = event.target.value; updateFilters(); } });
    const select = (label, key, options) => h("label", {}, label, h("select", { "aria-label": label, onchange: (event) => { filters[key] = event.target.value; updateFilters(); } },
      options.map(([value, text]) => h("option", { value, selected: filters[key] === value }, text))));
    host.replaceChildren(h("div", { class: "ps-ledger-filters" }, h("label", {}, "Search episodes", searchInput),
      select("Lifecycle", "status", [["", "All states"], ...[...new Set(items.map((item) => item.status))].sort().map((status) => [status, status])]),
      select("Ledger choice", "policy", [["", "All episodes"], ["protected", "Protected"], ["unpublished", "Unpublished"]])));
  }

  function drawRows() {
    const selected = selectLedgerEpisodes(items, filters);
    if (!selected.length) {
      content.replaceChildren();
      return states.render(stateOf("empty", { heading: items.length ? "No matching episodes" : "No episodes yet", message: items.length ? "Change the search or filters to see more episodes." : "Update this podcast to discover episodes." }), { host: content });
    }
    const rows = selected.slice(0, limit).map((item) => {
      const action = (name) => {
        const button = h("button", { type: "button", disabled: busy, onclick: () => confirmAction(item, name, button) }, ACTIONS[name][0]);
        return button;
      };
      return h("li", { class: "ps-ledger-row" },
        h("div", {}, h("a", { href: href("episode", { feedId, episodeId: item.id }) }, item.title || item.id),
          h("p", { class: "ps-muted" }, item.id),
          item.reason_code ? h("p", { class: "ps-ledger-reason" }, h("code", {}, item.reason_code), item.reason ? ` · ${item.reason}` : "") : null),
        h("div", { class: "ps-ledger-status" }, h("ps-status-label", { status: item.status }), h("span", {}, item.protected ? "Protected" : "Normal cleanup"), h("span", {}, item.unpublished ? "Unpublished · media retained" : item.downloaded ? "Publication enabled" : "Not downloaded")),
        h("div", { class: "ps-ledger-actions" }, action(item.protected ? "unprotect" : "protect"), item.downloaded ? action(item.unpublished ? "undo_unpublish" : "unpublish") : null));
    });
    content.replaceChildren(h("p", { class: "ps-muted" }, `${selected.length} ${selected.length === 1 ? "episode" : "episodes"}`), h("ul", { class: "ps-ledger-list", "aria-label": "Episode ledger" }, rows),
      ...(selected.length > limit ? [h("button", { type: "button", onclick: () => { limit += PAGE_SIZE; drawRows(); } }, "Show more")] : []));
  }

  function confirmAction(item, action, trigger) {
    const [label, impact] = ACTIONS[action];
    const confirm = h("button", { type: "button", class: "ps-primary", onclick: () => apply(item, action) }, `Confirm ${label.toLowerCase()}`);
    confirmation.replaceChildren(h("section", { "aria-label": "Confirm ledger action" }, h("h2", {}, `${label}: ${item.title || item.id}`), h("p", {}, impact),
      confirm, h("button", { type: "button", onclick: () => { confirmation.replaceChildren(); trigger.focus(); } }, "Cancel")));
    confirm.focus();
  }

  async function apply(item, action) {
    if (busy) return;
    busy = true;
    confirmation.replaceChildren();
    drawRows();
    const outcome = await api.request(`/api/v1/feeds/${encodeURIComponent(feedId)}/ledger/${encodeURIComponent(item.id)}`, { method: "PUT", body: { action, revision: item.revision, confirmed: true } });
    if (!mounted) return;
    busy = false;
    if (outcome.status === 401) return;
    if (outcome.status === 409) {
      await load();
      states.render(stateOf("conflict", { serverRevision: outcome.body?.error?.current_revision ?? "", message: "This episode changed. Review the current ledger before confirming again.", actionLabel: "Reload ledger" }), { host: notice, onAction: load });
      return;
    }
    if (!outcome.ok) {
      drawRows();
      return states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The ledger action could not be saved." }), { host: notice, onAction: load });
    }
    const message = outcome.body?.warning || `${ACTIONS[action][0]} saved.`;
    notice.replaceChildren(h("p", {}, message));
    if (outcome.body?.warning) {
      const retry = h("button", { type: "button", onclick: () => confirmAction({ ...item, revision: outcome.body.revision }, action, retry) }, "Retry publication");
      notice.append(retry);
    }
    states.announce(message);
    await load();
    if (mounted) notice.focus();
  }

  async function load() {
    const mine = ++generation;
    const answers = await Promise.all([feeds.load(), feedId ? api.request(`/api/v1/feeds/${encodeURIComponent(feedId)}/ledger`) : null]);
    if (!mounted || mine !== generation) return;
    const failure = answers.find((answer) => answer && !answer.ok);
    if (failure) {
      host.replaceChildren();
      content.replaceChildren();
      return states.render(fromOutcome(failure) ?? stateOf("failure", { message: "The ledger could not be loaded." }), { host: content, onAction: load });
    }
    const library = answers[0].body?.feeds ?? [];
    if (!feedId) {
      content.replaceChildren();
      host.replaceChildren(h("h2", {}, "Choose a podcast"), h("ul", { class: "ps-ledger-chooser" }, library.map((feed) => h("li", {}, h("a", { href: href("ledger-feed", { feedId: feed.id }) }, feed.title || feed.id)))));
      return;
    }
    heading.textContent = `Episode Ledger · ${library.find((feed) => feed.id === feedId)?.title || feedId}`;
    items = answers[1].body?.episodes ?? [];
    drawFilters();
    drawRows();
  }

  states.render(stateOf("loading"), { host: content });
  load();
  return { title: "Episode Ledger", heading, page, unmount() { mounted = false; generation++; } };
}
