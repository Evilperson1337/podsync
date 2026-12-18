// Sunset Desk retires updates without deleting the published feed, and permanently deletes a
// retired feed behind its dry-run plan and the typed feed ID.
import { h } from "./components/base.js";
import "./components/confirm.js";
import { formatDate } from "./components/format.js";
import { size } from "./recovery-vault.js";
import { fromOutcome, stateOf } from "./states.js";
import { typedConfirmation } from "./typed-confirm.js";

const PATH = "/api/v1/retirement";
const feedPath = (id) => `/api/v1/feeds/${encodeURIComponent(id)}`;

export function mountSunsetDesk({ api, states, search = "", replace }) {
  let mounted = true;
  let deleting = new URLSearchParams(search).get("delete") ?? "";
  const heading = h("h1", { tabindex: "-1" }, "Sunset Desk");
  const status = h("div");
  const notice = h("p", { role: "status" });
  const feedsHost = h("section", { "aria-labelledby": "sunset-feeds" });
  const planHost = h("section", { "aria-label": "Deletion plan" });
  const confirm = h("ps-confirm");
  const page = h("div", { class: "ps-page" }, heading,
    h("p", {}, "Retiring stops updates while the last published RSS and media keep their addresses. Restore resumes the schedule without an immediate catch-up run. A retired feed can be deleted permanently, after a Recovery Vault backup."),
    status, notice, feedsHost, planHost, confirm);

  // refused shows a refusal or failure in the server's words, falling back to the shared states.
  function refused(outcome, host, fallback) {
    const message = outcome.status !== 401 && outcome.status !== 403 ? outcome.body?.error?.message : "";
    const state = message
      ? stateOf("failure", { message, correlationId: outcome.body?.correlation_id ?? "" })
      : (fromOutcome(outcome) ?? stateOf("failure", { message: fallback }));
    states.render(state, { host });
  }

  async function change(plan) {
    const action = plan.action;
    const accepted = await confirm.open({
      title: `${action === "retire" ? "Retire" : "Restore"} ${plan.feed.id}?`,
      message: plan.effects.join(" "),
      confirmLabel: action === "retire" ? "Retire feed" : "Restore feed",
      cancelLabel: "Cancel",
    });
    if (!accepted || !mounted) return;
    const outcome = await api.request(`${feedPath(plan.feed.id)}/${action}`, {
      method: "POST", body: { token: plan.token, confirmed: true },
    });
    if (!mounted) return;
    if (!outcome.ok) {
      states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The feed could not be changed." }), { host: status, onAction: load });
      return;
    }
    notice.textContent = outcome.body?.runtime_warning || (action === "retire" ? "Feed retired. Its published address still works." : "Feed restored. Its next scheduled update will run normally.");
    states.announce(notice.textContent);
    await load();
  }

  function choose(id) {
    deleting = id;
    replace?.(id ? `?delete=${encodeURIComponent(id)}` : "");
    drawPlan();
  }

  async function drawPlan() {
    planHost.replaceChildren();
    if (!deleting) return;
    const id = deleting;
    states.render(stateOf("loading"), { host: planHost });
    const outcome = await api.request(`${feedPath(id)}/deletion-plan`);
    if (!mounted || id !== deleting) return;
    if (!outcome.ok) {
      planHost.replaceChildren();
      return refused(outcome, planHost, "The deletion plan could not be read.");
    }
    const plan = outcome.body;
    const blockers = plan.blockers ?? [];
    const result = h("div", { role: "status" });
    const records = plan.records.counts.map((item) => h("li", {}, `${item.count} ${item.kind}`));
    planHost.replaceChildren(
      h("h2", {}, `Delete ${plan.feed.id} permanently`),
      h("p", {}, "Dry-run plan. Nothing is deleted until you type the feed ID."),
      h("dl", { class: "ps-vault-plan" },
        h("dt", {}, "Retired"), h("dd", {}, formatDate(plan.feed.retired_at)),
        h("dt", {}, "Backup"), h("dd", {}, plan.backup ? `${plan.backup.id}, ${formatDate(plan.backup.created_at)}` : "None since the feed was retired. One is created first."),
        h("dt", {}, "Files in storage"), h("dd", {}, `${plan.files.length}, ${size(plan.bytes)}`),
        h("dt", {}, "Episode records"), h("dd", {}, String(plan.episodes)),
        h("dt", {}, "Signal rules"), h("dd", {}, plan.records.signal_rules.length ? plan.records.signal_rules.map((rule) => rule.name).join(", ") : "None")),
      ...(plan.files.length ? [h("details", {}, h("summary", {}, `The ${plan.files.length} files`),
        h("ul", { class: "ps-deletion-files" }, plan.files.map((file) => h("li", {}, h("code", {}, file.name), ` ${size(file.size)}`))))] : []),
      ...(records.length ? [h("details", {}, h("summary", {}, "Management records"), h("ul", {}, records))] : []),
      ...(blockers.length ? [h("section", { class: "ps-deletion-blockers" },
        h("h3", {}, "Deletion is blocked"),
        h("p", {}, "Resolve these blockers before deleting this feed. Nothing can be deleted yet."),
        h("ul", { "aria-label": "Deletion blockers" }, blockers.map((blocker) =>
          h("li", {}, h("strong", {}, blocker.kind), h("span", {}, blocker.message)))))] : []),
      h("h3", {}, "What deletion does"),
      h("ul", {}, plan.effects.map((effect) => h("li", {}, effect))),
      ...(blockers.length
        ? [h("p", { class: "ps-muted" }, "The delete confirmation stays disabled until these blockers are resolved.")]
        : [typedConfirmation({ confirm: plan.confirm, actionLabel: `Delete ${plan.feed.id} permanently`, onConfirm: (typed) => remove(plan, typed, result) })]),
      result,
      h("button", { type: "button", onclick: () => choose("") }, "Cancel"));
  }

  async function remove(plan, typed, result) {
    result.replaceChildren();
    const outcome = await api.request(`${feedPath(plan.feed.id)}/delete`, { method: "POST", body: { token: plan.token, confirm: typed } });
    if (!mounted) return;
    if (!outcome.ok) {
      refused(outcome, result, "The feed could not be deleted.");
      if (outcome.status === 409 || outcome.status === 500) await load();
      return;
    }
    choose("");
    const said = outcome.body.runtime_warning
      || `${plan.feed.id} was deleted permanently. Backup ${outcome.body.backup_id} keeps its settings and records.`;
    notice.textContent = said;
    states.announce(said);
    await load();
  }

  function row(plan) {
    const id = plan.feed.id;
    if (plan.feed.deleting_at) {
      return h("li", {}, h("strong", {}, id), h("span", {}, " · Deletion stopped partway "),
        h("button", { type: "button", onclick: () => choose(id) }, `Finish deleting ${id}`));
    }
    return h("li", {},
      h("strong", {}, id),
      h("span", {}, plan.feed.retired_at ? " · Retired " : " · Updating "),
      h("button", { type: "button", onclick: () => change(plan) }, plan.action === "retire" ? `Retire ${id}` : `Restore ${id}`),
      plan.feed.retired_at ? h("button", { type: "button", onclick: () => choose(id) }, `Plan deletion of ${id}`) : null);
  }

  async function load() {
    const outcome = await api.request(PATH);
    if (!mounted) return;
    if (!outcome.ok) {
      states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "Sunset Desk could not be loaded." }), { host: status, onAction: load });
      return;
    }
    status.replaceChildren();
    const feeds = outcome.body.feeds ?? [];
    feedsHost.replaceChildren(h("h2", { id: "sunset-feeds" }, "Feeds"),
      feeds.length ? h("ul", { class: "ps-sunset-feeds" }, feeds.map(row)) : h("p", {}, "No feeds are configured."));
  }

  states.render(stateOf("loading"), { host: status });
  load();
  drawPlan();
  return { title: "Sunset Desk", heading, page, unmount() { mounted = false; } };
}
