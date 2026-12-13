// The Feed configuration workspace (/app/feeds/:feedId/settings): every option of one feed, in the
// approved design's sections (ps-tabs), saved to the configuration file with the revision it was
// loaded at. The section is in the address (?section=), so a reload lands on it; unsaved values
// are a draft without secrets, and leaving with them asks first (canLeave).
//
// Until feeds move into the management store (P4-7) the file owns them, so this edits the feed's
// table in the document from GET /api/config and saves the whole document with PUT /api/config,
// writing back only the options that changed (feed-form.js applyChanges). The fields and sections
// are feed-settings.js; loading, failed saves and the conflict comparison are config-file.js,
// shared with Add feed. Outcomes go through fromOutcome or stateOf to the shared renderer.
//
// Administrator-only: the whole workspace (the route is for administrators, and the server refuses
// the configuration API to anyone else).
import { h, uid } from "./components/base.js";
import "./components/artwork-card.js";
import "./components/confirm.js";
import "./components/publication-selector.js";
import "./components/tabs.js";
import { formValues } from "./components/revision-form.js";
import { stateOf } from "./states.js";
import { ADMINISTRATOR, href } from "./routes.js";
import { CONFIG_PATH, VALIDATE_PATH, comparison, conflictState, latestConfiguration, loadConfiguration, saveFailure, short } from "./config-file.js";
import { drawField, showError } from "./feed-fields.js";
import { applyChanges, changedFields, draftValue, expandItems, fieldsFor, itemCount, optionLabel, placeIssues, readAt, shown, validate, valuesOf, withFeed } from "./feed-form.js";
import { GROUPS, SETTINGS, TABS, canonicalFeed, retentionDrop, scheduleChanged, withHookChoices } from "./feed-settings.js";
import { mountFeedProfiles } from "./feed-profiles.js";
import { describeSchedule } from "./schedule.js";

const SIGNATURES = (feedId) => `/api/feeds/${encodeURIComponent(feedId)}/signatures`;

// Fields drawn side by side on wide screens.
const ROWS = [
  ["format", "quality"],
  ["custom_format.youtube_dl_format", "custom_format.extension"],
  ["max_height", "page_size"],
  ["schedule_mode", "update_period", "cron_schedule"],
  ["filters.title", "filters.not_title"],
  ["filters.description", "filters.not_description"],
  ["filters.min_duration", "filters.max_duration"],
  ["filters.min_age", "filters.max_age"],
  ["custom.title", "custom.author"],
  ["custom.category", "custom.lang"],
  ["custom.ownerName", "custom.ownerEmail"],
  ["silence.min_seconds", "silence.threshold_db", "silence.keep_seconds"],
  ["pre", "post"],
  ["max_matches", "min_score", "min_peak_ratio"],
  ["shell", "timeout"],
];

const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
const readSection = (search) => {
  const id = new URLSearchParams(search ?? "").get("section");
  return TABS.some((tab) => tab.id === id) ? id : TABS[0].id;
};
const sectionSearch = (id) => (id === TABS[0].id ? "" : `?section=${id}`);

/**
 * mountFeedConfig draws Feed configuration and starts loading what it needs.
 * @param {object} ctx
 * @param {{request: Function}} ctx.api
 * @param {{render: Function, clear: Function, announce: Function}} ctx.states the shared renderer
 * @param {{load: Function}} ctx.feeds the Library, for titles, artwork and the live schedule
 * @param {string} ctx.role
 * @param {{feedId: string}} ctx.params
 * @param {string} ctx.search the query the page was opened with (?section=)
 * @param {{section?: string, values?: Record<string, any>} | null} [ctx.draft] what the draft policy kept
 * @param {(search: string) => void} ctx.replace puts the section in the address
 * @param {(path: string) => void} ctx.navigate
 * @param {string} ctx.back the feed's page, with the episode filters it last had
 * @returns {{title: string, heading: Element, page: Element, draft: Function, canLeave: Function, update: Function, unmount: Function}}
 */
