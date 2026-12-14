// Signal Desk uses the server's fixed catalogue and shows durable webhook attempts.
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
  const incidentsHost = h("section", { "aria-labelledby": "signal-incidents-heading" });
  const eventsHost = h("section", { "aria-labelledby": "signal-events-heading" });
  const webhooksHost = h("section", { "aria-labelledby": "signal-webhooks-heading" });
  const confirm = h("ps-confirm");
  const page = h("div", { class: "ps-page" }, heading,
    h("p", {}, "Choose which events matter and where their webhooks go."),
    status, notice, editor, rulesHost, incidentsHost, webhooksHost, eventsHost, confirm);
  let incidentRows = [];
  let incidentHasMore = false;
  let incidentWindowSeconds = 3600;
  let incidentCursor = null;

  function drawIncidents(data) {
    incidentRows = data.incidents ?? [];
    incidentHasMore = Boolean(data.incidents_has_more);
    incidentWindowSeconds = data.incident_window_seconds ?? 3600;
    incidentCursor = incidentRows.at(-1) ?? null;
    renderIncidents();
  }

  function renderIncidents() {
    const input = h("input", { type: "number", min: "1", max: "604800", step: "1", value: String(incidentWindowSeconds) });
    incidentsHost.replaceChildren(
      h("h2", { id: "signal-incidents-heading" }, "Incidents"),
      h("p", {}, "Repeated problems for the same feed and type stay together while they are within the grouping window. A successful update closes that feed's update failures."),
      h("label", {}, "Grouping window in seconds", input),
      h("button", { type: "button", onclick: async () => {
        const value = Number(input.value);
        if (!Number.isInteger(value) || value < 1 || value > 604800) { notice.textContent = "Choose 1 to 604800 seconds."; input.focus(); return; }
        const outcome = await api.request(`${PATH}/incidents/settings`, { method: "PUT", body: { incident_window_seconds: value } });
        if (!mounted) return;
        if (!outcome.ok) { states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The incident window could not be saved." }), { host: status }); return; }
        notice.textContent = "Incident window saved.";
        states.announce("Incident window saved.");
      } }, "Save window"),
      incidentRows.length ? h("ul", {}, incidentRows.map((incident) => h("li", {},
        `${incident.type} · ${incident.feed_id || "system"} · ${incident.event_count} events · ${incident.closed_at ? `closed (${incident.close_reason})` : "open"}`,
        incident.closed_at ? null : h("button", { type: "button", onclick: async () => {
          const accepted = await confirm.open({
            title: `Close ${incident.type} incident?`,
            message: "This incident is marked closed. A later problem opens a new incident.",
            confirmLabel: "Close incident", cancelLabel: "Cancel",
          });
          if (!accepted || !mounted) return;
          const outcome = await api.request(`${PATH}/incidents/${incident.id}/close`, { method: "POST", body: { confirmed: true } });
          if (!mounted) return;
          if (!outcome.ok) { states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The incident could not be closed." }), { host: status }); return; }
          notice.textContent = "Incident closed.";
          states.announce("Incident closed.");
          load();
        } }, `Close ${incident.type} incident for ${incident.feed_id || "system"}`)))) : h("p", {}, "No incidents yet."),
      ...(incidentHasMore ? [h("button", { type: "button", onclick: async () => {
        const last = incidentCursor;
        const query = new URLSearchParams({ before_id: String(last.id), before_closed: last.closed_at ? "1" : "0" });
        const outcome = await api.request(`${PATH}/incidents?${query}`);
        if (!mounted) return;
        if (!outcome.ok) { states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "Older incidents could not be loaded." }), { host: status }); return; }
        for (const incident of outcome.body.incidents) {
          const existing = incidentRows.findIndex((row) => row.id === incident.id);
          if (existing < 0) incidentRows.push(incident);
          else incidentRows[existing] = incident;
        }
        incidentCursor = outcome.body.incidents.at(-1) ?? incidentCursor;
        incidentHasMore = outcome.body.has_more;
        renderIncidents();
        states.announce(`${outcome.body.incidents.length} more incidents loaded.`);
      } }, "Show more incidents")] : []),
    );
  }

  function drawWebhooks(data) {
    const name = h("input", { id: "webhook-name", required: true, maxlength: "120" });
    const reference = h("input", { id: "webhook-reference", required: true, placeholder: "env:PODSYNC_WEBHOOK_URL", autocomplete: "off" });
    const enabled = h("input", { type: "checkbox", checked: true });
    let editingID = 0;
    const save = h("button", { type: "submit" }, "Add webhook");
    const form = h("form", { onsubmit: async (event) => {
      event.preventDefault();
      save.disabled = true;
      const result = await api.request(editingID ? `/api/v1/webhooks/${editingID}` : "/api/v1/webhooks", { method: editingID ? "PUT" : "POST", body: {
        name: name.value.trim(), url_ref: reference.value.trim(), enabled: enabled.checked,
      } });
      save.disabled = false;
      if (!mounted) return;
      if (!result.ok) { states.render(fromOutcome(result) ?? stateOf("failure", { message: "Webhook could not be saved." }), { host: status }); return; }
      notice.textContent = "Webhook saved.";
      load();
    } }, h("label", { for: "webhook-name" }, "Name"), name,
      h("label", { for: "webhook-reference" }, "URL reference"), reference,
      h("p", {}, "Use env:NAME or file:PATH. The URL stays outside the management database. Its origin must be allowed by the deployment outbound policy."),
      h("label", {}, enabled, " Enabled"), save);
    const attempts = h("div", { role: "status" });
    webhooksHost.replaceChildren(h("h2", { id: "signal-webhooks-heading" }, "Webhook delivery"), form,
      h("label", {}, "Maximum attempts", h("input", { type: "number", min: "1", max: "32", value: String(data.max_attempts), onchange: async (event) => {
        const value = Number(event.target.value);
        if (!Number.isInteger(value) || value < 1 || value > 32) { notice.textContent = "Choose 1 to 32 attempts."; return; }
        const result = await api.request("/api/v1/webhooks/settings", { method: "PUT", body: { max_attempts: value } });
        if (!mounted) return;
        if (!result.ok) { states.render(fromOutcome(result) ?? stateOf("failure"), { host: status }); return; }
        notice.textContent = "Attempt limit saved.";
      } })),
      h("h3", {}, "Destinations"),
      data.destinations.length ? h("ul", {}, data.destinations.map((destination) => h("li", {},
        `${destination.name} · ${destination.enabled ? "on" : "off"} · ${destination.url_ref}`,
        h("button", { type: "button", onclick: () => {
          editingID = destination.id;
          name.value = destination.name;
          reference.value = destination.url_ref;
          enabled.checked = destination.enabled;
          save.textContent = "Save webhook";
          name.focus();
        } }, `Edit ${destination.name}`),
        h("button", { type: "button", onclick: async () => {
          const result = await api.request(`/api/v1/webhooks/${destination.id}`, { method: "DELETE" });
          if (!mounted) return;
          if (result.ok) { notice.textContent = "Webhook removed."; load(); }
          else states.render(fromOutcome(result) ?? stateOf("failure"), { host: status });
        } }, `Remove ${destination.name}`)))) : h("p", {}, "No webhook destinations yet."),
      h("h3", {}, "Recent deliveries"),
      data.deliveries.length ? h("ul", {}, data.deliveries.map((delivery) => h("li", {},
        `${delivery.event.type} · ${delivery.event.id} · ${delivery.status} · ${delivery.attempts} attempts${delivery.last_error_code ? ` · ${delivery.last_error_code}` : ""}`,
        h("button", { type: "button", onclick: async () => {
          const result = await api.request(`/api/v1/webhooks/attempts/${delivery.id}`);
          if (!mounted) return;
          if (result.ok) attempts.replaceChildren(h("h4", {}, "Attempts"), h("ul", {}, result.body.map((item) => h("li", {},
            `${item.number} · ${item.started_at} · ${item.finished_at || "outcome unknown"} · ${item.http_status || item.error_code || "pending"}`))));
          else states.render(fromOutcome(result) ?? stateOf("failure"), { host: attempts });
        } }, `Show attempts for ${delivery.event.id}`)))) : h("p", {}, "No deliveries yet."), attempts);
  }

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
    const [signals, library, webhooks] = await Promise.all([api.request(PATH), api.request("/api/v1/library"), api.request("/api/v1/webhooks")]);
    if (!mounted) return;
    if (!signals.ok) { states.render(fromOutcome(signals) ?? stateOf("failure", { message: "Signal Desk could not be loaded." }), { host: status, onAction: () => load() }); return; }
    status.replaceChildren();
    draw(signals.body, library.ok ? library.body?.feeds ?? [] : []);
    drawIncidents(signals.body);
    if (webhooks.ok) drawWebhooks(webhooks.body);
    else states.render(fromOutcome(webhooks) ?? stateOf("failure", { message: "Webhook delivery could not be loaded." }), { host: webhooksHost });
  }
  states.render(stateOf("loading"), { host: status });
  load();
  return { title: "Signal Desk", heading, page, unmount() { mounted = false; } };
}
