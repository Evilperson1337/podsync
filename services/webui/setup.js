// First-run setup (/app/setup): the old interface's setup view in steps. Defaults (global
// retention, and a Rumble cookies.txt when uploads are on), Secure (a new admin password), Review,
// then the save and Done. It saves exactly what the old view saved, through the same API:
// POST /api/password-hash for the hash, POST /api/rumble-cookies for the cookies file, and
// PUT /api/config with the revision the page loaded, changing cleanup.keep_last,
// providers.rumble.cookies_file and admin.password_hash and nothing else. No feed is created.
//
// The step is in the address (?step=), so Back, Forward and a reload land on it. The draft holds
// the step and the retention only: a password or a file never goes in a draft, the address, an
// announcement or the review. Leaving with unsaved input asks first (canLeave).
//
// Outcomes go through fromOutcome or stateOf to the shared renderer (docs/ui/states.md). The step
// rules are step-flow.js, the fields are drawn by feed-fields.js, and saving follows config-file.js,
// as Add feed does. See docs/ui/workspaces.md.
//
// Administrator-only: the whole workspace (the route is for administrators, and the server refuses
// the configuration API to anyone else).
import { h, uid } from "./components/base.js";
import "./components/steps.js";
import "./components/revision-form.js";
import { stateOf } from "./states.js";
import { CONFIG_PATH, comparison, conflictState, latestConfiguration, saveFailure, short } from "./config-file.js";
import { drawField, showError } from "./feed-fields.js";
import { ADMINISTRATOR, href } from "./routes.js";
import { createStepFlow } from "./step-flow.js";

export const PASSWORD_HASH_PATH = "/api/password-hash";
export const COOKIES_PATH = "/api/rumble-cookies";
const MIN_PASSWORD = 12;

export const STEPS = Object.freeze([
  { id: "defaults", label: "Defaults", hint: "Retention and Rumble access" },
  { id: "secure", label: "Secure", hint: "Your admin password" },
  { id: "review", label: "Review", hint: "Confirm and save" },
  { id: "done", label: "Done", hint: "What happens next" },
]);

const { stepIndex, stepOf, readStep, stepSearch, reachable, next, previous } = createStepFlow(STEPS);

// The old setup view's fields, with its words. needs names the /api/me capability a field needs.
export const FIELDS = Object.freeze([
  {
    name: "keep_last",
    step: "defaults",
    label: "Global keep most recent episodes",
    control: "integer",
    placeholder: "No global limit (default)",
    help: "Optional. Applies to feeds unless a feed has its own cleanup policy. Leave empty for no global cleanup policy.",
  },
  {
    name: "rumble_cookies",
    step: "defaults",
    label: "Rumble cookies.txt",
    control: "file",
    needs: "files",
    help: "Optional; stored privately with owner-only permissions. Used for Rumble Premium access. The file contents are never displayed.",
  },
  { name: "password", step: "secure", label: "New admin password", control: "text", secret: true, help: `At least ${MIN_PASSWORD} characters.` },
  { name: "password_repeat", step: "secure", label: "Repeat admin password", control: "text", secret: true },
]);

const COPY = {
  defaults: {
    title: "Set global defaults",
    intro: "Set optional global defaults. No feed is required here; add feeds later with Add feed. Global cleanup applies unless a feed overrides it; leave it empty for no global cleanup policy.",
  },
  secure: {
    title: "Secure your admin access",
    intro: "Replace the temporary password Podsync printed when it first started. The new admin password takes effect after restart.",
  },
  review: { title: "Ready to save?", intro: "Saving changes only global settings in the configuration file. No feed is created." },
  done: { title: "Setup saved", intro: "" },
};

const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

/**
 * validateStep checks one step's fields, as the browser can before anything is sent. It gives each
 * field in error its message.
 * @param {string} step
 * @param {{keep_last: string, password: string, password_repeat: string}} values
 * @returns {Record<string, string>}
 */
