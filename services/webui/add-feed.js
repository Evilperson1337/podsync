// The Add feed workspace (/app/feeds/new): a new feed in steps. Source (the address, checked by
// GET /api/feed-url, and the feed ID), Metadata (the podcast's identity), Settings (output,
// schedule, retention, filters), Review (what will be written, checked by
// POST /api/config/validate), then the save (PUT /api/config with the revision it was based on) and
// Processing (the first update, POST /api/feeds/{id}/update, followed by operations.js).
//
// Until feeds move into the management store (P4-7) the configuration file owns them, so this
// saves through the same configuration API as the old settings editor. The step is in the address
// (?step=), so Back, Forward and a reload land on it; the typed values are a draft (drafts.js)
// with no secret in it. Leaving with unsaved input asks first (canLeave).
//
// Outcomes go through fromOutcome or stateOf to the shared renderer (docs/ui/states.md). The fields
// and checks are feed-form.js; the step order is add-feed-steps.js. See docs/ui/workspaces.md.
//
// Administrator-only: the whole workspace (the route is for administrators, and the server refuses
// the configuration API to anyone else).
import { h, uid } from "./components/base.js";
import "./components/artwork-card.js";
import "./components/progress.js";
import "./components/steps.js";
import { formValues } from "./components/revision-form.js";
import { fromOutcome, stateOf } from "./states.js";
import { ADMINISTRATOR, href } from "./routes.js";
import { STEPS, next, previous, reachable, readStep, stepIndex, stepOf, stepSearch } from "./add-feed-steps.js";
import {
  blankValues,
  describeCheck,
  draftValue,
  existingFeeds,
  feedAddress,
  feedDocument,
  feedSection,
  fieldsFor,
  optionLabel,
  placeIssues,
  shown,
  slugFor,
  sourceUser,
  validate,
  withFeed,
} from "./feed-form.js";
import { providerLabel } from "./library.js";

const CONFIG_PATH = "/api/config";
const SCHEMA_PATH = "/api/schema";
const VALIDATE_PATH = "/api/config/validate";

// What each step's section says. Processing is outside the form: it follows the save.
const COPY = {
  source: { title: "Find your source", intro: "Turn a channel or playlist into a podcast." },
  metadata: { title: "Give it an identity", intro: "Podsync takes the title, author, description and artwork from the source. Fill these in only to replace them." },
  settings: { title: "Make it yours", intro: "Choose the output, how often to look for episodes, and what to keep." },
  review: { title: "Ready to save?", intro: "Check the new feed. Saving adds it to the configuration file and starts its first update." },
  processing: { title: "The first update", intro: "" },
};

const GROUPS = { more: "Additional podcast metadata", filters: "Episode filters and ordering" };

// Fields drawn side by side on wide screens.
const ROWS = [
  ["format", "quality"],
  ["schedule_mode", "update_period", "cron_schedule"],
  ["page_size", "clean.keep_last"],
  ["custom.category", "custom.lang"],
  ["filters.title", "filters.not_title"],
  ["filters.description", "filters.not_description"],
  ["filters.min_duration", "filters.max_duration"],
  ["filters.min_age", "filters.max_age"],
];

// A revision is a content hash; its first characters are enough to tell two apart.
const short = (revision) => String(revision ?? "").slice(0, 12);
const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
const stable = (values) => JSON.stringify(Object.entries(values).sort(([a], [b]) => (a < b ? -1 : 1)));

/**
 * mountAddFeed draws Add feed and starts loading what it needs.
 * @param {object} ctx
 * @param {{request: Function}} ctx.api
 * @param {{render: Function, clear: Function, announce: Function}} ctx.states the shared renderer
 * @param {{track: Function, onFinish: Function, list?: Function}} ctx.operations
 * @param {{load: Function}} ctx.feeds
 * @param {string} ctx.role
 * @param {string} ctx.search the query the page was opened with (?step=)
 * @param {{step?: string, values?: Record<string, any>} | null} [ctx.draft] what the draft policy kept
 * @param {(search: string) => void} ctx.push puts a step in the address as a new history entry
 * @param {(search: string) => void} ctx.replace corrects the address without a new entry
 * @param {(path: string) => void} ctx.navigate
 * @param {number} [ctx.checkDelay] milliseconds of quiet before the source address is checked
 * @returns {{title: string, heading: Element, page: Element, draft: Function, canLeave: Function, update: Function, unmount: Function}}
 */
