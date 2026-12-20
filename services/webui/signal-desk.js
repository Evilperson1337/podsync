// Signal Desk uses the server's fixed catalogue and shows durable webhook attempts.
import { h } from "./components/base.js";
import { fromOutcome, stateOf } from "./states.js";

const PATH = "/api/v1/signals";
const LEVELS = ["info", "warning", "critical"];
const POLICIES = [
  ["immediate", "Immediate"],
  ["aggregate", "Aggregate"],
  ["daily_digest", "Daily digest"],
  ["suppress", "Suppress"],
];
const DEFAULT_SETTINGS = {
  quiet_hours_enabled: false,
  quiet_start_minute: 1320,
  quiet_end_minute: 420,
  critical_fallback: true,
  digest_hour: 8,
};

const minutesToTime = (minutes) => {
  const value = Number.isInteger(minutes) ? ((minutes % 1440) + 1440) % 1440 : 0;
  return `${String(Math.floor(value / 60)).padStart(2, "0")}:${String(value % 60).padStart(2, "0")}`;
};
const parseTime = (value) => {
  const match = /^([01]\d|2[0-3]):([0-5]\d)$/.exec(String(value || ""));
  return match ? Number(match[1]) * 60 + Number(match[2]) : null;
};
const policyText = (rule) => {
  const policy = rule.policy || "immediate";
  if (policy === "aggregate") return `aggregate ${Math.round((rule.group_window_seconds || 900) / 60)} min`;
  if (policy === "daily_digest") return "daily digest";
  if (policy === "suppress") return "suppress";
  return "immediate";
};
const field = (id, text, control) => h("div", { class: "ps-signal-field" }, h("label", { for: id }, text), control);
const check = (control, text) => h("label", { class: "ps-signal-check" }, control, ` ${text}`);