export function validateStep(step, values) {
  const errors = {};
  if (step === "defaults") {
    const keep = values.keep_last.trim();
    if (keep !== "" && !(/^\d+$/.test(keep) && Number(keep) >= 1)) {
      errors.keep_last = "Enter a whole number of 1 or more, or leave it empty for no global limit.";
    }
  }
  if (step === "secure") {
    if (values.password === "") errors.password = "Choose a new admin password.";
    else if (values.password.length < MIN_PASSWORD) errors.password = `Use at least ${MIN_PASSWORD} characters.`;
    if (!errors.password && values.password_repeat !== values.password) errors.password_repeat = "The admin passwords do not match.";
  }
  return errors;
}

/**
 * setupDocument is the configuration with setup applied, as the old view built it: global
 * retention set or removed, the stored cookies file named, the new password hash in place. Every
 * other key is kept as it came, masked secrets included, so the server keeps their stored values.
 * @param {Record<string, any>} document the configuration as GET /api/config gave it
 * @param {{keepLast: string, cookiesPath?: string, passwordHash: string}} setup
 */
export function setupDocument(document, { keepLast, cookiesPath = "", passwordHash }) {
  const doc = structuredClone(document ?? {});
  doc.cleanup = doc.cleanup ?? {};
  if (keepLast.trim() === "") delete doc.cleanup.keep_last;
  else doc.cleanup.keep_last = Number(keepLast.trim());
  if (Object.keys(doc.cleanup).length === 0) delete doc.cleanup;
  if (cookiesPath) {
    doc.providers = doc.providers ?? {};
    doc.providers.rumble = { ...doc.providers.rumble, cookies_file: cookiesPath };
  }
  doc.admin = { ...doc.admin, password_hash: passwordHash };
  return doc;
}

/**
 * placeIssues puts the configuration API's validation issues on the field they are about. An issue
 * about anything else is kept as text, for a failure above the form.
 * @param {{path?: string[], message: string}[] | undefined} issues
 * @returns {{fields: Record<string, string>, other: string[]}}
 */
export function placeIssues(issues) {
  const placed = { fields: {}, other: [] };
  for (const issue of issues ?? []) {
    const path = (issue.path ?? []).join(".");
    const field = path === "cleanup.keep_last" ? "keep_last" : path.startsWith("providers.rumble") ? "rumble_cookies" : path.startsWith("admin.password") ? "password" : "";
    if (field && !placed.fields[field]) placed.fields[field] = issue.message;
    else placed.other.push(path ? `${path}: ${issue.message}` : issue.message);
  }
  return placed;
}

/**
 * mountSetup draws First-run setup and starts loading the configuration.
 * @param {object} ctx
 * @param {{request: Function}} ctx.api
 * @param {{render: Function, clear: Function, announce: Function}} ctx.states the shared renderer
 * @param {string} ctx.role
 * @param {{setup: boolean, files: boolean}} ctx.me what /api/me said when the shell was built
 * @param {string} ctx.search the query the page was opened with (?step=)
 * @param {{step?: string, values?: {keep_last?: string}} | null} [ctx.draft] what the draft policy kept
 * @param {(search: string) => void} ctx.push
 * @param {(search: string) => void} ctx.replace
 * @param {(path: string) => void} ctx.navigate
 * @returns {{title: string, heading: Element, page: Element, draft: Function, canLeave: Function, update: Function, unmount: Function}}
 */