export function mountAddFeed(ctx) {
  const { api, states } = ctx;
  const checkDelay = ctx.checkDelay ?? 400;
  const requested = readStep(ctx.search);

  let mounted = true;
  let step = "source";
  /** @type {{fields: import("./feed-form.js").Field[], document: any, format: string, existing: {id: string, url: string}[]} | null} */
  let loaded = null;
  let initial = "";
  /** @type {import("./feed-form.js").SourceCheck | null} */
  let check = null;
  let checking = null; // {controller, promise} of the check in flight
  let checkTimer = null;
  let idTouched = false;
  /** @type {Record<string, string>} */
  let errors = {};
  let saved = null; // {id, title} once the feed is in the configuration file
  let saving = false;
  let conflict = false; // a 409 is not resolved yet
  let discarded = false;
  let run = null; // {id, state, error} the first update, as the operation center reported it
  const updateIds = new Set();
  /** @type {Map<string, {wrap: Element, control: Element, error: Element, help: Element | null}>} */
  const controls = new Map();

  // --- The page. Everything is there from the start; loading fills it in. ---

  const heading = h("h1", { tabindex: "-1" }, "Create a podcast");
  const status = h("div", { class: "ps-add-feed-status" });
  const stepList = h("ps-steps", { label: "Add feed steps" });
  stepList.steps = STEPS;
  stepList.addEventListener("ps-step-select", (event) => open(event.detail.id));

  const sections = Object.fromEntries(
    STEPS.map(({ id }) => {
      const title = h("h2", { tabindex: "-1", id: uid("af-step") }, COPY[id].title);
      const number = String(stepIndex(id) + 1).padStart(2, "0");
      const section = h(
        "section",
        { class: "ps-add-feed-step", "data-step": id, hidden: true, "aria-labelledby": title.id },
        h("p", { class: "ps-eyebrow" }, `${number} / ${stepOf(id).label}`),
        title,
        COPY[id].intro && h("p", { class: "ps-muted" }, COPY[id].intro),
      );
      return [id, { section, title }];
    }),
  );

  const checkLine = h("p", { class: "ps-add-feed-check", id: uid("af-check") });
  const duplicate = h("div", { class: "ps-add-feed-duplicate tone-warning", hidden: true }, h("p", { class: "ps-add-feed-duplicate-text" }));

  const summary = h("dl", { class: "ps-add-feed-summary" });
  const reviewIssues = h("div", { class: "ps-add-feed-issues" });
  const fileView = h("details", { class: "ps-add-feed-file", hidden: true }, h("summary", {}, "What is written to the configuration file"), h("pre", {}));
  const restart = h("p", { class: "ps-muted", hidden: true });
  const conflictHost = h("div", { class: "ps-add-feed-conflict" });
  const compareHost = h("div", { class: "ps-add-feed-compare" });
  const saveResult = h("div", { class: "ps-add-feed-save-result" });
  sections.review.section.append(summary, reviewIssues, restart, fileView, conflictHost, compareHost, saveResult);

  const backButton = h("button", { type: "button", onclick: () => back() }, "← Back");
  const position = h("p", { class: "ps-add-feed-position" });
  const nextButton = h("button", { type: "submit", class: "ps-primary" }, "Continue →");
  const footer = h("div", { class: "ps-add-feed-nav" }, backButton, position, nextButton);

  const form = h(
    "form",
    { novalidate: true, "aria-label": "New feed" },
    STEPS.filter(({ id }) => id !== "processing").map(({ id }) => sections[id].section),
    footer,
  );
  const revisions = h("ps-revision-form", {}, form);
  revisions.addEventListener("ps-save", () => (step === "review" ? save() : forward()));
  form.addEventListener("input", (event) => edited(event.target));
  form.addEventListener("change", (event) => edited(event.target));

  const savedLine = h("p", {});
  const reloadWarning = h("p", { class: "ps-add-feed-warning", hidden: true });
  const updateHost = h("div", { class: "ps-add-feed-update" });
  const openPodcast = h("a", { class: "ps-button-link ps-primary", href: href("library") }, "Open podcast");
  sections.processing.section.append(
    savedLine,
    reloadWarning,
    updateHost,
    h("div", { class: "ps-state-actions" }, openPodcast, h("a", { class: "ps-button-link", href: href("add-feed") }, "Add another feed")),
  );

  const art = h("ps-artwork-card");
  const preview = h("dl", { class: "ps-add-feed-facts" });
  const previewTitle = h("h2", { class: "ps-eyebrow", id: uid("af-preview") }, "Publication preview");
  const aside = h("aside", { class: "ps-add-feed-preview", "aria-labelledby": previewTitle.id }, previewTitle, art, preview);

  const body = h("div", { class: "ps-add-feed-body", hidden: true }, stepList, h("div", { class: "ps-add-feed-main" }, revisions, sections.processing.section), aside);
  const page = h(
    "div",
    { class: "ps-page ps-add-feed" },
    h("header", { class: "ps-add-feed-head" }, h("p", { class: "ps-eyebrow" }, "Library / New feed"), heading, h("p", { class: "ps-muted" }, "Bring a source into your collection, on your terms.")),
    status,
    body,
  );

  // --- Values. ---

  const fields = () => loaded?.fields ?? [];
  const fieldOf = (name) => fields().find((field) => field.name === name);
  const values = () => formValues(form);
  const context = () => ({ existing: loaded?.existing ?? [], check });
  const fails = (id) => Object.keys(validate(id, values(), fields(), context())).length > 0;
  const dirty = () => loaded !== null && !saved && !discarded && stable(values()) !== initial;

  function setValues(kept) {
    for (const [name, value] of Object.entries(kept ?? {})) {
      const control = controls.get(name)?.control;
      if (!control) continue;
      if (control.getAttribute("type") === "checkbox") control.checked = value === true;
      else if (typeof value === "string") control.value = value;
    }
  }

  // --- Loading. ---

  async function load() {
    states.render(stateOf("loading"), { host: status });
    const [schema, config] = await Promise.all([api.request(SCHEMA_PATH), api.request(CONFIG_PATH)]);
    if (!mounted) return;
    for (const outcome of [schema, config]) {
      if (outcome.status === 401) return; // the shell ends the session
      let state;
      if (outcome.status === 0) state = stateOf("failure", { message: "Podsync could not be reached.", retryable: true });
      else if (outcome === config && outcome.status === 404) {
        state = stateOf("failure", { message: "This server does not let the interface change its configuration, so feeds cannot be added here." });
      } else state = fromOutcome(outcome);
      if (state) {
        states.render(state, { host: status, onAction: (action) => action === "retry" && load() });
        return;
      }
    }
    const built = fieldsFor(schema.body);
    if (built.length === 0) {
      states.render(stateOf("failure", { message: "This server does not describe its feed options, so feeds cannot be added here." }), { host: status });
      return;
    }
    await build(built, config.body);
  }

  async function build(built, snapshot) {
    loaded = { fields: built, document: snapshot?.document ?? {}, format: snapshot?.format ?? "", existing: existingFeeds(snapshot?.document) };
    revisions.baseRevision = snapshot?.version ?? "";
    drawFields();
    initial = stable(values());
    status.replaceChildren();
    body.hidden = false;

    if (requested.step === "processing" && requested.feedId && !ctx.draft) {
      await reopen(requested.feedId);
      return;
    }
    const kept = ctx.draft?.values ? ctx.draft : null;
    if (kept) {
      setValues(kept.values);
      idTouched = Boolean(kept.values.id);
    }
    edited(null);
    if (values().url.trim()) await ensureCheck();
    if (!mounted) return;
    const target = reachable(kept?.step ?? requested.step, { saved: false, fails });
    if (stepSearch(target) !== ctx.search) ctx.replace(stepSearch(target));
    // The router has put focus on the page's heading; the first step does not take it.
    show(target, { focus: false });
  }

  // reopen is Processing after a reload: the save happened on the page that was left, so all
  // that is known is the feed's ID. The Library says whether it is there.
  async function reopen(feedId) {
    const outcome = await ctx.feeds.load();
    if (!mounted) return;
    const feed = outcome.ok ? outcome.body?.feeds?.find((item) => item.id === feedId) : null;
    if (!feed) {
      ctx.replace(stepSearch("source"));
      edited(null);
      show("source", { focus: false });
      return;
    }
    saved = { id: feedId, title: feed.title || feedId };
    savedLine.textContent = `“${saved.title}” is saved in the configuration file as ${feedId}.`;
    openPodcast.setAttribute("href", href("feed", { feedId }));
    updateHost.replaceChildren(h("p", { class: "ps-muted" }, "Its updates show in the operations list and on its page."));
    show("processing", { focus: false });
  }

  // --- Drawing the fields. ---

  function drawFields() {
    controls.clear();
    for (const { id } of STEPS) {
      if (id === "review" || id === "processing") continue;
      const { section } = sections[id];
      const mine = fields().filter((field) => field.step === id);
      const groups = new Map();
      const nodes = [];
      const placed = new Set();
      for (const field of mine) {
        if (placed.has(field.name)) continue;
        const row = ROWS.find((names) => names.includes(field.name));
        const members = row ? mine.filter((other) => row.includes(other.name)) : [field];
        members.forEach((member) => placed.add(member.name));
        const node = members.length > 1 ? h("div", { class: "ps-field-row" }, members.map(fieldNode)) : fieldNode(field);
        if (field.name === "duplicate_ok") {
          duplicate.append(node);
          nodes.push(duplicate);
        } else if (field.group) {
          if (!groups.has(field.group)) {
            const group = h("details", { class: "ps-add-feed-group", "data-group": field.group }, h("summary", {}, GROUPS[field.group]));
            groups.set(field.group, group);
            nodes.push(group);
          }
          groups.get(field.group).append(node);
        } else nodes.push(node);
        if (field.name === "url") nodes.push(checkLine);
      }
      section.append(...nodes);
    }
    controls.get("clean.keep_last")?.control.setAttribute("placeholder", keepDefault());
  }

  function keepDefault() {
    const keep = loaded?.document?.cleanup?.keep_last;
    return Number.isInteger(keep) && keep > 0 ? `Server setting: ${keep}` : "Server setting: keep every episode";
  }

  function fieldNode(field) {
    const id = `af-${field.name.replace(/[^A-Za-z0-9]/g, "-")}`;
    const help = field.help ? h("p", { class: "ps-field-help", id: `${id}-help` }, field.help) : null;
    const error = h("p", { class: "ps-field-error", id: `${id}-error`, hidden: true });
    let control;
    if (field.control === "checkbox") {
      control = h("input", { type: "checkbox", id, name: field.name });
    } else if (field.control === "select") {
      control = h(
        "select",
        { id, name: field.name },
        field.options.map(([value, label]) => h("option", { value }, label)),
      );
      control.value = field.options[0][0];
    } else if (field.control === "textarea") {
      control = h("textarea", { id, name: field.name, rows: "3", placeholder: field.placeholder });
    } else {
      control = h("input", {
        type: field.control === "url" ? "url" : "text",
        id,
        name: field.name,
        inputmode: field.control === "integer" ? "numeric" : field.control === "url" ? "url" : null,
        autocomplete: "off",
        spellcheck: "false",
        placeholder: field.placeholder,
      });
    }
    describe(control, help, null);
    const wrap =
      field.control === "checkbox"
        ? h("div", { class: "ps-field ps-field-check", "data-field": field.name }, h("label", { for: id }, control, h("span", {}, field.label)), help, error)
        : h("div", { class: "ps-field", "data-field": field.name }, h("label", { for: id }, field.label), control, help, error);
    controls.set(field.name, { wrap, control, error, help });
    return wrap;
  }

  function describe(control, help, error) {
    const ids = [help?.id, control.getAttribute("name") === "url" ? checkLine.id : null, error?.id].filter(Boolean);
    if (ids.length) control.setAttribute("aria-describedby", ids.join(" "));
    else control.removeAttribute("aria-describedby");
  }

  // --- Reacting to input. ---

  // edited follows a change to one control (or to all, for null): the ID suggestion, the source
  // check, which fields show, the preview, and the error of a field the user is correcting.
  function edited(target) {
    if (!loaded) return;
    const name = target?.getAttribute?.("name");
    if (name === "id") idTouched = true;
    if (name === "url") {
      const link = values().url.trim();
      if (!idTouched) {
        controls.get("id").control.value = link ? slugFor(link, (loaded.existing ?? []).map((feed) => feed.id)) : "";
        recheck("id");
      }
      scheduleCheck(link);
    }
    if (name) recheck(name);
    const current = values();
    const usedBy = sourceUser(current, context());
    for (const field of fields()) {
      const entry = controls.get(field.name);
      if (entry) entry.wrap.hidden = !shown(field, current, { sourceUsedBy: usedBy });
    }
    duplicate.hidden = !usedBy;
    duplicate.querySelector(".ps-add-feed-duplicate-text").textContent = usedBy ? `Existing source found: the feed "${usedBy}" already uses this address.` : "";
    drawPreview();
  }

  // recheck checks again a field that shows an error, so the error goes as the user corrects it.
  function recheck(name) {
    if (!errors[name]) return;
    const found = validate(fieldOf(name)?.step, values(), fields(), context());
    errors = { ...errors };
    if (found[name]) errors[name] = found[name];
    else delete errors[name];
    drawErrors();
  }

  // --- The source check: debounced, abortable, announced. ---

  function scheduleCheck(link) {
    clearTimeout(checkTimer);
    checking?.controller.abort();
    checking = null;
    check = null;
    drawCheck();
    if (link) checkTimer = setTimeout(() => runCheck(link), checkDelay);
  }

  // ensureCheck makes sure the address in the field has a finished check, and waits for it.
  async function ensureCheck() {
    const link = values().url.trim();
    if (!link) return;
    if (checking && check?.url === link) return checking.promise;
    if (check?.url === link && check.state !== "unreachable") return;
    return runCheck(link);
  }

  function runCheck(link) {
    clearTimeout(checkTimer);
    checking?.controller.abort();
    const controller = new AbortController();
    check = { url: link, state: "checking" };
    drawCheck();
    const promise = (async () => {
      let outcome;
      try {
        outcome = await api.request(`/api/feed-url?url=${encodeURIComponent(link)}`, { signal: controller.signal });
      } catch {
        return; // aborted: a newer address, or the page was left
      }
      if (!mounted || checking?.controller !== controller) return;
      checking = null;
      if (outcome.status === 401) return;
      const result = outcome.ok ? outcome.body : null;
      if (result && result.valid === true) check = { url: link, state: "valid", provider: String(result.provider ?? ""), kind: String(result.kind ?? "") };
      else if (result) check = { url: link, state: "invalid", error: String(result.error ?? "") };
      else check = { url: link, state: "unreachable" };
      drawCheck();
      states.announce(describeCheck(check));
      recheck("url");
      drawPreview();
    })();
    checking = { controller, promise };
    return promise;
  }

  function drawCheck() {
    checkLine.textContent = describeCheck(check);
    checkLine.className = `ps-add-feed-check${check?.state === "valid" ? " is-valid" : check?.state === "invalid" || check?.state === "unreachable" ? " is-invalid" : ""}`;
  }

  // --- Errors in place. ---

  function stepsWithErrors() {
    return [...new Set(Object.keys(errors).map((name) => fieldOf(name)?.step).filter(Boolean))];
  }

  function drawErrors() {
    for (const [name, { wrap, control, error, help }] of controls) {
      const message = errors[name] ?? "";
      error.textContent = message;
      error.hidden = !message;
      if (message) control.setAttribute("aria-invalid", "true");
      else control.removeAttribute("aria-invalid");
      describe(control, help, message ? error : null);
      if (message) wrap.closest("details")?.setAttribute("open", "");
    }
    drawStepList();
  }

  // setStepErrors replaces the errors of one step's fields.
  function setStepErrors(id, found) {
    errors = Object.fromEntries(Object.entries(errors).filter(([name]) => fieldOf(name)?.step !== id));
    Object.assign(errors, found);
    drawErrors();
  }

  function focusFirstError(id) {
    const first = fields().find((field) => field.step === id && errors[field.name] && !controls.get(field.name)?.wrap.hidden);
    controls.get(first?.name)?.control.focus();
  }

  // --- Moving between steps. ---

  function drawStepList() {
    stepList.current = step;
    stepList.done = saved ? STEPS.map((s) => s.id).filter((id) => id !== "processing") : STEPS.slice(0, stepIndex(step)).map((s) => s.id);
    stepList.invalid = saved ? [] : stepsWithErrors();
    stepList.locked = Boolean(saved);
  }

  // show draws a step. focus moves to its heading and announces it, for a change the user made.
  function show(id, { focus = true } = {}) {
    step = id;
    for (const [name, { section }] of Object.entries(sections)) section.hidden = name !== id;
    revisions.hidden = id === "processing";
    backButton.hidden = previous(id) === null;
    nextButton.textContent = id === "review" ? "Save feed" : "Continue →";
    position.textContent = `Step ${stepIndex(id) + 1} of ${STEPS.length} · ${stepOf(id).label}`;
    drawStepList();
    if (id === "review") review();
    if (focus) {
      sections[id].title.focus();
      states.announce(`Step ${stepIndex(id) + 1} of ${STEPS.length}: ${stepOf(id).label}.`);
    }
  }

  // go shows a step the user chose, as a new history entry.
  function go(id) {
    ctx.push(stepSearch(id, saved?.id));
    show(id);
  }

  // open goes to a step from the step list: back to one done, or on to one only if every step
  // before it passes.
  function open(id) {
    const target = reachable(id, { saved: Boolean(saved), fails });
    if (target !== step) go(target);
  }

  async function forward() {
    if (step === "source") await ensureCheck();
    if (!mounted) return;
    const found = validate(step, values(), fields(), context());
    setStepErrors(step, found);
    const count = Object.keys(found).length;
    if (count > 0) {
      focusFirstError(step);
      states.announce(`${plural(count, "field")} on this step ${count === 1 ? "needs" : "need"} attention.`);
      return;
    }
    go(next(step));
  }

  function back() {
    const id = previous(step);
    if (id) go(id);
  }

  // follow takes Back and Forward between this page's steps (router.js).
  function follow(search) {
    if (!loaded) return;
    const target = readStep(search).step;
    const id = reachable(target, { saved: Boolean(saved), fails });
    if (id !== target || (saved && readStep(search).feedId !== saved.id)) ctx.replace(stepSearch(id, saved?.id));
    show(id);
  }

  // --- Review. ---

  function feedNow() {
    const current = values();
    return { id: current.id.trim(), feed: feedDocument(current, fields()) };
  }

  function drawSummary() {
    const current = values();
    const label = (name) => optionLabel(fieldOf(name), current[name]);
    const filters = fields().filter((field) => field.group === "filters" && field.name !== "playlist_sort" && String(current[field.name] ?? "").trim());
    const keep = String(current["clean.keep_last"] ?? "").trim();
    const address = feedAddress(loaded.document, current.id);
    const rows = [
      ["source", "Source", [current.url.trim(), check?.state === "valid" ? `${providerLabel(check.provider)} ${check.kind}` : ""]],
      ["source", "Feed ID", [current.id.trim(), address && `Served at ${address}`]],
      ["metadata", "Podcast", [[current["custom.title"] || "Title from the source", current["custom.author"]].filter(Boolean).join(" · ")]],
      ["settings", "Output", [[label("format"), label("quality"), String(current.max_height ?? "").trim() && `at most ${current.max_height.trim()} px high`].filter(Boolean).join(" · ")]],
      ["settings", "Schedule", [current.schedule_mode === "cron" ? `Cron schedule ${current.cron_schedule.trim()}` : label("update_period")]],
      [
        "settings",
        "Discovery and retention",
        [
          [
            String(current.page_size ?? "").trim() ? `${current.page_size.trim()} episodes checked per update` : "Default episodes checked per update (50)",
            keep ? `keep ${keep}` : keepDefault().replace("Server setting: ", "keep as the server does: ").replace("keep every episode", "every episode"),
          ].join(" · "),
        ],
      ],
      ["settings", "Filters", [filters.length ? filters.map((field) => `${field.label}: ${current[field.name].trim()}`).join(" · ") : "None", current.playlist_sort ? label("playlist_sort") : ""]],
      ["settings", "Publication", [[current.opml ? "In the OPML file" : "Not in the OPML file", current.private_feed ? "directories asked not to index it" : "directories may index it"].join(" · ")]],
    ];
    const invalid = new Set(stepsWithErrors());
    summary.replaceChildren(
      ...rows.map(([id, name, lines]) =>
        h(
          "div",
          { class: "ps-add-feed-row" },
          h("dt", {}, name),
          h("dd", {}, lines.filter(Boolean).map((line) => h("span", {}, line)), invalid.has(id) && h("span", { class: "ps-field-error" }, "Needs attention")),
          h("dd", { class: "ps-add-feed-edit" }, h("button", { type: "button", "aria-label": `Edit ${name}`, onclick: () => open(id) }, "Edit")),
        ),
      ),
    );
  }

  // review draws the summary and asks the server what saving would do.
  async function review() {
    drawSummary();
    reviewIssues.replaceChildren();
    restart.hidden = true;
    fileView.hidden = true;
    const { id, feed } = feedNow();
    const outcome = await api.request(VALIDATE_PATH, { method: "POST", body: { document: withFeed(loaded.document, id, feed), version: revisions.baseRevision } });
    if (!mounted || step !== "review" || outcome.status === 401) return;
    if (!outcome.ok || !outcome.body) {
      const message = outcome.status === 0 ? "Podsync could not be reached to check the feed." : "Podsync could not check the feed before saving.";
      reviewIssues.replaceChildren(h("p", { class: "ps-muted" }, `${message} Saving checks it again.`));
      return;
    }
    const result = outcome.body;
    const section = loaded.format === "toml" ? feedSection(result.preview, id) : null;
    if (section) {
      fileView.querySelector("pre").textContent = section;
      fileView.hidden = false;
    }
    const later = Array.isArray(result.restart_required) ? result.restart_required : [];
    restart.hidden = later.length === 0;
    restart.textContent = later.length ? `These sections take effect after Podsync restarts: ${later.join(", ")}.` : "";
    showIssues(placeIssues(result.errors, id, fields()), { move: false });
  }

  // showIssues puts the server's issues next to their fields and the rest on Review. With move,
  // it opens the first step with a problem and focuses its first field.
  function showIssues(placed, { move }) {
    errors = { ...Object.fromEntries(Object.entries(errors).filter(([name]) => !placed.fields[name])), ...placed.fields };
    drawErrors();
    if (step === "review") drawSummary();
    const count = Object.keys(placed.fields).length + placed.other.length;
    if (placed.other.length) {
      states.render(stateOf("failure", { message: `Podsync found problems in the configuration: ${placed.other.join(" ")}` }), { host: reviewIssues });
    }
    if (!move || count === 0) return count;
    const first = STEPS.find(({ id }) => Object.keys(placed.fields).some((name) => fieldOf(name)?.step === id));
    if (first && first.id !== step) go(first.id);
    if (first) focusFirstError(first.id);
    return count;
  }

  // --- Saving. ---

  async function save() {
    if (saving) return;
    if (conflict) {
      conflictHost.querySelector("button")?.focus();
      states.announce("A newer configuration exists. Compare it before saving again.");
      return;
    }
    for (const id of ["source", "metadata", "settings"]) {
      if (id === "source") await ensureCheck();
      if (!mounted) return;
      const found = validate(id, values(), fields(), context());
      setStepErrors(id, found);
      if (Object.keys(found).length) {
        go(id);
        focusFirstError(id);
        return;
      }
    }
    const { id, feed } = feedNow();
    saving = true;
    nextButton.disabled = true;
    nextButton.textContent = "Saving…";
    saveResult.replaceChildren();
    const outcome = await api.request(CONFIG_PATH, { method: "PUT", body: { document: withFeed(loaded.document, id, feed), version: revisions.baseRevision } });
    saving = false;
    if (!mounted) return;
    nextButton.disabled = false;
    nextButton.textContent = "Save feed";
    if (outcome.status === 401) return;
    if (outcome.ok) return finish(id, feed, outcome.body ?? {});
    if (outcome.status === 422) {
      const count = showIssues(placeIssues(outcome.body?.validation?.errors, id, fields()), { move: true });
      states.announce(`Nothing was saved. Podsync found ${plural(count, "problem")}.`);
      return;
    }
    if (outcome.status === 409) return conflicted(outcome);
    const intact = "Nothing was saved, and the new feed is still here.";
    let state;
    if (outcome.status === 0) state = stateOf("failure", { message: "Podsync could not be reached.", intact, retryable: true });
    else {
      state = fromOutcome(outcome);
      // A save names the revision it builds on, so sending it again cannot overwrite anything.
      if (state?.kind === "failure") state = stateOf("failure", { message: state.message, correlationId: state.correlationId || undefined, intact, retryable: true });
    }
    if (state) states.render(state, { host: saveResult, onAction: (action) => action === "retry" && save() });
  }

  function finish(id, feed, result) {
    saved = { id, title: feed.custom?.title || id };
    revisions.baseRevision = result.version ?? "";
    savedLine.textContent = `“${saved.title}” is saved in the configuration file as ${id}.`;
    reloadWarning.hidden = !result.reload_error;
    reloadWarning.textContent = result.reload_error ? `The file was saved, but Podsync could not apply all of it yet: ${result.reload_error}` : "";
    openPodcast.setAttribute("href", href("feed", { feedId: id }));
    errors = {};
    drawErrors();
    go("processing");
    states.render(stateOf("success", { message: `Saved ${saved.title}.` }));
    startUpdate();
  }

  // conflicted shows that someone saved the file since it was loaded. Nothing was written; the
  // new feed stays, and Compare offers to add it to the newer file.
  function conflicted(outcome) {
    conflict = true;
    const state = fromOutcome(outcome, { baseRevision: revisions.baseRevision });
    const drawn = state.kind === "conflict" ? stateOf("conflict", { serverRevision: short(state.serverRevision) || "unknown", baseRevision: short(state.baseRevision) }) : state;
    states.render(drawn, { host: conflictHost, onAction: (action) => action === "review" && compare() });
  }

  async function compare() {
    states.render(stateOf("loading"), { host: compareHost });
    const outcome = await api.request(CONFIG_PATH);
    if (!mounted || outcome.status === 401) return;
    const state = outcome.status === 0 ? stateOf("failure", { message: "Podsync could not be reached.", retryable: true }) : fromOutcome(outcome);
    if (state) {
      states.render(state, { host: compareHost, onAction: (action) => action === "retry" && compare() });
      return;
    }
    const latest = outcome.body ?? {};
    const before = new Set(loaded.existing.map((feed) => feed.id));
    const now = existingFeeds(latest.document);
    const added = now.filter((feed) => !before.has(feed.id)).map((feed) => feed.id);
    const removed = [...before].filter((id) => !now.some((feed) => feed.id === id));
    const { id } = feedNow();
    const current = values();
    const takenId = now.find((feed) => feed.id.toLowerCase() === id.toLowerCase())?.id;
    const takenSource = sourceUser(current, { existing: now });
    const column = (title, ...lines) => h("div", { class: "ps-add-feed-side" }, h("h3", {}, title), h("ul", {}, lines.filter(Boolean).map((line) => h("li", {}, line))));
    compareHost.replaceChildren(
      h(
        "section",
        { class: "ps-add-feed-comparison", "aria-label": "Your draft and the newer configuration" },
        column(`Your draft, not saved (based on revision ${short(revisions.baseRevision)})`, `New feed ${id}`, `Source ${current.url.trim()}`),
        column(
          `On the server now (revision ${short(latest.version)})`,
          plural(now.length, "feed"),
          added.length ? `Added since: ${added.join(", ")}` : "No feeds added since",
          removed.length ? `Removed since: ${removed.join(", ")}` : "No feeds removed since",
          takenId ? `The feed ID ${id} is now taken by "${takenId}"` : `The feed ID ${id} is still free`,
          takenSource ? `The feed "${takenSource}" now uses the same source` : "",
        ),
        h("div", { class: "ps-state-actions" }, h("button", { type: "button", class: "ps-primary", onclick: () => rebase(latest) }, "Add my feed to the newer version")),
      ),
    );
  }

  // rebase puts the new feed on top of the newer file: its checks run again against the feeds it
  // has now, and the user saves again.
  function rebase(latest) {
    loaded = { ...loaded, document: latest.document ?? {}, format: latest.format ?? loaded.format, existing: existingFeeds(latest.document) };
    revisions.baseRevision = latest.version ?? "";
    conflict = false;
    conflictHost.replaceChildren();
    compareHost.replaceChildren();
    edited(null);
    const found = validate("source", values(), fields(), context());
    setStepErrors("source", found);
    if (Object.keys(found).length) {
      go("source");
      focusFirstError("source");
      states.announce("The new feed now builds on the newer version. Fix the source step, then save again.");
      return;
    }
    states.announce(`The new feed now builds on revision ${short(latest.version)}. Review it and save again.`);
    review();
    sections.review.title.focus();
  }

  // --- Processing: the first update. ---

  async function startUpdate() {
    const path = `/api/feeds/${encodeURIComponent(saved.id)}/update`;
    run = null;
    updateHost.replaceChildren(h("ps-progress", { label: `First update of ${saved.title}` }), h("p", { class: "ps-muted" }, "Starting the first update…"));
    const outcome = await api.request(path, { method: "POST" });
    if (!mounted || outcome.status === 401) return;
    const state = outcome.status === 0 ? stateOf("failure", { message: "Podsync could not be reached." }) : fromOutcome(outcome);
    if (state?.kind === "progress" && state.operationId) {
      updateIds.add(state.operationId);
      run = { id: state.operationId, state: "queued", error: "" };
      ctx.operations.track(state.operationId, `Update ${saved.title}`, { retry: { method: "POST", path } });
      drawUpdate();
      return;
    }
    const message = `The feed is saved, but its first update could not be started: ${state?.message ?? "Podsync did not accept it."} Podsync still updates it on its schedule.`;
    states.render(stateOf("failure", { message, retryable: true }), { host: updateHost, onAction: (action) => action === "retry" && startUpdate() });
  }

  function drawUpdate() {
    if (!run) return;
    if (run.state === "queued" || run.state === "running") {
      updateHost.replaceChildren(
        h("ps-progress", { label: `First update of ${saved.title}` }),
        h("p", { class: "ps-muted" }, "Podsync is reading the source and fetching the newest episodes. You can leave this page: the update carries on, and the operations list follows it."),
      );
      return;
    }
    if (run.state === "succeeded") {
      updateHost.replaceChildren(h("p", { class: "ps-add-feed-done" }, "The first update finished. The podcast is ready."));
      return;
    }
    const reason = run.state === "failed" ? run.error || "The Podsync log has the details." : `Its outcome is unknown (${run.state}).`;
    const message = `The first update did not finish: ${reason} The feed is still saved; Podsync tries again at its next scheduled update.`;
    states.render(stateOf("failure", { message, retryable: true }), { host: updateHost, onAction: (action) => action === "retry" && startUpdate() });
  }

  const stopFinish = ctx.operations.onFinish((op) => {
    if (!saved || !(updateIds.has(op.id) || op.label === `Update ${saved.id}` || op.label === `Update ${saved.title}`)) return;
    updateIds.add(op.id);
    const error = ctx.operations.list?.().find((item) => item.id === op.id)?.error ?? "";
    run = { id: op.id, state: op.state, error };
    drawUpdate();
    states.announce(op.state === "succeeded" ? `The first update of ${saved.title} finished.` : `The first update of ${saved.title} did not finish.`);
  });

  // --- The preview beside the form. ---

  function drawPreview() {
    const current = values();
    const label = (name) => optionLabel(fieldOf(name), current[name]);
    art.heading = current["custom.title"]?.trim() || "Untitled podcast";
    art.subtitle = current["custom.author"]?.trim() || (check?.state === "valid" ? `${providerLabel(check.provider)} ${check.kind}` : "Source not selected");
    const keep = String(current["clean.keep_last"] ?? "").trim();
    const rows = [
      ["Output", `${current.format || "video"} · ${current.quality || "high"}`],
      ["Schedule", current.schedule_mode === "cron" ? current.cron_schedule?.trim() || "Cron schedule" : label("update_period")],
      ["Retention", keep ? `Keep ${keep}` : keepDefault()],
      ["Feed address", feedAddress(loaded.document, current.id) || "Set a feed ID"],
    ];
    preview.replaceChildren(...rows.flatMap(([name, value]) => [h("dt", {}, name), h("dd", {}, value)]));
  }

  // --- The view. ---

  if (ctx.role !== ADMINISTRATOR) {
    states.render(stateOf("permission", { message: "Only an administrator can add feeds." }), { host: status });
  } else {
    load();
  }

  return {
    title: "Add feed",
    heading,
    page,
    // A draft keeps the step and every value but secrets, while there is unsaved input.
    draft: () => (dirty() ? { eligible: true, sensitive: false, value: { step, values: draftValue(values(), fields()) } } : null),
    // Leaving with unsaved input asks; Discard drops the draft as well.
    canLeave() {
      if (!dirty()) return true;
      const { answer } = states.render(stateOf("dirty", { message: "The new feed has not been saved." }));
      return answer.then((discard) => {
        if (discard) discarded = true;
        return discard;
      });
    },
    update: follow,
    unmount() {
      mounted = false;
      clearTimeout(checkTimer);
      checking?.controller.abort();
      stopFinish();
    },
  };
}
