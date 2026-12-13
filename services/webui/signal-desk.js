// Signal Desk uses the server's fixed catalogue. Delivery and destinations arrive in P7-2.
import { h } from "./components/base.js";
import { fromOutcome, stateOf } from "./states.js";

const PATH = "/api/v1/signals";
const LEVELS = ["info", "warning", "critical"];

export function mountSignalDesk({ api, states }) {
  let mounted = true;
  const heading = h("h1", { tabindex: "-1" }, "Signal Desk");
  const status = h("div");
  const notice = h("p", { role: "status" });
  const editor = h("section", { "aria-labelledby": "signal-rule-heading" });
  const rulesHost = h("section", { "aria-labelledby": "signal-rules-heading" });
  const eventsHost = h("section", { "aria-labelledby": "signal-events-heading" });
  const page = h("div", { class: "ps-page" }, heading,
    h("p", {}, "Choose which events matter. Webhook delivery will be available when destinations are configured."),
    status, notice, editor, rulesHost, eventsHost);

  function draw(data, feeds) {
    const name = h("input", { id: "signal-name", type: "text", maxlength: "120", required: true });
    const types = data.catalogue.map((item) => {
      const box = h("input", { type: "checkbox", value: item.type });
      return { item, box, label: h("label", {}, box, ` ${item.label} · ${item.severity}`) };
    });
    const feedSelect = h("select", { id: "signal-feed" }, h("option", { value: "" }, "All feeds and global events"),
      feeds.map((feed) => h("option", { value: feed.id }, feed.title || feed.id)));
    const severity = h("select", { id: "signal-severity" }, LEVELS.map((level) => h("option", { value: level }, level)));
    const enabled = h("input", { type: "checkbox", checked: true });
    let editingID = 0;
    const save = h("button", { type: "submit" }, "Add rule");
    const form = h("form", { onsubmit: async (event) => {
      event.preventDefault();
      const selected = types.filter(({ box }) => box.checked).map(({ item }) => item.type);
      if (!selected.length) { notice.textContent = "Choose at least one event type."; types[0]?.box.focus(); return; }
      save.disabled = true;
      const outcome = await api.request(editingID ? `${PATH}/rules/${editingID}` : `${PATH}/rules`, { method: editingID ? "PUT" : "POST", body: {
        name: name.value.trim(), types: selected, feed_id: feedSelect.value, min_severity: severity.value, enabled: enabled.checked,
      } });
      save.disabled = false;
      if (!mounted) return;
      if (!outcome.ok) { states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The rule could not be saved." }), { host: status }); return; }
      notice.textContent = "Rule saved.";
      states.announce("Rule saved.");
      load();
    } },
      h("label", { for: "signal-name" }, "Rule name"), name,
      h("fieldset", {}, h("legend", {}, "Events"), types.map(({ label }) => label)),
      h("label", { for: "signal-feed" }, "Feed"), feedSelect,
      h("label", { for: "signal-severity" }, "Minimum severity"), severity,
      h("label", {}, enabled, " Enabled"), save);
    editor.replaceChildren(h("h2", { id: "signal-rule-heading" }, "New rule"), form);
    rulesHost.replaceChildren(h("h2", { id: "signal-rules-heading" }, "Rules"),
      data.rules.length ? h("ul", {}, data.rules.map((rule) => h("li", {},
        `${rule.name}: ${rule.types.join(", ")} · ${rule.feed_id || "all feeds"} · ${rule.min_severity}${rule.enabled ? "" : " · off"}`,
        h("button", { type: "button", onclick: () => {
          editingID = rule.id;
          name.value = rule.name;
          feedSelect.value = rule.feed_id || "";
          severity.value = rule.min_severity;
          enabled.checked = rule.enabled;
          for (const { item, box } of types) box.checked = rule.types.includes(item.type);
          save.textContent = "Save rule";
          name.focus();
        } }, `Edit ${rule.name}`),
        h("button", { type: "button", onclick: async () => {
          const outcome = await api.request(`${PATH}/rules/${rule.id}`, { method: "DELETE" });
          if (!mounted) return;
          if (outcome.ok) { notice.textContent = "Rule removed."; load(); }
          else states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The rule could not be removed." }), { host: status });
        } }, `Remove ${rule.name}`)))) : h("p", {}, "No rules yet."));
    eventsHost.replaceChildren(h("h2", { id: "signal-events-heading" }, "Recent events"),
      data.events.length ? h("ul", {}, data.events.map((event) => h("li", {},
        `${event.type} · ${event.severity}${event.feed_id ? ` · ${event.feed_id}` : ""} · ${event.occurred_at}`)))
        : h("p", {}, "No events yet."));
  }

  async function load() {
    const [signals, library] = await Promise.all([api.request(PATH), api.request("/api/v1/library")]);
    if (!mounted) return;
    if (!signals.ok) { states.render(fromOutcome(signals) ?? stateOf("failure", { message: "Signal Desk could not be loaded." }), { host: status, onAction: () => load() }); return; }
    status.replaceChildren();
    draw(signals.body, library.ok ? library.body?.feeds ?? [] : []);
  }
  states.render(stateOf("loading"), { host: status });
  load();
  return { title: "Signal Desk", heading, page, unmount() { mounted = false; } };
}