export function mountSetup(ctx) {
  const { api, states } = ctx;
  const fields = FIELDS.filter((field) => !field.needs || ctx.me?.[field.needs]);

  let mounted = true;
  let step = "defaults";
  let loaded = null; // {document, version} as GET /api/config gave it
  let initialKeep = "";
  let errors = {};
  let saved = false;
  let saving = false;
  let conflict = false;
  let discarded = false;
  /** @type {Map<string, import("./feed-fields.js").FieldEntry>} */
  const controls = new Map();

  // --- The page. ---

  const heading = h("h1", { tabindex: "-1" }, "Set up your studio.");
  const status = h("div", { class: "ps-add-feed-status" });
  const stepList = h("ps-steps", { label: "First-run setup steps" });
  stepList.steps = STEPS;
  stepList.addEventListener("ps-step-select", (event) => open(event.detail.id));

  const sections = Object.fromEntries(
    STEPS.map(({ id }) => {
      const title = h("h2", { tabindex: "-1", id: uid("setup-step") }, COPY[id].title);
      const number = String(stepIndex(id) + 1).padStart(2, "0");
      const section = h(
        "section",
        { class: "ps-add-feed-step", "data-step": id, hidden: true, "aria-labelledby": title.id },
        h("p", { class: "ps-eyebrow" }, `First run / ${number}`),
        title,
        COPY[id].intro && h("p", { class: "ps-muted" }, COPY[id].intro),
      );
      return [id, { section, title }];
    }),
  );

  for (const field of fields) {
    const id = uid(`setup-${field.name}`);
    const entry = field.control === "file" ? fileField(field, id) : drawField(field, { id });
    controls.set(field.name, entry);
    sections[field.step].section.append(entry.wrap);
  }

  const summary = h("dl", { class: "ps-add-feed-summary" });
  const issuesHost = h("div", { class: "ps-add-feed-issues" });
  const conflictHost = h("div", { class: "ps-add-feed-conflict" });
  const compareHost = h("div", { class: "ps-add-feed-compare" });
  const saveResult = h("div", { class: "ps-add-feed-save-result" });
  sections.review.section.append(summary, issuesHost, conflictHost, compareHost, saveResult);

  const backButton = h("button", { type: "button", onclick: () => back() }, "← Back");
  const position = h("p", { class: "ps-add-feed-position" });
  const nextButton = h("button", { type: "submit", class: "ps-primary" }, "Continue →");
  const form = h(
    "form",
    { novalidate: true, "aria-label": "First-run setup" },
    STEPS.filter(({ id }) => id !== "done").map(({ id }) => sections[id].section),
    h("div", { class: "ps-add-feed-nav" }, backButton, position, nextButton),
  );
  const revisions = h("ps-revision-form", {}, form);
  revisions.addEventListener("ps-save", () => (step === "review" ? save() : forward()));
  form.addEventListener("input", (event) => edited(event.target));
  form.addEventListener("change", (event) => edited(event.target));

  const outcome = h("div", { class: "ps-add-feed-update" });
  sections.done.section.append(
    outcome,
    h(
      "div",
      { class: "ps-state-actions" },
      h("a", { class: "ps-button-link ps-primary", href: href("add-feed") }, "Add a feed"),
      h("a", { class: "ps-button-link", href: href("library") }, "Go to the Library"),
    ),
  );

  const body = h("div", { class: "ps-add-feed-body", hidden: true }, stepList, h("div", { class: "ps-add-feed-main" }, revisions, sections.done.section));
  const page = h(
    "div",
    { class: "ps-page ps-add-feed ps-setup" },
    h(
      "header",
      { class: "ps-add-feed-head" },
      h("p", { class: "ps-eyebrow" }, "First run"),
      heading,
      h("p", { class: "ps-muted" }, "Podsync created a starter configuration. Set global defaults and secure your admin access."),
    ),
    status,
    body,
  );

  // --- Values. ---

  const control = (name) => controls.get(name)?.control;
  const values = () => ({ keep_last: control("keep_last").value, password: control("password").value, password_repeat: control("password_repeat").value });
  const cookiesFile = () => control("rumble_cookies")?.files?.[0] ?? null;
  const fails = (id) => Object.keys(validateStep(id, values())).length > 0;
  const dirty = () => {
    if (!loaded || saved || discarded) return false;
    const now = values();
    return now.keep_last.trim() !== initialKeep || now.password !== "" || now.password_repeat !== "" || cookiesFile() !== null;
  };

  // --- Loading. ---

  async function load() {
    states.render(stateOf("loading"), { host: status });
    const answer = await latestConfiguration(api);
    if (!mounted) return;
    if ("state" in answer) {
      if (answer.state) states.render(answer.state, { host: status, onAction: (action) => action === "retry" && load() });
      return;
    }
    loaded = { document: answer.snapshot.document ?? {}, version: answer.snapshot.version ?? "" };
    revisions.baseRevision = loaded.version;
    const keep = loaded.document.cleanup?.keep_last;
    initialKeep = keep === undefined || keep === null ? "" : String(keep);
    control("keep_last").value = ctx.draft?.values?.keep_last ?? initialKeep;
    status.replaceChildren();
    body.hidden = false;
    const target = reachable(ctx.draft?.step ?? readStep(ctx.search).step, { saved: false, fails });
    if (stepSearch(target) !== ctx.search) ctx.replace(stepSearch(target));
    // The router has put focus on the page's heading; the first step does not take it.
    show(target, { focus: false });
  }

  function edited(target) {
    const name = target?.getAttribute?.("name");
    if (name && errors[name]) {
      const field = fields.find((f) => f.name === name);
      const recheck = field.control === "file" ? {} : validateStep(field.step, values());
      setErrors({ ...errors, [name]: recheck[name] ?? "" });
    }
  }

  // --- Errors in place. ---

  function setErrors(next) {
    errors = Object.fromEntries(Object.entries(next).filter(([, message]) => message));
    for (const [name, entry] of controls) showError(entry, errors[name] ?? "");
    drawStepList();
  }

  const stepOfField = (name) => fields.find((field) => field.name === name)?.step;

  function setStepErrors(id, found) {
    setErrors({ ...Object.fromEntries(Object.entries(errors).filter(([name]) => stepOfField(name) !== id)), ...found });
  }

  function focusFirstError(id) {
    const first = fields.find((field) => field.step === id && errors[field.name]);
    control(first?.name)?.focus();
  }

  // --- Moving between steps. ---

  function drawStepList() {
    stepList.current = step;
    stepList.done = saved ? STEPS.map((s) => s.id).filter((id) => id !== "done") : STEPS.slice(0, stepIndex(step)).map((s) => s.id);
    stepList.invalid = saved ? [] : [...new Set(Object.keys(errors).map(stepOfField).filter(Boolean))];
    stepList.locked = saved;
  }

  function show(id, { focus = true } = {}) {
    step = id;
    for (const [name, { section }] of Object.entries(sections)) section.hidden = name !== id;
    revisions.hidden = id === "done";
    backButton.hidden = previous(id) === null;
    nextButton.textContent = id === "review" ? "Save global settings" : "Continue →";
    position.textContent = `Step ${stepIndex(id) + 1} of ${STEPS.length} · ${stepOf(id).label}`;
    drawStepList();
    if (id === "review") drawSummary();
    if (focus) {
      sections[id].title.focus();
      states.announce(`Step ${stepIndex(id) + 1} of ${STEPS.length}: ${stepOf(id).label}.`);
    }
  }

  function go(id) {
    ctx.push(stepSearch(id));
    show(id);
  }

  function open(id) {
    const target = reachable(id, { saved, fails });
    if (target !== step) go(target);
  }

  function forward() {
    const found = validateStep(step, values());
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
    const id = reachable(target, { saved, fails });
    if (id !== target) ctx.replace(stepSearch(id));
    show(id);
  }

  // --- Review. The password is never shown, not even masked to its length. ---

  function summaryLines() {
    const keep = values().keep_last.trim();
    const file = cookiesFile();
    return [
      ["Global retention", keep ? `Keep the ${plural(Number(keep), "most recent episode")} of each feed, unless a feed sets its own` : "No global limit", "defaults"],
      controls.has("rumble_cookies") && ["Rumble cookies", file ? `${file.name}, checked and stored privately when you save` : "Not changed", "defaults"],
      ["Admin password", "A new password is set. It takes effect after restart.", "secure"],
      ["Feeds", "None created. Add feeds after setup.", null],
    ].filter(Boolean);
  }

  function drawSummary() {
    summary.replaceChildren(
      ...summaryLines().map(([name, value, target]) =>
        h(
          "div",
          { class: "ps-add-feed-row" },
          h("dt", {}, name),
          h("dd", {}, value),
          target && h("dd", { class: "ps-add-feed-edit" }, h("button", { type: "button", onclick: () => go(target), "aria-label": `Change ${name.toLowerCase()}` }, "Change")),
        ),
      ),
    );
  }

  // --- Saving. ---

  function showIssues(placed) {
    setErrors({ ...errors, ...placed.fields });
    if (placed.other.length) {
      states.render(stateOf("failure", { message: `Podsync found problems in the configuration: ${placed.other.join(" ")}` }), { host: issuesHost });
    }
    const first = STEPS.find(({ id }) => Object.keys(placed.fields).some((name) => stepOfField(name) === id));
    if (first) {
      go(first.id);
      focusFirstError(first.id);
    }
    return Object.keys(placed.fields).length + placed.other.length;
  }

  // refused draws a failed step of the save under the field it is about, and says nothing was saved.
  function refused(name, outcome, fallback) {
    if (outcome.status === 401) return;
    if (outcome.status === 0) {
      states.render(saveFailure(outcome, "Nothing was saved, and your settings are still here."), { host: saveResult, onAction: (action) => action === "retry" && save() });
      return;
    }
    const message = errorText(outcome.body) || fallback;
    showIssues({ fields: { [name]: message }, other: [] });
    states.announce(`Nothing was saved. ${message}`);
  }

  async function save() {
    if (saving) return;
    if (conflict) {
      conflictHost.querySelector("button")?.focus();
      states.announce("A newer configuration exists. Compare it before saving again.");
      return;
    }
    for (const id of ["defaults", "secure"]) {
      const found = validateStep(id, values());
      setStepErrors(id, found);
      if (Object.keys(found).length) {
        go(id);
        focusFirstError(id);
        return;
      }
    }
    saving = true;
    nextButton.disabled = true;
    nextButton.textContent = "Saving…";
    saveResult.replaceChildren();
    issuesHost.replaceChildren();
    try {
      await saveSteps();
    } finally {
      saving = false;
      if (mounted) {
        nextButton.disabled = false;
        nextButton.textContent = "Save global settings";
      }
    }
  }

  // saveSteps runs the old view's save: the hash first, as it changes nothing, then the cookies
  // file, then the configuration. A step that fails stops the rest.
  async function saveSteps() {
    const current = values();
    const hashed = await api.request(PASSWORD_HASH_PATH, { method: "POST", body: { password: current.password } });
    if (!mounted) return;
    if (!hashed.ok) return refused("password", hashed, "Could not create the admin password.");

    let cookies = null;
    const file = cookiesFile();
    if (file) {
      const upload = new FormData();
      upload.append("file", file, file.name);
      const stored = await api.request(COOKIES_PATH, { method: "POST", body: upload });
      if (!mounted) return;
      if (!stored.ok) return refused("rumble_cookies", stored, "Could not upload the cookies file.");
      cookies = stored.body ?? {};
    }

    const document = setupDocument(loaded.document, { keepLast: current.keep_last, cookiesPath: cookies?.path, passwordHash: hashed.body?.hash ?? "" });
    const put = await api.request(CONFIG_PATH, { method: "PUT", body: { document, version: revisions.baseRevision } });
    if (!mounted || put.status === 401) return;
    if (put.ok) return finish(put.body ?? {}, cookies);
    if (put.status === 422) {
      const count = showIssues(placeIssues(put.body?.validation?.errors));
      states.announce(`Nothing was saved. Podsync found ${plural(count, "problem")}.`);
      return;
    }
    if (put.status === 409) {
      conflict = true;
      states.render(conflictState(put, revisions.baseRevision), { host: conflictHost, onAction: (action) => action === "review" && compare() });
      return;
    }
    const state = saveFailure(put, "Nothing was saved, and your settings are still here.");
    if (state) states.render(state, { host: saveResult, onAction: (action) => action === "retry" && save() });
  }

  function finish(result, cookies) {
    saved = true;
    revisions.baseRevision = result.version ?? "";
    // The password has done its work; it does not stay in the page.
    control("password").value = "";
    control("password_repeat").value = "";
    setErrors({});
    outcome.replaceChildren(
      ...[
        h("p", {}, "Global settings saved and live."),
        h("p", {}, "No feed was created; add feeds later with Add feed."),
        h("p", { class: "ps-add-feed-warning" }, "The new admin password takes effect after restart."),
        // The recovery administrator keeps the temporary password (P4-9); say so, and where to change it.
        h("p", {}, "It is the password for HTTP Basic sign-in. The sign-in page keeps the temporary password until you change it on ", h("a", { href: href("account") }, "your Account page"), "."),
        cookies && h("p", {}, `Rumble cookies stored: ${plural(cookies.cookies ?? 0, "rumble.com cookie")}${cookies.expired ? `, ${cookies.expired} already expired` : ""}.`),
        result.reload_error && h("p", { class: "ps-add-feed-warning" }, `The file was saved, but Podsync could not apply all of it yet: ${result.reload_error}`),
      ].filter(Boolean),
    );
    go("done");
    states.render(stateOf("success", { message: "Global settings saved." }));
  }

  // compare shows what the newer file holds beside this setup. Nothing was written; applying
  // builds the same setup on the newer file, and the user saves again.
  async function compare() {
    states.render(stateOf("loading"), { host: compareHost });
    const answer = await latestConfiguration(api);
    if (!mounted) return;
    if ("state" in answer) {
      if (answer.state) states.render(answer.state, { host: compareHost, onAction: (action) => action === "retry" && compare() });
      return;
    }
    const latest = answer.snapshot;
    const theirs = latest.document ?? {};
    compareHost.replaceChildren(
      comparison(
        { title: "Your setup (not saved)", lines: summaryLines().map(([name, value]) => `${name}: ${value}`) },
        {
          title: `Saved in the file now (${short(latest.version)})`,
          lines: [
            `Global retention: ${theirs.cleanup?.keep_last ? `keep ${theirs.cleanup.keep_last}` : "no global limit"}`,
            controls.has("rumble_cookies") && `Rumble cookies: ${theirs.providers?.rumble?.cookies_file ? "a file is set" : "none set"}`,
            `Feeds: ${Object.keys(theirs.feeds ?? {}).length}`,
          ],
        },
        { label: "Apply my settings to the newer version", onClick: () => rebase(latest) },
      ),
    );
  }

  function rebase(latest) {
    loaded = { document: latest.document ?? {}, version: latest.version ?? "" };
    revisions.baseRevision = loaded.version;
    conflict = false;
    conflictHost.replaceChildren();
    compareHost.replaceChildren();
    nextButton.focus();
    states.announce("Your settings now build on the newer configuration. Nothing is saved until you save.");
  }

  // --- The view. ---

  if (ctx.role !== ADMINISTRATOR) {
    states.render(stateOf("permission", { message: "Only an administrator can run first-run setup." }), { host: status });
  } else if (!ctx.me?.setup) {
    states.render(
      stateOf("empty", {
        heading: "Setup is complete",
        message: "This Podsync was already set up when it started. Feeds are added with Add feed.",
        action: "Go to the Library",
      }),
      { host: status, onAction: (action) => action === "primary" && ctx.navigate(href("library")) },
    );
  } else {
    load();
  }

  return {
    title: "First-run setup",
    heading,
    page,
    // A draft keeps the step and the retention. Passwords and the cookies file never go in one.
    draft: () => (dirty() ? { eligible: true, sensitive: false, value: { step, values: { keep_last: values().keep_last } } } : null),
    canLeave() {
      if (!dirty()) return true;
      const { answer } = states.render(stateOf("dirty", { message: "Setup has not been saved." }));
      return answer.then((discard) => {
        if (discard) discarded = true;
        return discard;
      });
    },
    update: follow,
    unmount() {
      mounted = false;
    },
  };
}

// fileField draws the cookies file control in the shape feed-fields.js gives other fields, so
// showError works on it.
function fileField(field, id) {
  const help = h("p", { class: "ps-field-help", id: `${id}-help` }, field.help);
  const error = h("p", { class: "ps-field-error", id: `${id}-error`, hidden: true });
  const control = h("input", { type: "file", id, name: field.name, accept: ".txt,text/plain", "aria-describedby": help.id });
  const wrap = h("div", { class: "ps-field", "data-field": field.name }, h("label", { for: id }, field.label), control, help, error);
  return { wrap, control, error, help, notes: [] };
}

// errorText is the message of an error answer: the configuration API's {"error": "text"} or the
// pkg/apierror body.
function errorText(body) {
  if (typeof body?.error === "string") return body.error;
  return body?.error?.message ?? "";
}
