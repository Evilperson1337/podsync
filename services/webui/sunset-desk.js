// Sunset Desk changes a feed's durable lifecycle without deleting its identity, history or media,
// and permanently deletes a retired feed behind its dry-run plan and the typed feed ID.
import { h } from "./components/base.js";
import "./components/confirm.js";
import { formatDate } from "./components/format.js";
import { size } from "./recovery-vault.js";
import { fromOutcome, stateOf } from "./states.js";
import { typedConfirmation } from "./typed-confirm.js";

const PATH = "/api/v1/retirement";
const feedPath = (id) => `/api/v1/feeds/${encodeURIComponent(id)}`;

const ACTION_LABELS = {
  pause: "Pause",
  resume: "Resume",
  archive: "Archive",
  unpublish: "Unpublish",
  republish: "Republish",
  retire: "Retire",
  restore: "Restore",
};

const ACTION_NOTICES = {
  pause: "Feed paused. Publication access stays as it was.",
  resume: "Feed resumed. Its next scheduled update will run normally.",
  archive: "Feed archived. Automatic retention cleanup is frozen while updates are stopped.",
  unpublish: "Feed unpublished. Public RSS and enclosures are disabled, media is kept, and OPML excludes it.",
  republish: "Feed republished. Its existing addresses and saved OPML preference are restored.",
  retire: "Feed retired. Its published address still works.",
  restore: "Feed restored paused and unpublished. Resume and republish it explicitly when ready.",
};