export function mountSignalDesk({ api, states }) {
  let mounted = true;
  const heading = h("h1", { tabindex: "-1" }, "Signal Desk");
  const status = h("div", { class: "ps-signal-status" });
  const notice = h("p", { role: "status", class: "ps-signal-notice" });
  const editor = h("section", { class: "ps-signal-section ps-signal-editor", "aria-labelledby": "signal-rule-heading" });
  const rulesHost = h("section", { class: "ps-signal-section", "aria-labelledby": "signal-rules-heading" });
  const incidentsHost = h("section", { class: "ps-signal-section", "aria-labelledby": "signal-incidents-heading" });
  const settingsHost = h("section", { class: "ps-signal-section", "aria-labelledby": "signal-settings-heading" });
  const eventsHost = h("section", { class: "ps-signal-section", "aria-labelledby": "signal-events-heading" });
  const webhooksHost = h("section", { class: "ps-signal-section", "aria-labelledby": "signal-webhooks-heading" });
  const confirm = h("ps-confirm");
  const page = h("div", { class: "ps-page ps-signal-desk" },
    h("header", { class: "ps-signal-head" },
      h("p", { class: "ps-eyebrow" }, "Operate / Signals"),
      heading,
      h("p", {}, "Choose which events matter and where their webhooks go.")),
    status, notice, editor, rulesHost, incidentsHost, settingsHost, webhooksHost, eventsHost, confirm);
  let incidentRows = [];
  let incidentHasMore = false;
  let incidentWindowSeconds = 3600;
  let incidentCursor = null;

  function showFailure(outcome, fallback) {
    const message = outcome.body?.error?.message;
    if (outcome.status === 409 && typeof message === "string" && message) {
      states.render(stateOf("failure", { message }), { host: status });
      states.announce(message);
      return;
    }
    states.render(fromOutcome(outcome) ?? stateOf("failure", { message: fallback }), { host: status });
  }

  function drawSettings(data) {
    const settings = { ...DEFAULT_SETTINGS, ...(data ?? {}) };
    const enabled = h("input", { id: "signal-quiet-enabled", type: "checkbox", checked: settings.quiet_hours_enabled === true });
    const start = h("input", { id: "signal-quiet-start", type: "text", value: minutesToTime(settings.quiet_start_minute), placeholder: "HH:MM", maxlength: "5", autocomplete: "off" });
    const end = h("input", { id: "signal-quiet-end", type: "text", value: minutesToTime(settings.quiet_end_minute), placeholder: "HH:MM", maxlength: "5", autocomplete: "off" });
    const fallback = h("input", { id: "signal-critical-fallback", type: "checkbox", checked: settings.critical_fallback !== false });
    const digest = h("input", { id: "signal-digest-hour", type: "number", min: "0", max: "23", step: "1", value: String(settings.digest_hour ?? 8) });
    const save = h("button", { type: "button", onclick: async () => {
      const startMinute = parseTime(start.value);
      const endMinute = parseTime(end.value);
      const digestHour = Number(digest.value);
      if (startMinute === null || endMinute === null) { notice.textContent = "Choose valid quiet-hour times in UTC."; return; }
      if (startMinute === endMinute) { notice.textContent = "Quiet hours start and end must differ."; return; }
      if (!Number.isInteger(digestHour) || digestHour < 0 || digestHour > 23) { notice.textContent = "Choose a digest hour from 0 to 23 UTC."; return; }
      save.disabled = true;
      const outcome = await api.request(`${PATH}/settings`, { method: "PUT", body: {
        quiet_hours_enabled: enabled.checked, quiet_start_minute: startMinute, quiet_end_minute: endMinute,
        critical_fallback: fallback.checked, digest_hour: digestHour,
      } });
      save.disabled = false;
      if (!mounted) return;
      if (!outcome.ok) { showFailure(outcome, "Delivery settings could not be saved."); return; }
      notice.textContent = "Delivery settings saved.";
      states.announce("Delivery settings saved.");
    } }, "Save policy");
    settingsHost.replaceChildren(
      h("h2", { id: "signal-settings-heading" }, "Delivery settings"),
      h("p", {}, "Quiet hours, daily digest hour and critical fallback are management settings. Times are UTC. Critical events always bypass quiet hours, cooldown, aggregation and suppression."),
      h("div", { class: "ps-signal-fields" },
        check(enabled, "Quiet hours enabled"),
        field("signal-quiet-start", "Quiet start (UTC)", start),
        field("signal-quiet-end", "Quiet end (UTC)", end),
        check(fallback, "Critical fallback to enabled destinations when no rule matches"),
        field("signal-digest-hour", "Daily digest hour (UTC 0–23)", digest)),
      h("div", { class: "ps-signal-actions" }, save),
    );
  }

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
      h("div", { class: "ps-signal-inline" },
        h("label", { class: "ps-signal-field" }, "Grouping window in seconds", input),
        h("button", { type: "button", onclick: async () => {
          const value = Number(input.value);
          if (!Number.isInteger(value) || value < 1 || value > 604800) { notice.textContent = "Choose 1 to 604800 seconds."; input.focus(); return; }
          const outcome = await api.request(`${PATH}/incidents/settings`, { method: "PUT", body: { incident_window_seconds: value } });
          if (!mounted) return;
          if (!outcome.ok) { states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The incident window could not be saved." }), { host: status }); return; }
          notice.textContent = "Incident window saved.";
          states.announce("Incident window saved.");
        } }, "Save window")),
      incidentRows.length ? h("ul", { class: "ps-signal-list" }, incidentRows.map((incident) => h("li", { class: "ps-signal-row" },
        h("span", { class: "ps-signal-row-main" }, `${incident.type} · ${incident.feed_id || "system"} · ${incident.event_count} events · ${incident.closed_at ? `closed (${incident.close_reason})` : "open"}`),
        incident.closed_at ? null : h("div", { class: "ps-signal-row-actions" }, h("button", { type: "button", onclick: async () => {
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
        } }, `Close ${incident.type} incident for ${incident.feed_id || "system"}`))))) : h("p", {}, "No incidents yet."),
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
    } },
      h("div", { class: "ps-signal-fields" },
        field("webhook-name", "Name", name),
        field("webhook-reference", "URL reference", reference),
        h("p", { class: "ps-signal-note" }, "Use env:NAME or file:PATH. The URL stays outside the management database. Its origin must be allowed by the deployment outbound policy."),
        check(enabled, "Enabled")),
      h("div", { class: "ps-signal-actions" }, save));
    const attempts = h("div", { role: "status" });
    webhooksHost.replaceChildren(h("h2", { id: "signal-webhooks-heading" }, "Webhook delivery"), form,
      h("label", { class: "ps-signal-field ps-signal-max-attempts" }, "Maximum attempts", h("input", { type: "number", min: "1", max: "32", value: String(data.max_attempts), onchange: async (event) => {
        const value = Number(event.target.value);
        if (!Number.isInteger(value) || value < 1 || value > 32) { notice.textContent = "Choose 1 to 32 attempts."; return; }
        const result = await api.request("/api/v1/webhooks/settings", { method: "PUT", body: { max_attempts: value } });
        if (!mounted) return;
        if (!result.ok) { states.render(fromOutcome(result) ?? stateOf("failure"), { host: status }); return; }
        notice.textContent = "Attempt limit saved.";
      } })),
      h("h3", {}, "Destinations"),
      data.destinations.length ? h("ul", { class: "ps-signal-list" }, data.destinations.map((destination) => h("li", { class: "ps-signal-row" },
        h("span", { class: "ps-signal-row-main" }, `${destination.name} · ${destination.enabled ? "on" : "off"} · ${destination.url_ref}`),
        h("div", { class: "ps-signal-row-actions" },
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
          } }, `Remove ${destination.name}`))))) : h("p", {}, "No webhook destinations yet."),
      h("h3", {}, "Recent deliveries"),
      data.deliveries.length ? h("ul", { class: "ps-signal-list" }, data.deliveries.map((delivery) => h("li", { class: "ps-signal-row" },
        h("span", { class: "ps-signal-row-main" }, `${delivery.event.type} · ${delivery.event.id}${delivery.event_count ? ` · ${delivery.event_count} events` : ""} · ${delivery.status} · ${delivery.attempts} attempts${delivery.last_error_code ? ` · ${delivery.last_error_code}` : ""}`),
        h("div", { class: "ps-signal-row-actions" }, h("button", { type: "button", onclick: async () => {
          const result = await api.request(`/api/v1/webhooks/attempts/${delivery.id}`);
          if (!mounted) return;
          if (result.ok) attempts.replaceChildren(h("h4", {}, "Attempts"), h("ul", { class: "ps-signal-list" }, result.body.map((item) => h("li", { class: "ps-signal-row" },
            h("span", { class: "ps-signal-row-main" }, `${item.number} · ${item.started_at} · ${item.finished_at || "outcome unknown"} · ${item.http_status || item.error_code || "pending"}`)))));
          else states.render(fromOutcome(result) ?? stateOf("failure"), { host: attempts });
        } }, `Show attempts for ${delivery.event.id}`))))) : h("p", {}, "No deliveries yet."), attempts);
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
    severity.value = "info";
    const policy = h("select", { id: "signal-policy" }, POLICIES.map(([value, label]) => h("option", { value }, label)));
    policy.value = "immediate";
    const groupWindow = h("input", { id: "signal-group-window", type: "number", min: "1", max: "1440", step: "1", value: "15" });
    const cooldown = h("input", { id: "signal-cooldown", type: "number", min: "0", max: "1440", step: "1", value: "0" });
    const reason = h("input", { id: "signal-reason", type: "text", maxlength: "120" });
    const enabled = h("input", { type: "checkbox", checked: true });
    let editingID = 0;
    const save = h("button", { type: "submit" }, "Add rule");
    const form = h("form", { onsubmit: async (event) => {
      event.preventDefault();
      const selected = types.filter(({ box }) => box.checked).map(({ item }) => item.type);
      if (!selected.length) { notice.textContent = "Choose at least one event type."; types[0]?.box.focus(); return; }
      const windowMinutes = Number(groupWindow.value);
      const cooldownMinutes = Number(cooldown.value);
      if (!Number.isInteger(windowMinutes) || windowMinutes < 1 || windowMinutes > 1440) { notice.textContent = "Grouping window must be 1 to 1440 minutes."; groupWindow.focus(); return; }
      if (!Number.isInteger(cooldownMinutes) || cooldownMinutes < 0 || cooldownMinutes > 1440) { notice.textContent = "Cooldown must be 0 to 1440 minutes."; cooldown.focus(); return; }
      save.disabled = true;
      const outcome = await api.request(editingID ? `${PATH}/rules/${editingID}` : `${PATH}/rules`, { method: editingID ? "PUT" : "POST", body: {
        name: name.value.trim(), types: selected, feed_id: feedSelect.value, min_severity: severity.value, enabled: enabled.checked,
        policy: policy.value, group_window_seconds: windowMinutes * 60, cooldown_seconds: cooldownMinutes * 60, reason: reason.value.trim(),
      } });
      save.disabled = false;
      if (!mounted) return;
      if (!outcome.ok) { showFailure(outcome, "The rule could not be saved."); return; }
      notice.textContent = "Rule saved.";
      states.announce("Rule saved.");
      load();
    } },
      h("div", { class: "ps-signal-fields" },
        field("signal-name", "Rule name", name),
        h("fieldset", { class: "ps-signal-fieldset" }, h("legend", {}, "Events"), h("div", { class: "ps-signal-checks" }, types.map(({ label }) => label))),
        field("signal-feed", "Feed", feedSelect),
        field("signal-severity", "Minimum severity", severity),
        field("signal-policy", "Delivery policy", policy),
        field("signal-group-window", "Grouping window (minutes)", groupWindow),
        field("signal-cooldown", "Cooldown (minutes)", cooldown),
        field("signal-reason", "Reason code (optional)", reason),
        h("p", { class: "ps-signal-note" }, "A feed-specific rule replaces global rules for its feed. Conflicting enabled rules are refused before saving."),
        check(enabled, "Enabled")),
      h("div", { class: "ps-signal-actions" }, save));
    editor.replaceChildren(h("h2", { id: "signal-rule-heading" }, "New rule"), form);
    rulesHost.replaceChildren(h("h2", { id: "signal-rules-heading" }, "Rules"),
      data.rules.length ? h("ul", { class: "ps-signal-list" }, data.rules.map((rule) => h("li", { class: "ps-signal-row" },
        h("span", { class: "ps-signal-row-main" }, `${rule.name}: ${rule.types.join(", ")} · ${rule.feed_id || "all feeds"} · ${rule.min_severity} · ${policyText(rule)}${rule.cooldown_seconds ? ` · cooldown ${Math.round(rule.cooldown_seconds / 60)} min` : ""}${rule.reason ? ` · reason ${rule.reason}` : ""}${rule.enabled ? "" : " · off"}`),
        h("div", { class: "ps-signal-row-actions" },
          h("button", { type: "button", onclick: () => {
            editingID = rule.id;
            name.value = rule.name;
            feedSelect.value = rule.feed_id || "";
            severity.value = rule.min_severity;
            policy.value = rule.policy || "immediate";
            groupWindow.value = String(rule.group_window_seconds ? Math.max(1, Math.round(rule.group_window_seconds / 60)) : 15);
            cooldown.value = String(Math.round((rule.cooldown_seconds || 0) / 60));
            reason.value = rule.reason || "";
            enabled.checked = rule.enabled;
            for (const { item, box } of types) box.checked = rule.types.includes(item.type);
            save.textContent = "Save rule";
            name.focus();
          } }, `Edit ${rule.name}`),
          h("button", { type: "button", onclick: async () => {
            const outcome = await api.request(`${PATH}/rules/${rule.id}`, { method: "DELETE" });
            if (!mounted) return;
            if (outcome.ok) { notice.textContent = "Rule removed."; load(); }
            else showFailure(outcome, "The rule could not be removed.");
          } }, `Remove ${rule.name}`))))) : h("p", {}, "No rules yet."));
    eventsHost.replaceChildren(h("h2", { id: "signal-events-heading" }, "Recent events"),
      data.events.length ? h("ul", { class: "ps-signal-list" }, data.events.map((event) => h("li", { class: "ps-signal-row" },
        h("span", { class: "ps-signal-row-main" }, `${event.type} · ${event.severity}${event.feed_id ? ` · ${event.feed_id}` : ""} · ${event.occurred_at}`))))
        : h("p", {}, "No events yet."));
  }

  async function load() {
    const [signals, library, webhooks] = await Promise.all([api.request(PATH), api.request("/api/v1/library"), api.request("/api/v1/webhooks")]);
    if (!mounted) return;
    if (!signals.ok) { states.render(fromOutcome(signals) ?? stateOf("failure", { message: "Signal Desk could not be loaded." }), { host: status, onAction: () => load() }); return; }
    status.replaceChildren();
    draw(signals.body, library.ok ? library.body?.feeds ?? [] : []);
    drawIncidents(signals.body);
    drawSettings(signals.body.settings);
    if (webhooks.ok) drawWebhooks(webhooks.body);
    else states.render(fromOutcome(webhooks) ?? stateOf("failure", { message: "Webhook delivery could not be loaded." }), { host: webhooksHost });
  }
  states.render(stateOf("loading"), { host: status });
  load();
  return { title: "Signal Desk", heading, page, unmount() { mounted = false; } };
}
