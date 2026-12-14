// Sunset Desk retires updates without deleting the published feed.
import { h } from "./components/base.js";
import "./components/confirm.js";
import { fromOutcome, stateOf } from "./states.js";

const PATH = "/api/v1/retirement";

export function mountSunsetDesk({ api, states }) {
  let mounted = true;
  const heading = h("h1", { tabindex: "-1" }, "Sunset Desk");
  const status = h("div");
  const notice = h("p", { role: "status" });
  const feedsHost = h("section", { "aria-labelledby": "sunset-feeds" });
  const confirm = h("ps-confirm");
  const page = h("div", { class: "ps-page" }, heading,
    h("p", {}, "Retiring stops updates while the last published RSS and media keep their addresses. Restore resumes the schedule without an immediate catch-up run."),
    status, notice, feedsHost, confirm);

  async function change(plan) {
    const action = plan.action;
    const accepted = await confirm.open({
      title: `${action === "retire" ? "Retire" : "Restore"} ${plan.feed.id}?`,
      message: plan.effects.join(" "),
      confirmLabel: action === "retire" ? "Retire feed" : "Restore feed",
      cancelLabel: "Cancel",
    });
    if (!accepted || !mounted) return;
    const outcome = await api.request(`/api/v1/feeds/${encodeURIComponent(plan.feed.id)}/${action}`, {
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
      feeds.length ? h("ul", {}, feeds.map((plan) => h("li", {},
        h("strong", {}, plan.feed.id),
        h("span", {}, plan.feed.retired_at ? " · Retired" : " · Updating"),
        h("button", { type: "button", onclick: () => change(plan) }, plan.action === "retire" ? `Retire ${plan.feed.id}` : `Restore ${plan.feed.id}`))))
        : h("p", {}, "No feeds are configured."));
  }

  states.render(stateOf("loading"), { host: status });
  load();
  return { title: "Sunset Desk", heading, page, unmount() { mounted = false; } };
}