export function mountSunsetDesk({ api, states, search = "", replace }) {
  let mounted = true;
  let deleting = new URLSearchParams(search).get("delete") ?? "";
  const heading = h("h1", { tabindex: "-1" }, "Sunset Desk");
  const status = h("div", { class: "ps-sunset-status" });
  const notice = h("p", { role: "status", class: "ps-sunset-notice" });
  const feedsHost = h("section", { class: "ps-sunset-section", "aria-labelledby": "sunset-feeds" });
  const planHost = h("section", { class: "ps-sunset-section ps-sunset-plan", "aria-label": "Deletion plan" });
  const confirm = h("ps-confirm");
  const page = h("div", { class: "ps-page ps-sunset-desk" },
    h("header", { class: "ps-sunset-head" },
      h("p", { class: "ps-eyebrow" }, "Manage / Sunset"),
      heading,
      h("p", {}, "Pause and resume synchronization, archive it to freeze automatic retention cleanup, unpublish or republish public RSS independently, or retire the configuration without deleting media or history. Restoring a retired feed returns it paused and unpublished until you resume and republish it. A retired feed can be deleted permanently after a Recovery Vault backup.")),
    status, notice, feedsHost, planHost, confirm);

  // refused shows a refusal or failure in the server's words, falling back to the shared states.
  function refused(outcome, host, fallback) {
    const message = outcome.status !== 401 && outcome.status !== 403 ? outcome.body?.error?.message : "";
    const state = message
      ? stateOf("failure", { message, correlationId: outcome.body?.correlation_id ?? "" })
      : (fromOutcome(outcome) ?? stateOf("failure", { message: fallback }));
    states.render(state, { host });
  }

  function actionsOf(plan) {
    if (Array.isArray(plan.actions) && plan.actions.length > 0) return plan.actions;
    if (!plan.action) return [];
    return [{
      action: plan.action,
      label: ACTION_LABELS[plan.action] ?? plan.action,
      effects: plan.effects ?? [],
      token: plan.token,
    }];
  }

  async function change(plan, actionPlan) {
    const action = actionPlan.action;
    const label = actionPlan.label ?? ACTION_LABELS[action] ?? action;
    const accepted = await confirm.open({
      title: `${label} ${plan.feed.id}?`,
      message: (actionPlan.effects ?? []).join(" "),
      confirmLabel: `${label} feed`,
      cancelLabel: "Cancel",
    });
    if (!accepted || !mounted) return;
    const outcome = await api.request(`${feedPath(plan.feed.id)}/${action}`, {
      method: "POST", body: { token: actionPlan.token, confirmed: true },
    });
    if (!mounted) return;
    if (!outcome.ok) {
      states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The feed could not be changed." }), { host: status, onAction: load });
      return;
    }
    notice.textContent = outcome.body?.runtime_warning || ACTION_NOTICES[action] || "Feed lifecycle updated.";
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
      ...(records.length ? [h("details", {}, h("summary", {}, "Management records"), h("ul", { class: "ps-deletion-records" }, records))] : []),
      ...(blockers.length ? [h("section", { class: "ps-deletion-blockers" },
        h("h3", {}, "Deletion is blocked"),
        h("p", {}, "Resolve these blockers before deleting this feed. Nothing can be deleted yet."),
        h("ul", { "aria-label": "Deletion blockers" }, blockers.map((blocker) =>
          h("li", {}, h("strong", {}, blocker.kind), h("span", {}, blocker.message)))))] : []),
      h("h3", {}, "What deletion does"),
      h("ul", { class: "ps-deletion-effects" }, plan.effects.map((effect) => h("li", {}, effect))),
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

  function lifecycleStates(feed) {
    const words = [];
    if (feed.paused_at) words.push("Paused");
    if (feed.archived_at) words.push("Archived");
    if (feed.unpublished_at) words.push("Unpublished");
    if (feed.retired_at) words.push("Retired");
    return words;
  }

  function summaryText(feeds) {
    const count = (field) => feeds.filter((plan) => plan.feed[field]).length;
    const parts = [`${feeds.length} ${feeds.length === 1 ? "feed" : "feeds"}`];
    for (const [field, word] of [["paused_at", "paused"], ["archived_at", "archived"], ["unpublished_at", "unpublished"], ["retired_at", "retired"]]) {
      const total = count(field);
      if (total) parts.push(`${total} ${word}`);
    }
    return parts.join(" · ");
  }

  function row(plan) {
    const id = plan.feed.id;
    if (plan.feed.deleting_at) {
      return h("li", { class: "ps-sunset-row" },
        h("strong", { class: "ps-sunset-feed" }, id),
        h("span", { class: "ps-sunset-states ps-status tone-warning" }, "Deletion stopped partway"),
        h("div", { class: "ps-sunset-actions" },
          h("button", { type: "button", onclick: () => choose(id) }, `Finish deleting ${id}`)));
    }
    const statesText = lifecycleStates(plan.feed);
    const actions = actionsOf(plan);
    const tone = plan.feed.retired_at ? "tone-danger" : plan.feed.unpublished_at ? "tone-warning" : (plan.feed.paused_at || plan.feed.archived_at) ? "tone-info" : "tone-success";
    return h("li", { class: "ps-sunset-row" },
      h("strong", { class: "ps-sunset-feed" }, id),
      h("span", { class: `ps-sunset-states ps-status ${tone}` }, statesText.length ? statesText.join(" · ") : "Updating"),
      h("div", { class: "ps-sunset-actions" }, ...actions.map((actionPlan) => {
        const label = actionPlan.label ?? ACTION_LABELS[actionPlan.action] ?? actionPlan.action;
        return h("button", { type: "button", onclick: () => change(plan, actionPlan) }, `${label} ${id}`);
      }),
      plan.feed.retired_at ? h("button", { type: "button", onclick: () => choose(id) }, `Plan deletion of ${id}`) : null));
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
      ...(feeds.length ? [h("p", { class: "ps-sunset-summary" }, summaryText(feeds))] : []),
      feeds.length ? h("ul", { class: "ps-sunset-feeds" }, feeds.map(row)) : h("p", {}, "No feeds are configured."));
  }

  states.render(stateOf("loading"), { host: status });
  load();
  drawPlan();
  return { title: "Sunset Desk", heading, page, unmount() { mounted = false; } };
}