export function mountFeedConfig(ctx) {
  const { api, states } = ctx;
  const { feedId } = ctx.params;

  let mounted = true;
  let section = readSection(ctx.search);
  /** @type {{fields: import("./feed-form.js").Field[], document: any, feed: any, folded: boolean, env: Map<string, string>, restart: string[]} | null} */
  let loaded = null;
  let initial = {}; // the values the feed was loaded as
  let errors = {};
  let saving = false;
  let conflict = false;
  let discarded = false;
  let library = null; // the feed as GET /api/v1/library has it
  let signatureFiles = [];
  /** @type {Map<string, import("./feed-fields.js").FieldEntry>} */
  const controls = new Map();

  // --- The page. ---

  const heading = h("h1", { tabindex: "-1" }, "Feed configuration");
  const selector = h("ps-publication-selector", { label: "Switch podcast" });
  selector.addEventListener("ps-select", (event) => event.detail.id !== feedId && ctx.navigate(href("feed-settings", { feedId: event.detail.id })));
  const status = h("div", { class: "ps-feed-config-status" });
  const notices = h("div", { class: "ps-feed-config-notices" });

  const tabs = h("ps-tabs", { label: "Configuration sections", orientation: "vertical" });
  tabs.tabs = TABS;
  tabs.selected = section;
  tabs.addEventListener("ps-tab-change", (event) => choose(event.detail.id));
  const titles = {};
  TABS.forEach((tab, index) => {
    titles[tab.id] = h("h2", { tabindex: "-1" }, tab.label);
    tabs.panel(tab.id).append(
      h("p", { class: "ps-eyebrow" }, `Section ${String(index + 1).padStart(2, "0")} / ${String(TABS.length).padStart(2, "0")}`),
      titles[tab.id],
      h("p", { class: "ps-muted" }, tab.intro),
    );
  });

  const changesLine = h("p", { class: "ps-feed-config-changes" }, "No unsaved changes");
  const discardButton = h("button", { type: "button", onclick: () => discard() }, "Discard");
  const checkButton = h("button", { type: "button", onclick: () => check() }, "Check");
  const saveButton = h("button", { type: "submit", class: "ps-primary" }, "Save changes");
  const bar = h("div", { class: "ps-feed-config-bar" }, changesLine, h("div", { class: "ps-feed-config-actions" }, discardButton, checkButton, saveButton));
  const resultHost = h("div", { class: "ps-feed-config-result" });
  const conflictHost = h("div", { class: "ps-feed-config-conflict" });
  const compareHost = h("div", { class: "ps-feed-config-compare" });

  const form = h("form", { novalidate: true, "aria-label": "Feed settings" }, notices, tabs, conflictHost, compareHost, resultHost, bar);
  const revisions = h("ps-revision-form", {}, form);
  revisions.addEventListener("ps-save", () => save());
  form.addEventListener("input", (event) => edited(event.target));
  form.addEventListener("change", (event) => edited(event.target));

  const art = h("ps-artwork-card", { subtitle: "Publication settings at a glance" });
  const facts = h("dl", { class: "ps-feed-config-facts" });
  const asideTitle = h("h2", { class: "ps-eyebrow", id: uid("fc-aside") }, "Effective configuration");
  const aside = h(
    "aside",
    { class: "ps-feed-config-preview", "aria-labelledby": asideTitle.id },
    asideTitle,
    art,
    facts,
    h(
      "div",
      { class: "ps-feed-config-safe" },
      h("p", {}, h("strong", {}, "Safe changes")),
      h("p", { class: "ps-muted" }, "The feed ID stays as it is. Keeping fewer episodes deletes older ones at the next update, and asks first. A new schedule applies as soon as it is saved."),
    ),
  );

  const confirm = h("ps-confirm");
  // Audio profiles sit above the Processing fields (drawFields appends the fields after them).
  const profiles = mountFeedProfiles({
    api,
    feedId,
    feed: () => loaded?.feed ?? {},
    dirty: () => dirty(),
    confirm,
    announce: (message) => states.announce(message),
    copied: () => reloadSaved(),
  });
  tabs.panel("processing").append(profiles.node);
  const body = h("div", { class: "ps-feed-config-body", hidden: true }, revisions, aside);
  const page = h(
    "div",
    { class: "ps-page ps-feed-config" },
    h(
      "header",
      { class: "ps-feed-config-head" },
      h("a", { class: "ps-feed-config-back", href: ctx.back }, h("span", { "aria-hidden": "true" }, "← "), "Back to podcast"),
      h("div", { class: "ps-feed-config-title" }, h("p", { class: "ps-eyebrow" }, "Library / Feed configuration"), heading, h("p", { class: "ps-muted" }, "Manage the source, production rules and publication settings.")),
      selector,
    ),
    status,
    body,
    confirm,
  );

  // --- Values. ---

  const fields = () => loaded?.fields ?? [];
  const values = () => formValues(form);
  const flat = (current = values()) => expandItems(fields(), current);
  const fieldOf = (name) => flat().find((field) => field.name === name) ?? fields().find((field) => field.name === name);
  const changes = (current = values()) => (loaded ? changedFields(initial, current, fields()) : []);
  const dirty = () => loaded !== null && !discarded && changes().length > 0;
  const title = () => text(readAt(loaded?.feed, "custom.title")) || library?.title || feedId;

  // --- Loading. ---

  async function load() {
    states.render(stateOf("loading"), { host: status });
    const [answer, libraryOutcome] = await Promise.all([loadConfiguration(api, "feeds cannot be changed here"), ctx.feeds.load()]);
    if (!mounted) return;
    if ("state" in answer) {
      if (answer.state) states.render(answer.state, { host: status, onAction: (action) => action === "retry" && load() });
      return;
    }
    const feeds = libraryOutcome?.ok ? (libraryOutcome.body?.feeds ?? []) : [];
    library = feeds.find((feed) => feed.id === feedId) ?? null;
    const built = withHookChoices(fieldsFor(answer.schema, SETTINGS), answer.snapshot.document);
    if (built.length === 0) {
      states.render(stateOf("failure", { message: "This server does not describe its feed options, so this feed cannot be changed here." }), { host: status });
      return;
    }
    const document = answer.snapshot.document ?? {};
    if (!Object.hasOwn(document.feeds ?? {}, feedId)) return notFound();
    const configured = Object.keys(document.feeds);
    selector.feeds = configured.map((id) => ({ id, title: feeds.find((feed) => feed.id === id)?.title || text(readAt(document.feeds[id], "custom.title")) || id }));
    selector.selected = feedId;
    adopt(built, answer.snapshot);
    drawFields(initial);
    const kept = ctx.draft?.values ? ctx.draft : null;
    if (kept) drawFields(overlay(initial, kept.values, Object.keys(kept.values)));
    status.replaceChildren();
    body.hidden = false;
    edited(null);
    select(kept?.section && TABS.some((tab) => tab.id === kept.section) ? kept.section : section, { focus: false });
    loadSignatureFiles();
    profiles.load();
  }

  // reloadSaved shows the saved settings again after something other than this form changed them.
  async function reloadSaved() {
    const answer = await latestConfiguration(api);
    if (!mounted || !("snapshot" in answer)) return;
    adopt(fields(), answer.snapshot);
    errors = {};
    drawFields(initial);
    edited(null);
    drawErrors();
  }

  // adopt takes a configuration snapshot as the one the form edits.
  function adopt(built, snapshot) {
    const document = snapshot.document ?? {};
    const { feed, folded } = canonicalFeed(document.feeds?.[feedId]);
    const env = new Map();
    for (const override of snapshot.env_overrides ?? []) {
      const path = Array.isArray(override?.path) ? override.path : [];
      if (path[0]?.toLowerCase() === "feeds" && path[1]?.toLowerCase() === feedId.toLowerCase()) env.set(path.slice(2).join(".").toLowerCase(), String(override.variable ?? ""));
    }
    loaded = { fields: built, document, feed, folded, env, restart: Array.isArray(snapshot.pending_restart) ? snapshot.pending_restart : [] };
    revisions.baseRevision = snapshot.version ?? "";
    initial = valuesOf(feed, built);
    heading.textContent = title();
    drawNotices();
  }

  function notFound() {
    heading.textContent = "Feed not found";
    const missing = stateOf("empty", {
      heading: "There is no feed at this address",
      message: `The configuration has no feed with the ID “${feedId}”. It may have been removed, or the address may be mistyped.`,
      action: "Go to the Library",
    });
    states.render(missing, { host: status, onAction: () => ctx.navigate(href("library")) });
  }

  async function loadSignatureFiles() {
    const outcome = await api.request(SIGNATURES(feedId));
    if (!mounted || !outcome.ok) return; // suggestions only: without them the field is plain text
    signatureFiles = (outcome.body?.files ?? []).map((file) => String(file?.name ?? "")).filter(Boolean);
    drawSuggestions();
  }

  const suggestions = h("datalist", { id: uid("fc-signatures") });
  function drawSuggestions() {
    suggestions.replaceChildren(...signatureFiles.map((name) => h("option", { value: name })));
  }

  function drawNotices() {
    const lines = [];
    if (loaded.restart.length) lines.push(["warning", `Saved changes to ${loaded.restart.map((name) => `[${name}]`).join(", ")} take effect after Podsync restarts. Feed settings apply as soon as they are saved.`]);
    if (loaded.folded) lines.push(["info", "This feed's table uses older option names (feed_custom, sponsorBlockEnabled or sponsorBlockCategories). They are shown here under their current names, and saving writes them that way, with the same effect."]);
    notices.replaceChildren(...lines.map(([tone, message]) => h("ps-notice", { kind: "banner", tone, message })));
  }

  // --- Drawing the fields. ---

  // drawFields draws every section's fields with these values.
  function drawFields(shownValues) {
    controls.clear();
    for (const tab of TABS) {
      const panel = tabs.panel(tab.id);
      panel.querySelectorAll(".ps-feed-config-fields").forEach((node) => node.remove());
      const host = h("div", { class: "ps-feed-config-fields" });
      const note = sectionNote(tab.id);
      if (note) host.append(note);
      let groupHost = host;
      let group = null;
      const mine = fields().filter((field) => field.step === tab.id);
      const placed = new Set();
      for (const field of mine) {
        if (placed.has(field.name)) continue;
        if ((field.group ?? null) !== group) {
          group = field.group ?? null;
          groupHost = group ? h("section", { class: "ps-feed-config-group", "data-group": group }, h("h3", {}, GROUPS[group])) : host;
          if (group) host.append(groupHost);
        }
        const row = ROWS.find((names) => names.includes(field.name));
        const members = row ? mine.filter((other) => row.includes(other.name) && (other.group ?? null) === group) : [field];
        members.forEach((member) => placed.add(member.name));
        const nodes = members.map((member) => (member.control === "items" ? itemsNode(member, shownValues) : fieldNode(member)));
        groupHost.append(nodes.length > 1 ? h("div", { class: "ps-field-row" }, nodes) : nodes[0]);
      }
      host.append(suggestions);
      panel.append(host);
    }
    setValues(shownValues);
    const keep = controls.get("clean.keep_last")?.control;
    keep?.setAttribute("placeholder", keepDefault());
  }

  function sectionNote(id) {
    const message = {
      schedule: `Set an interval or a cron schedule, not both. Leave Episodes to keep empty to follow the server's setting (${keepDefault().replace("Server setting: ", "")}). Keeping fewer deletes older episodes at the next update.`,
      processing: "These apply to episodes downloaded from now on. Episodes already downloaded change only when they are reprocessed.",
      advanced: "Hooks run on the Podsync host with its permissions. They can only be chosen from the commands the deployment allows in [[hooks.allow]].",
    }[id];
    return message ? h("p", { class: "ps-feed-config-note" }, message) : null;
  }

  function keepDefault() {
    const keep = loaded?.document?.cleanup?.keep_last;
    return Number.isInteger(keep) && keep > 0 ? `Server setting: ${keep}` : "Server setting: keep every episode";
  }

  function fieldNode(field, name = field.name) {
    const id = `fc-${name.replace(/[^A-Za-z0-9]/g, "-")}`;
    const variable = loaded.env.get(name.toLowerCase());
    const envNote = variable ? h("p", { class: "ps-feed-config-env", id: `${id}-env` }, `Set by ${variable}. The environment variable wins over the saved setting, so this cannot be changed here; remove the variable to manage it here.`) : null;
    const secretSet = field.secret && readAt(loaded.feed, name) !== undefined;
    const entry = drawField(field, {
      id,
      name,
      notes: envNote ? [envNote.id] : [],
      disabled: Boolean(variable) || Boolean(field.fileOnly),
      placeholder: secretSet ? "Set (hidden). Type a new value to replace it." : field.placeholder,
    });
    if (envNote) entry.wrap.append(envNote);
    if (/^signature_rules\.\d+\.file$/.test(name)) entry.control.setAttribute("list", suggestions.id);
    controls.set(name, entry);
    return entry.wrap;
  }

  // itemsNode draws a list of tables: one fieldset per entry, with Move up, Move down and Remove,
  // and Add at the end.
  function itemsNode(field, shownValues) {
    const list = h("ol", { class: "ps-feed-config-entries" });
    // A hook list offers only the allow-list's names, and none at all when the list is empty.
    const hooks = field.hookChoices !== undefined;
    const add =
      hooks && field.hookChoices === 0
        ? h("p", { class: "ps-muted" }, "No hooks are allowed. An administrator adds commands to [[hooks.allow]] in the configuration file.")
        : h("button", { type: "button", onclick: () => changeItems(field, (entries) => [...entries, {}], { focus: "new" }) }, `Add ${field.itemLabel.toLowerCase()}`);
    const count = itemCount(shownValues, field.name);
    for (let index = 0; index < count; index++) {
      const n = index + 1;
      const name = `${field.itemLabel} ${n}`;
      // A hook with a command was written in the configuration file: shown read-only, kept as is.
      const fromFile = hooks && text(shownValues[`${field.name}.${index}.command`]) !== "";
      const item = hooks ? field.item.filter((option) => Boolean(option.fileOnly) === fromFile) : field.item;
      const options = item.map((option) => ({ ...option, name: `${field.name}.${index}.${option.name}` }));
      const placed = new Set();
      const nodes = fromFile ? [h("p", { class: "ps-field-help" }, "Written in the configuration file. It can be moved or removed here, not changed.")] : [];
      for (const option of item) {
        if (placed.has(option.name)) continue;
        const row = ROWS.find((names) => names.includes(option.name));
        const members = row ? item.filter((other) => row.includes(other.name)) : [option];
        members.forEach((member) => placed.add(member.name));
        const drawn = members.map((member) => fieldNode(options.find((o) => o.name === `${field.name}.${index}.${member.name}`), `${field.name}.${index}.${member.name}`));
        nodes.push(drawn.length > 1 ? h("div", { class: "ps-field-row" }, drawn) : drawn[0]);
      }
      const move = (delta) => (entries) => {
        const next = entries.slice();
        [next[index], next[index + delta]] = [next[index + delta], next[index]];
        return next;
      };
      list.append(
        h(
          "li",
          {},
          h(
            "fieldset",
            { class: "ps-feed-config-entry", "data-entry": `${field.name}.${index}` },
            h("legend", {}, name),
            nodes,
            h(
              "div",
              { class: "ps-feed-config-entry-actions" },
              index > 0 && h("button", { type: "button", "data-action": "up", "aria-label": `Move ${name} up`, onclick: () => changeItems(field, move(-1), { focus: `up-${index - 1}` }) }, "Move up"),
              index < count - 1 && h("button", { type: "button", "data-action": "down", "aria-label": `Move ${name} down`, onclick: () => changeItems(field, move(1), { focus: `down-${index + 1}` }) }, "Move down"),
              h("button", { type: "button", "data-action": "remove", "aria-label": `Remove ${name}`, onclick: () => changeItems(field, (entries) => entries.filter((_, at) => at !== index), { focus: `removed-${index}` }) }, "Remove"),
            ),
          ),
        ),
      );
    }
    return h(
      "fieldset",
      { class: "ps-feed-config-items", "data-field": field.name },
      h("legend", {}, field.label),
      field.help && h("p", { class: "ps-field-help" }, field.help),
      count ? list : h("p", { class: "ps-muted" }, "None yet."),
      add,
    );
  }

  // changeItems adds, removes or moves entries of a list, then draws the fields again with focus
  // on what the user will want next.
  function changeItems(field, change, { focus }) {
    const current = values();
    const count = itemCount(current, field.name);
    const entries = Array.from({ length: count }, (_, index) =>
      Object.fromEntries(field.item.map((option) => [option.name, current[`${field.name}.${index}.${option.name}`] ?? ""])),
    );
    const next = change(entries);
    const without = Object.fromEntries(Object.entries(current).filter(([name]) => !name.startsWith(`${field.name}.`)));
    next.forEach((entry, index) => {
      for (const option of field.item) without[`${field.name}.${index}.${option.name}`] = entry[option.name] ?? (option.control === "select" ? (option.options?.[0]?.[0] ?? "") : "");
    });
    // Errors belong to fields by name, which the entries' new order would scramble.
    errors = Object.fromEntries(Object.entries(errors).filter(([name]) => !name.startsWith(`${field.name}.`)));
    drawFields(without);
    edited(null);
    const [kind, at] = focus.split("-");
    const fieldset = (index) => page.querySelector(`[data-entry="${field.name}.${index}"]`);
    let target = null;
    if (kind === "new") target = fieldset(next.length - 1)?.querySelector("input, select, textarea");
    else if (kind === "up" || kind === "down") target = fieldset(Number(at))?.querySelector(`[data-action="${kind}"]`) ?? fieldset(Number(at))?.querySelector("[data-action]");
    else target = fieldset(Math.min(Number(at), next.length - 1))?.querySelector('[data-action="remove"]');
    (target ?? page.querySelector(`[data-field="${field.name}"] > button`))?.focus();
    states.announce(kind === "new" ? `${field.itemLabel} ${next.length} added.` : kind === "removed" ? `${field.itemLabel} removed.` : `${field.itemLabel} moved.`);
  }

  // setValues puts values in the controls. A choice the file holds that the list does not offer
  // is added, so loading never changes it.
  function setValues(shownValues) {
    for (const [name, { control }] of controls) {
      const value = shownValues[name];
      if (control.getAttribute("type") === "checkbox") control.checked = value === true;
      else if (control.localName === "select") {
        const wanted = typeof value === "string" ? value : "";
        if (![...control.querySelectorAll("option")].some((option) => option.value === wanted)) control.append(h("option", { value: wanted }, `${wanted} (as saved)`));
        control.value = wanted;
      } else control.value = typeof value === "string" ? value : "";
    }
  }

  // overlay is base with the named fields taken from top: a list's entries are taken whole.
  function overlay(base, top, names) {
    const lists = fields().filter((field) => field.control === "items" && names.some((name) => name === field.name || name.startsWith(`${field.name}.`)));
    const out = Object.fromEntries(Object.entries(base).filter(([name]) => !lists.some((field) => name.startsWith(`${field.name}.`))));
    for (const field of lists) for (const [name, value] of Object.entries(top)) if (name.startsWith(`${field.name}.`)) out[name] = value;
    for (const name of names) if (!lists.some((field) => name.startsWith(`${field.name}.`)) && Object.hasOwn(top, name)) out[name] = top[name];
    return out;
  }

  // --- Reacting to input. ---

  function edited(target) {
    if (!loaded) return;
    const name = target?.getAttribute?.("name");
    if (name && errors[name]) recheck(name);
    const current = values();
    for (const field of fields()) {
      const entry = controls.get(field.name);
      if (entry) entry.wrap.hidden = !shown(field, current);
    }
    for (const node of page.querySelectorAll('[data-group="custom_format"]')) node.hidden = current.format !== "custom";
    const changed = changes(current);
    changesLine.textContent = changed.length ? `Unsaved changes: ${changed.map((field) => field.label).join(", ")}` : "No unsaved changes";
    changesLine.classList.toggle("is-dirty", changed.length > 0);
    drawFacts(current);
  }

  function recheck(name) {
    const field = fieldOf(name);
    const found = validate(field?.step, values(), flat(), {});
    errors = { ...errors };
    if (found[name]) errors[name] = found[name];
    else delete errors[name];
    drawErrors();
  }

  function drawErrors() {
    for (const [name, entry] of controls) showError(entry, errors[name] ?? "");
    tabs.invalid = [...new Set(Object.keys(errors).map((name) => fieldOf(name)?.step).filter(Boolean))];
  }

  // --- Sections. ---

  function select(id, { focus }) {
    section = id;
    tabs.selected = id;
    // On a narrow screen the sections scroll sideways; keep the chosen one in sight.
    tabs.querySelector('[role="tab"][aria-selected="true"]')?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    if (sectionSearch(id) !== (ctx.search ?? "") || focus) ctx.replace(sectionSearch(id));
    if (focus) titles[id].focus();
  }

  function choose(id) {
    section = id;
    ctx.replace(sectionSearch(id));
  }

  function follow(search) {
    if (loaded) select(readSection(search), { focus: false });
  }

  // focusFirstError shows the first section with a problem and focuses its first field.
  function focusFirstError() {
    const order = flat();
    const first = TABS.flatMap((tab) => order.filter((field) => field.step === tab.id)).find((field) => errors[field.name] && !controls.get(field.name)?.wrap.hidden);
    if (!first) return;
    select(first.step, { focus: false });
    controls.get(first.name)?.control.focus();
  }

  // --- The summary beside the form. ---

  function drawFacts(current) {
    const label = (name) => optionLabel(fieldOf(name), current[name]);
    const keep = String(current["clean.keep_last"] ?? "").trim();
    const schedule = current.schedule_mode === "cron" ? `Cron ${String(current.cron_schedule ?? "").trim() || "not set"}` : label("update_period");
    art.heading = String(current["custom.title"] ?? "").trim() || library?.title || feedId;
    art.src = library?.artwork_url ?? "";
    const rows = [
      ["Output", `${current.format || "video"} · ${current.quality || "high"}`],
      ["Schedule", schedule],
      ["Retention", keep ? `Keep ${keep}${keep === "0" ? " (every episode)" : ""}` : keepDefault()],
      ["Directory indexing", current.private_feed ? "Asked not to index" : "Allowed"],
      ["OPML", current.opml ? "Included" : "Not included"],
    ];
    if (library?.schedule) rows.push(["Running now", describeSchedule(library.schedule)]);
    if (library?.next_run) rows.push(["Next update", h("time", { datetime: library.next_run }, dateTime.format(new Date(library.next_run)))]);
    facts.replaceChildren(...rows.flatMap(([name, value]) => [h("dt", {}, name), h("dd", {}, value)]));
  }

  // --- Checking, saving, conflicts. ---

  // problems checks every section before the server does and shows what it finds.
  function problems() {
    const current = values();
    const found = {};
    for (const tab of TABS) Object.assign(found, validate(tab.id, current, flat(current), {}));
    errors = found;
    drawErrors();
    return Object.keys(found).length;
  }

  const documentNow = () => withFeed(loaded.document, feedId, applyChanges(loaded.feed, initial, values(), fields()));

  // showIssues puts the server's issues next to their fields and the rest above the bar.
  function showIssues(issues) {
    const placed = placeIssues(issues, feedId, flat());
    errors = { ...errors, ...placed.fields };
    drawErrors();
    if (placed.other.length) states.render(stateOf("failure", { message: `Podsync found problems in the configuration: ${placed.other.join(" ")}` }), { host: resultHost });
    focusFirstError();
    return Object.keys(placed.fields).length + placed.other.length;
  }

  async function check() {
    resultHost.replaceChildren();
    const count = problems();
    if (count) {
      focusFirstError();
      states.announce(`${plural(count, "field")} ${count === 1 ? "needs" : "need"} attention.`);
      return;
    }
    const outcome = await api.request(VALIDATE_PATH, { method: "POST", body: { document: documentNow(), version: revisions.baseRevision } });
    if (!mounted || outcome.status === 401) return;
    if (!outcome.ok || !outcome.body) {
      const message = outcome.status === 0 ? "Podsync could not be reached to check the settings." : "Podsync could not check the settings.";
      states.render(stateOf("failure", { message, retryable: true }), { host: resultHost, onAction: (action) => action === "retry" && check() });
      return;
    }
    const result = outcome.body;
    if (result.valid === false) {
      const found = showIssues(result.errors);
      states.announce(`Podsync found ${plural(found, "problem")}. Nothing was saved.`);
      return;
    }
    const later = Array.isArray(result.restart_required) ? result.restart_required : [];
    const message = later.length ? `The settings are valid. Saving would need a restart for: ${later.join(", ")}.` : "The settings are valid. Nothing is saved until you choose Save changes.";
    resultHost.replaceChildren(h("p", { class: "ps-feed-config-ok" }, message));
    states.announce(message);
  }

  // consent asks before a save that deletes episodes.
  async function consent(current) {
    const drop = retentionDrop(initial, current, loaded);
    if (drop) {
      const kept = drop.from === Infinity ? "every episode" : `its newest ${drop.from}`;
      const impact = `${title()} keeps ${kept} now. After its next update it keeps only its newest ${drop.to}, and Podsync deletes the older episodes from storage.`;
      const { answer } = states.render(stateOf("destructive", { action: "Keep fewer episodes", impact }));
      if (!(await answer)) return false;
    }
    return true;
  }

  async function save() {
    if (saving || !loaded) return;
    if (conflict) {
      conflictHost.querySelector("button")?.focus();
      states.announce("A newer configuration exists. Compare it before saving again.");
      return;
    }
    resultHost.replaceChildren();
    const count = problems();
    if (count) {
      focusFirstError();
      states.announce(`${plural(count, "field")} ${count === 1 ? "needs" : "need"} attention. Nothing was saved.`);
      return;
    }
    const current = values();
    if (changes(current).length === 0) {
      states.announce("There are no changes to save.");
      return;
    }
    if (!(await consent(current)) || !mounted) {
      if (mounted) states.announce("Nothing was saved.");
      return;
    }
    const moved = scheduleChanged(initial, current, fields());
    const document = documentNow();
    saving = true;
    saveButton.disabled = true;
    saveButton.textContent = "Saving…";
    const outcome = await api.request(CONFIG_PATH, { method: "PUT", body: { document, version: revisions.baseRevision } });
    saving = false;
    if (!mounted) return;
    saveButton.disabled = false;
    saveButton.textContent = "Save changes";
    if (outcome.status === 401) return;
    if (outcome.ok) return saved(outcome.body ?? {}, document, moved);
    if (outcome.status === 422) {
      const found = showIssues(outcome.body?.validation?.errors);
      states.announce(`Nothing was saved. Podsync found ${plural(found, "problem")}.`);
      return;
    }
    if (outcome.status === 409) {
      conflict = true;
      states.render(conflictState(outcome, revisions.baseRevision), { host: conflictHost, onAction: (action) => action === "review" && compare() });
      return;
    }
    const state = saveFailure(outcome, "Nothing was saved, and your changes are still here.");
    if (state) states.render(state, { host: resultHost, onAction: (action) => action === "retry" && save() });
  }

  async function saved(result, document, moved) {
    const answer = await latestConfiguration(api);
    if (!mounted) return;
    const snapshot = "snapshot" in answer ? answer.snapshot : { ...result, document, env_overrides: [], pending_restart: result.pending_restart };
    adopt(fields(), { ...snapshot, version: snapshot.version || result.version });
    errors = {};
    drawFields(initial);
    edited(null);
    drawErrors();
    states.render(stateOf("success", { message: `Saved the settings of ${title()}.` }));
    const lines = [];
    if (result.reload_error) lines.push(h("p", { class: "ps-feed-config-warning" }, `The file was saved, but Podsync could not apply all of it yet: ${result.reload_error}`));
    const later = Array.isArray(result.pending_restart) ? result.pending_restart : [];
    if (later.length) lines.push(h("p", { class: "ps-feed-config-warning" }, `Restart Podsync to apply the saved changes to: ${later.join(", ")}. Everything else is already applied.`));
    if (moved) {
      const outcome = await ctx.feeds.load();
      if (!mounted) return;
      library = outcome?.ok ? (outcome.body?.feeds?.find((feed) => feed.id === feedId) ?? library) : library;
      const next = library?.next_run ? ` Next update: ${dateTime.format(new Date(library.next_run))}.` : "";
      const line = `The new schedule is live: ${describeSchedule(library?.schedule)}.${next}`;
      lines.push(h("p", { class: "ps-feed-config-ok" }, line));
      states.announce(line);
      drawFacts(values());
    }
    resultHost.replaceChildren(...lines);
  }

  // compare shows the draft's changes beside the newer file's values for the same options.
  async function compare() {
    states.render(stateOf("loading"), { host: compareHost });
    const answer = await latestConfiguration(api);
    if (!mounted) return;
    if ("state" in answer) {
      if (answer.state) states.render(answer.state, { host: compareHost, onAction: (action) => action === "retry" && compare() });
      return;
    }
    const latest = answer.snapshot;
    const current = values();
    const changed = changes(current);
    const mine = { title: `Your draft, not saved (based on revision ${short(revisions.baseRevision)})`, lines: changed.map((field) => `${field.label}: ${describe(field, current)}`) };
    if (!Object.hasOwn(latest.document?.feeds ?? {}, feedId)) {
      compareHost.replaceChildren(
        comparison(mine, { title: `On the server now (revision ${short(latest.version)})`, lines: [`The feed ${feedId} is no longer in the configuration.`] }, { label: "Go to the Library", onClick: () => ctx.navigate(href("library")) }),
      );
      return;
    }
    const theirs = valuesOf(canonicalFeed(latest.document.feeds[feedId]).feed, fields());
    const alsoChanged = changedFields(initial, theirs, fields()).filter((field) => !changed.includes(field));
    compareHost.replaceChildren(
      comparison(
        mine,
        {
          title: `On the server now (revision ${short(latest.version)})`,
          lines: [
            ...changed.map((field) => `${field.label}: ${describe(field, theirs)}`),
            alsoChanged.length ? `Also changed there: ${alsoChanged.map((field) => field.label).join(", ")}` : "Nothing else changed in this feed",
          ],
        },
        { label: "Apply my changes to the newer version", onClick: () => rebase(latest, theirs, current, changed) },
      ),
    );
  }

  // rebase puts the draft's changes on top of the newer file: the user checks and saves again.
  function rebase(latest, theirs, current, changed) {
    adopt(fields(), latest);
    drawFields(overlay(theirs, current, changed.map((field) => field.name)));
    conflict = false;
    conflictHost.replaceChildren();
    compareHost.replaceChildren();
    edited(null);
    titles[section].focus();
    states.announce(`Your changes now build on revision ${short(latest.version)}. Check them and save again.`);
  }

  function describe(field, shownValues) {
    if (field.control === "items") return plural(itemCount(shownValues, field.name), "entry", "entries");
    if (field.control === "checkbox") return shownValues[field.name] === true ? "On" : "Off";
    if (field.secret) return text(shownValues[field.name]) ? "Replaced" : "Unchanged";
    const value = field.control === "select" ? optionLabel(field, shownValues[field.name]) : text(shownValues[field.name]).split("\n").join(", ");
    return value || "Not set";
  }

  async function discard() {
    if (!dirty()) {
      states.announce("There are no changes to discard.");
      return;
    }
    const yes = await confirm.open({
      title: "Discard your changes?",
      message: "The fields go back to the saved settings. Nothing is saved.",
      confirmLabel: "Discard changes",
      cancelLabel: "Keep editing",
      destructive: true,
    });
    if (!yes || !mounted) return;
    errors = {};
    drawFields(initial);
    drawErrors();
    edited(null);
    resultHost.replaceChildren();
    states.announce("Your changes were discarded.");
  }

  // --- The view. ---

  if (ctx.role !== ADMINISTRATOR) {
    states.render(stateOf("permission", { message: "Only an administrator can change a feed's settings." }), { host: status });
  } else {
    load();
  }

  return {
    title: "Feed configuration",
    heading,
    page,
    // A draft keeps the section and every value but secrets, while there are unsaved changes.
    draft: () => (dirty() ? { eligible: true, sensitive: false, value: { section, values: draftValue(values(), flat()) } } : null),
    canLeave() {
      if (!dirty()) return true;
      const { answer } = states.render(stateOf("dirty", { message: "Your changes to this feed have not been saved." }));
      return answer.then((leave) => {
        if (leave) discarded = true;
        return leave;
      });
    },
    update: follow,
    unmount() {
      mounted = false;
      confirm.close();
    },
  };
}

function text(value) {
  return typeof value === "string" ? value.trim() : "";
}
