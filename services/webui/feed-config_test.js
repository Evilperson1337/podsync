import { change, mount, press, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { readFileSync } from "node:fs";
import { createStateView } from "./state-view.js";
import { createFeeds } from "./feeds.js";
import { ADMINISTRATOR, LISTENER, href } from "./routes.js";
import { mountFeedConfig } from "./feed-config.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

// Test data: the server's feed schema (kept current by a Go test), GET /api/config and the answers
// of the configuration API, as services/admin/config_api.go gives them.
const SCHEMA = JSON.parse(readFileSync(new URL("./testdata/feed-schema.json", import.meta.url), "utf8"));
const SECRET = "__podsync_secret_unchanged__";
const FEED = {
  url: "https://www.youtube.com/@show",
  format: "audio",
  update_period: "8h",
  page_size: 10,
  opml: false,
  clean: { keep_last: 20 },
  custom: { title: "The Show", subcategories: ["News", "Tech"] },
  signature_rules: [{ file: "intro.wav", action: "cut_before" }],
};
const DOCUMENT = {
  server: { hostname: "https://pods.example" },
  tokens: { youtube: SECRET },
  admin: { password_hash: SECRET },
  cleanup: { keep_last: 40 },
  feeds: { "my show": FEED, other: { url: "https://vimeo.com/channels/x" } },
};
const CONFIG = {
  path: "/etc/podsync/config.toml",
  format: "toml",
  version: "aaaaaaaaaaaaaaaa1",
  document: DOCUMENT,
  env_overrides: [{ path: ["feeds", "my show", "page_size"], variable: "PODSYNC__FEEDS__MY_SHOW__PAGE_SIZE" }],
  pending_restart: [],
};
const LIBRARY = { feeds: [{ id: "my show", title: "The Show", schedule: "@every 8h", next_run: "2026-12-12T18:00:00Z" }, { id: "other", title: "Other" }] };

const ok = (body, method = "GET") => ({ status: 200, ok: true, method, body });
const clone = (value) => structuredClone(value);

// setup mounts the page on a shell, as app.js does. answers maps "METHOD path" to replies in order;
// the last reply repeats. A reply may be a function of the request.
function setup({ role = ADMINISTRATOR, feedId = "my show", search = "", draft = null, schema = SCHEMA, answers = {} } = {}) {
  const queues = {
    "GET /api/schema": [ok(schema)],
    "GET /api/config": [ok(CONFIG)],
    "GET /api/v1/library": [ok(LIBRARY)],
    "GET /api/feeds/my%20show/signatures": [ok({ files: [{ name: "intro.wav" }, { name: "outro.wav" }], directory: "/data/my show/signatures" })],
    "POST /api/config/validate": [ok({ valid: true }, "POST")],
    "PUT /api/config": [({ body }) => ok({ version: "bbbbbbbbbbbbbbbb2", feeds_updated: ["my show"], saved: body }, "PUT")],
    ...answers,
  };
  const calls = [];
  const api = {
    request: async (path, { method = "GET", body } = {}) => {
      const key = `${method} ${path.split("?")[0]}`;
      calls.push({ key, path, body });
      const queue = queues[key] ?? [{ status: 404, ok: false, method, body: null }];
      const reply = queue.length > 1 ? queue.shift() : queue[0];
      return typeof reply === "function" ? reply({ path, body }) : reply;
    },
  };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/feeds/my%20show/settings", search } });
  const replaced = [];
  const navigated = [];
  const view = mountFeedConfig({
    api,
    states,
    feeds: createFeeds({ api }),
    role,
    params: { feedId },
    search,
    draft,
    replace: (s) => replaced.push(s),
    navigate: (p) => navigated.push(p),
    back: "/app/feeds/my%20show?status=failed",
  });
  shell.stage.append(view.page);
  return { shell, view, page: view.page, calls, replaced, navigated, said: () => shell.announcer.textContent };
}

const settle = async () => {
  for (let i = 0; i < 8; i++) await new Promise((resolve) => setTimeout(resolve, 0));
};
const control = (page, name) => page.querySelectorAll("[name]").find((el) => el.getAttribute("name") === name);
const fill = (page, name, value) => change(control(page, name), value);
const button = (root, text) => root.querySelectorAll("button").find((b) => b.textContent.trim() === text);
const tab = (page, label) => page.querySelectorAll("[role=tab]").find((t) => t.textContent.startsWith(label));
const selectedTab = (page) => page.querySelector("[role=tab][aria-selected=true]").textContent;
const errorOf = (page, name) => {
  const field = page.querySelectorAll("[data-field]").find((el) => el.getAttribute("data-field") === name);
  const error = field.querySelector(".ps-field-error");
  return error.hidden ? "" : error.textContent;
};
const submit = (page) => page.querySelector("form").requestSubmit();
const puts = (calls) => calls.filter((c) => c.key === "PUT /api/config");
// The shared renderer's dialog, not the page's own.
const dialog = (shell) => shell.querySelectorAll("ps-confirm").find((el) => !el.closest(".ps-feed-config"));
const pageDialog = (page) => page.querySelector("ps-confirm");

// --- Loading. ---

test("loads the schema, the configuration and the Library, and shows the feed's settings", async () => {
  const { page, view, calls } = setup();
  assert.equal(view.title, "Feed configuration");
  assert.ok(page.querySelector("ps-skeleton"), "loading first");
  await settle();
  assert.deepEqual(calls.map((c) => c.key).slice(0, 3).sort(), ["GET /api/config", "GET /api/schema", "GET /api/v1/library"]);
  assert.equal(view.heading.textContent, "The Show");
  assert.equal(page.querySelector(".ps-feed-config-back").getAttribute("href"), "/app/feeds/my%20show?status=failed");
  // The design's sections, as tabs, the first selected.
  assert.deepEqual(
    page.querySelectorAll("[role=tab]").map((t) => t.textContent),
    ["Source & output", "Schedule & retention", "Filters", "Metadata", "Processing", "Publishing & access", "Advanced"],
  );
  assert.equal(selectedTab(page), "Source & output");
  // The feed's values, each in its control.
  assert.equal(control(page, "url").value, FEED.url);
  assert.equal(control(page, "format").value, "audio");
  assert.equal(control(page, "custom.title").value, "The Show");
  assert.equal(control(page, "custom.subcategories").value, "News\nTech");
  assert.equal(control(page, "clean.keep_last").value, "20");
  assert.equal(control(page, "clean.keep_last").getAttribute("placeholder"), "Server setting: 40");
  assert.equal(control(page, "opml").checked, false);
  assert.equal(control(page, "signature_rules.0.file").value, "intro.wav");
  assert.equal(control(page, "signature_rules.0.action").value, "cut_before");
  // A value the list does not offer is kept and shown as the file has it.
  assert.equal(control(page, "update_period").value, "8h");
  assert.ok(control(page, "update_period").textContent.includes("8h (as saved)"));
  // The schema's descriptions are the help.
  assert.ok(page.textContent.includes("Number of episodes checked per update"));
  // The summary beside the form, with the live schedule from the Library.
  const facts = page.querySelector(".ps-feed-config-facts").textContent;
  assert.ok(facts.includes("audio · high"));
  assert.ok(facts.includes("Keep 20"));
  assert.ok(facts.includes("Every 8 hours"));
  // The selector lists the configured feeds.
  assert.deepEqual(page.querySelector("ps-publication-selector").feeds, [
    { id: "my show", title: "The Show" },
    { id: "other", title: "Other" },
  ]);
  // No secret reaches the page.
  assert.ok(!page.textContent.includes(SECRET));
});

test("an option set by an environment variable is shown read-only, with the variable and the reason", async () => {
  const { page } = setup();
  await settle();
  const pageSize = control(page, "page_size");
  assert.equal(pageSize.value, "10");
  assert.ok(pageSize.hasAttribute("disabled"));
  const note = page.querySelector(".ps-feed-config-env");
  assert.ok(note.textContent.includes("PODSYNC__FEEDS__MY_SHOW__PAGE_SIZE"));
  assert.ok(note.textContent.includes("The environment variable wins over the saved setting"));
  assert.ok(pageSize.getAttribute("aria-describedby").includes(note.id));
});

test("a feed that is not in the configuration is not found, with a way to the Library", async () => {
  const { page, view, navigated } = setup({ feedId: "gone" });
  await settle();
  assert.equal(view.heading.textContent, "Feed not found");
  const state = page.querySelector('[data-state="empty"]');
  assert.ok(state.textContent.includes("gone"));
  button(state, "Go to the Library").click();
  assert.deepEqual(navigated, [href("library")]);
});

test("a failed load shows the failure with Try again; a listener is refused without a request", async () => {
  const broken = { status: 500, ok: false, method: "GET", body: { error: "failed to read the configuration file" } };
  const { page, calls } = setup({ answers: { "GET /api/config": [broken, ok(CONFIG)] } });
  await settle();
  const panel = page.querySelector("ps-error-panel");
  assert.equal(panel.message, "failed to read the configuration file");
  button(panel, "Try again").click();
  await settle();
  assert.equal(control(page, "url").value, FEED.url);
  assert.equal(calls.filter((c) => c.key === "GET /api/config").length, 2);

  reset();
  const listener = setup({ role: LISTENER });
  await settle();
  assert.deepEqual(listener.calls, []);
  assert.ok(listener.page.querySelector('[data-state="permission"]'));
});

// --- Sections. ---

test("the section is in the address: a deep link opens it, and choosing another replaces it", async () => {
  const { page, replaced } = setup({ search: "?section=filters" });
  await settle();
  assert.equal(selectedTab(page), "Filters");
  press(tab(page, "Filters"), "ArrowDown");
  assert.equal(selectedTab(page), "Metadata");
  assert.equal(replaced.at(-1), "?section=metadata");
  tab(page, "Source & output").click();
  assert.equal(replaced.at(-1), "", "the first section needs no query");
});

test("Back and Forward between sections follow the address", async () => {
  const { page, view } = setup();
  await settle();
  view.update("?section=advanced");
  assert.equal(selectedTab(page), "Advanced");
  view.update("?section=nonsense");
  assert.equal(selectedTab(page), "Source & output");
});

// --- Saving. ---

test("saving writes only the changed options, keeps secrets masked, and says so politely", async () => {
  const { page, calls, said, shell } = setup();
  await settle();
  fill(page, "custom.title", "A New Title");
  fill(page, "filters.min_duration", "120");
  assert.ok(page.querySelector(".ps-feed-config-changes").textContent.includes("Podcast title"));
  submit(page);
  await settle();
  const [put] = puts(calls);
  assert.equal(put.body.version, "aaaaaaaaaaaaaaaa1");
  const sent = put.body.document;
  assert.deepEqual(sent.feeds["my show"], { ...FEED, custom: { ...FEED.custom, title: "A New Title" }, filters: { min_duration: 120 } });
  assert.deepEqual(sent.feeds.other, DOCUMENT.feeds.other, "another feed is untouched");
  assert.equal(sent.tokens.youtube, SECRET, "a masked secret goes back masked, so the server keeps it");
  assert.equal(sent.admin.password_hash, SECRET);
  assert.ok(shell.querySelectorAll("ps-notice").some((notice) => notice.tone === "success" && notice.message.startsWith("Saved the settings of")));
  assert.ok(said().includes("Saved"));
  assert.equal(page.querySelector(".ps-feed-config-changes").textContent, "No unsaved changes");
  assert.equal(page.querySelector("ps-revision-form").baseRevision, "aaaaaaaaaaaaaaaa1", "the file was read again after saving");
});

test("a schedule change says the new schedule is live, with the next update from the Library", async () => {
  const later = { feeds: [{ ...LIBRARY.feeds[0], schedule: "0 * * * *", next_run: "2026-12-12T13:00:00Z" }] };
  const { page, calls, said } = setup({ answers: { "GET /api/v1/library": [ok(LIBRARY), ok(later)] } });
  await settle();
  fill(page, "schedule_mode", "cron");
  fill(page, "cron_schedule", "0 * * * *");
  submit(page);
  await settle();
  const feed = puts(calls)[0].body.document.feeds["my show"];
  assert.equal(feed.cron_schedule, "0 * * * *");
  assert.equal(feed.update_period, undefined, "a cron schedule replaces the interval");
  const result = page.querySelector(".ps-feed-config-result").textContent;
  assert.ok(result.includes("The new schedule is live"));
  assert.ok(result.includes("Next update"));
  assert.ok(said().includes("The new schedule is live"));
});

test("a restart-only section and a partial reload are reported after saving", async () => {
  const { page } = setup({ answers: { "PUT /api/config": [ok({ version: "b2", pending_restart: ["server"], reload_error: "feed x: bad" }, "PUT")] } });
  await settle();
  fill(page, "custom.title", "x");
  submit(page);
  await settle();
  const result = page.querySelector(".ps-feed-config-result").textContent;
  assert.ok(result.includes("Restart Podsync to apply the saved changes to: server"));
  assert.ok(result.includes("could not apply all of it yet: feed x: bad"));
});

test("a 422 puts each issue under its field, on its section, marked and focused", async () => {
  const invalid = {
    status: 422,
    ok: false,
    method: "PUT",
    body: { error: "the configuration is not valid", validation: { valid: false, errors: [{ path: ["feeds", "my show", "cron_schedule"], message: "invalid cron expression" }, { message: "ffmpeg not found" }] } },
  };
  const { page, said } = setup({ answers: { "PUT /api/config": [invalid] } });
  await settle();
  fill(page, "schedule_mode", "cron");
  fill(page, "cron_schedule", "every day");
  tab(page, "Metadata").click();
  submit(page);
  await settle();
  assert.equal(errorOf(page, "cron_schedule"), "invalid cron expression");
  assert.equal(selectedTab(page), "Schedule & retention!, needs attention");
  assert.equal(globalThis.document.activeElement, control(page, "cron_schedule"));
  assert.equal(control(page, "cron_schedule").getAttribute("aria-invalid"), "true");
  assert.ok(page.querySelector(".ps-feed-config-result ps-error-panel").message.includes("ffmpeg not found"));
  assert.equal(said(), "Nothing was saved. Podsync found 2 problems.");
  // Correcting the field takes its error and the section's mark away.
  fill(page, "cron_schedule", "0 * * * *");
  assert.equal(errorOf(page, "cron_schedule"), "");
  assert.deepEqual(page.querySelector("ps-tabs").invalid, []);
});

test("the form's own checks stop a save before the server, on the right section", async () => {
  const { page, calls, said } = setup();
  await settle();
  fill(page, "filters.max_age", "soon");
  fill(page, "silence.threshold_db", "quiet");
  submit(page);
  await settle();
  assert.equal(puts(calls).length, 0);
  assert.equal(errorOf(page, "filters.max_age"), "Enter a whole number, 0 or more.");
  assert.equal(errorOf(page, "silence.threshold_db"), "Enter a number, such as 0.5 or -40.");
  assert.deepEqual(page.querySelector("ps-tabs").invalid, ["filters", "processing"]);
  assert.equal(globalThis.document.activeElement, control(page, "filters.max_age"));
  assert.equal(said(), "2 fields need attention. Nothing was saved.");
  fill(page, "filters.max_age", "30");
  assert.equal(errorOf(page, "filters.max_age"), "");
  assert.deepEqual(page.querySelector("ps-tabs").invalid, ["processing"]);
});

test("Check asks the server without saving and reports what it says", async () => {
  const { page, calls, said } = setup({ answers: { "POST /api/config/validate": [ok({ valid: true, restart_required: [] }, "POST")] } });
  await settle();
  fill(page, "custom.author", "Someone");
  button(page, "Check").click();
  await settle();
  const validate = calls.find((c) => c.key === "POST /api/config/validate");
  assert.equal(validate.body.document.feeds["my show"].custom.author, "Someone");
  assert.equal(puts(calls).length, 0);
  assert.ok(said().startsWith("The settings are valid."));
});

test("a 409 shows the conflict, blocks saving, compares labelled values and rebases on purpose", async () => {
  const newer = clone(CONFIG);
  newer.version = "cccccccccccccccc3";
  newer.document.feeds["my show"].custom.author = "Server Author";
  newer.document.feeds["my show"].custom.title = "Server Title";
  const conflict = { status: 409, ok: false, method: "PUT", body: { error: "the configuration file was changed since it was loaded", current: newer } };
  const { page, calls, said } = setup({
    answers: { "PUT /api/config": [conflict, ({ body }) => ok({ version: "d4", saved: body }, "PUT")], "GET /api/config": [ok(CONFIG), ok(newer)] },
  });
  await settle();
  fill(page, "custom.title", "My Title");
  submit(page);
  await settle();
  const host = page.querySelector(".ps-feed-config-conflict");
  assert.ok(host.textContent.includes("A newer configuration exists"));
  // Saving again is blocked until the user compares.
  submit(page);
  await settle();
  assert.equal(puts(calls).length, 1);
  assert.equal(said(), "A newer configuration exists. Compare it before saving again.");

  button(host, "Compare revisions").click();
  await settle();
  const sides = page.querySelectorAll(".ps-config-side");
  assert.ok(sides[0].textContent.includes("Your draft, not saved"));
  assert.ok(sides[0].textContent.includes("Podcast title: My Title"));
  assert.ok(sides[1].textContent.includes("On the server now (revision cccccccccccc)"));
  assert.ok(sides[1].textContent.includes("Podcast title: Server Title"));
  assert.ok(sides[1].textContent.includes("Also changed there: Author"));

  button(page, "Apply my changes to the newer version").click();
  await settle();
  assert.equal(control(page, "custom.title").value, "My Title", "the draft's change stays");
  assert.equal(control(page, "custom.author").value, "Server Author", "the server's other change is taken");
  assert.ok(said().includes("now build on revision cccccccccccc"));
  submit(page);
  await settle();
  const second = puts(calls)[1].body;
  assert.equal(second.version, "cccccccccccccccc3");
  assert.equal(second.document.feeds["my show"].custom.title, "My Title");
  assert.equal(second.document.feeds["my show"].custom.author, "Server Author");
});

test("with no connection nothing is saved, every value stays, and Try again saves", async () => {
  const lost = { status: 0, ok: false, method: "PUT", body: null };
  const { page, calls, view } = setup({ answers: { "PUT /api/config": [lost, ok({ version: "b2" }, "PUT")] } });
  await settle();
  fill(page, "custom.title", "Offline edit");
  submit(page);
  await settle();
  const panel = page.querySelector(".ps-feed-config-result ps-error-panel");
  assert.equal(panel.message, "Podsync could not be reached. Nothing was saved, and your changes are still here.");
  assert.equal(control(page, "custom.title").value, "Offline edit");
  assert.ok(view.draft(), "the draft is still offered");
  button(panel, "Try again").click();
  await settle();
  assert.equal(puts(calls).length, 2);
});

// --- Dangerous changes. ---

test("keeping fewer episodes asks first, stating the deletion; Cancel saves nothing", async () => {
  const { page, shell, calls } = setup();
  await settle();
  fill(page, "clean.keep_last", "5");
  submit(page);
  await settle();
  const question = dialog(shell);
  assert.ok(question.textContent.includes("Keep fewer episodes?"));
  assert.ok(question.textContent.includes("keeps its newest 20 now. After its next update it keeps only its newest 5"));
  assert.ok(question.textContent.includes("This cannot be undone."));
  button(question, "Cancel").click();
  await settle();
  assert.equal(puts(calls).length, 0);

  submit(page);
  await settle();
  button(dialog(shell), "Keep fewer episodes").click();
  await settle();
  assert.deepEqual(puts(calls)[0].body.document.feeds["my show"].clean, { keep_last: 5 });
});

// --- Hooks: only the deployment's allow-list. ---

const ALLOWED = [
  { name: "notify", command: ["curl", "https://hooks.example"] },
  { name: "archive", command: ["echo archive"], shell: "sh" },
];
const withHooks = (feed = FEED) => ({ "GET /api/config": [ok({ ...CONFIG, document: { ...DOCUMENT, hooks: { allow: ALLOWED }, feeds: { ...DOCUMENT.feeds, "my show": feed } } })] });
const optionValues = (select) => [...select.querySelectorAll("option")].map((option) => option.value);

test("every allowed hook can be chosen, and nothing else", async () => {
  const { page, calls } = setup({ search: "?section=advanced", answers: withHooks() });
  await settle();
  button(page, "Add hook after download").click();
  const select = control(page, "post_episode_download.0.name");
  assert.deepEqual(optionValues(select), ["", "notify", "archive"], "the allow-list, in its order, and no other command");
  assert.equal(control(page, "post_episode_download.0.command"), undefined, "a new hook cannot be given a command");
  assert.equal(control(page, "post_episode_download.0.shell"), undefined);
  for (const { name } of ALLOWED) {
    fill(page, "post_episode_download.0.name", name);
    assert.equal(select.value, name);
  }
  submit(page);
  await settle();
  assert.equal(pageDialog(page)?.hasAttribute("open") ?? false, false, "choosing an allowed hook asks nothing more");
  assert.deepEqual(puts(calls)[0].body.document.feeds["my show"].post_episode_download, [{ name: "archive" }]);
});

test("a command from the configuration file is shown read-only and kept", async () => {
  const feed = { ...FEED, post_episode_download: [{ command: ["echo", "from the file"], timeout: 30 }] };
  const { page, calls } = setup({ search: "?section=advanced", answers: withHooks(feed) });
  await settle();
  const command = control(page, "post_episode_download.0.command");
  assert.equal(command.value, "echo\nfrom the file");
  assert.equal(command.disabled, true);
  assert.equal(control(page, "post_episode_download.0.timeout").disabled, true);
  assert.equal(control(page, "post_episode_download.0.name"), undefined, "it is not offered the allow-list either");
  assert.ok(page.textContent.includes("Written in the configuration file"));

  button(page, "Add hook after download").click();
  fill(page, "post_episode_download.1.name", "notify");
  submit(page);
  await settle();
  assert.deepEqual(puts(calls)[0].body.document.feeds["my show"].post_episode_download, [{ command: ["echo", "from the file"], timeout: 30 }, { name: "notify" }]);
});

test("with no allowed hooks there is nothing to add", async () => {
  const { page } = setup({ search: "?section=advanced" });
  await settle();
  assert.equal(button(page, "Add hook after download"), undefined);
  assert.ok(page.textContent.includes("No hooks are allowed"));
});

// --- Lists of tables. ---

test("signature rules are added, moved and removed, with focus where it helps", async () => {
  const { page, calls, said } = setup({ search: "?section=processing" });
  await settle();
  assert.deepEqual(page.querySelector("datalist").querySelectorAll("option").map((o) => o.value), ["intro.wav", "outro.wav"]);
  assert.equal(control(page, "signature_rules.0.file").getAttribute("list"), page.querySelector("datalist").id);
  button(page, "Add signature rule").click();
  assert.equal(globalThis.document.activeElement, control(page, "signature_rules.1.file"));
  assert.equal(said(), "Signature rule 2 added.");
  fill(page, "signature_rules.1.file", "outro.wav");
  fill(page, "signature_rules.1.action", "cut_after");
  const move = page.querySelectorAll("button").find((b) => b.getAttribute("aria-label") === "Move Signature rule 2 up");
  move.click();
  assert.equal(globalThis.document.activeElement.getAttribute("aria-label"), "Move Signature rule 1 down", "focus stays with the moved rule");
  assert.equal(control(page, "signature_rules.0.file").value, "outro.wav");
  page.querySelectorAll("button").find((b) => b.getAttribute("aria-label") === "Remove Signature rule 2").click();
  assert.equal(control(page, "signature_rules.1.file"), undefined);
  assert.equal(globalThis.document.activeElement.getAttribute("aria-label"), "Remove Signature rule 1");
  submit(page);
  await settle();
  assert.deepEqual(puts(calls)[0].body.document.feeds["my show"].signature_rules, [{ file: "outro.wav", action: "cut_after" }]);
});

// --- Older spellings. ---

test("a feed using feed_custom and the flat SponsorBlock keys is shown and saved under the current names", async () => {
  const config = clone(CONFIG);
  config.document.feeds["my show"] = { url: FEED.url, custom: { title: "Old", sponsorBlockEnabled: true }, feed_custom: { title: "Alias Title" } };
  const { page, calls } = setup({ answers: { "GET /api/config": [ok(config)] } });
  await settle();
  assert.ok(page.querySelector(".ps-feed-config-notices ps-notice").message.includes("older option names"));
  assert.equal(control(page, "custom.title").value, "Alias Title");
  assert.equal(control(page, "custom.sponsorblock.enabled").checked, true);
  fill(page, "custom.author", "A");
  submit(page);
  await settle();
  assert.deepEqual(puts(calls)[0].body.document.feeds["my show"], { url: FEED.url, custom: { title: "Alias Title", author: "A", sponsorblock: { enabled: true } } });
});

// --- Drafts and leaving. ---

test("a secret option is never shown or kept in a draft; the draft keeps the section and the rest", async () => {
  const schema = clone(SCHEMA);
  schema.properties.feeds.additionalProperties.properties.custom.properties.ownerEmail["x-secret"] = true;
  const config = clone(CONFIG);
  config.document.feeds["my show"].custom.ownerEmail = SECRET;
  const { page, view } = setup({ schema, search: "?section=metadata", answers: { "GET /api/config": [ok(config)] } });
  await settle();
  const email = control(page, "custom.ownerEmail");
  assert.equal(email.getAttribute("type"), "password");
  assert.equal(email.value, "");
  assert.equal(email.getAttribute("placeholder"), "Set (hidden). Type a new value to replace it.");
  assert.equal(view.draft(), null, "nothing to keep before an edit");
  fill(page, "custom.ownerEmail", "new@example.com");
  fill(page, "custom.author", "Kept");
  const { value } = view.draft();
  assert.equal(value.section, "metadata");
  assert.equal(value.values["custom.author"], "Kept");
  assert.ok(!("custom.ownerEmail" in value.values));
  assert.ok(!JSON.stringify(value).includes("new@example.com"));
});

test("a kept draft comes back on its section", async () => {
  const { page } = setup({ draft: { section: "filters", values: { "filters.title": "Weekly", "signature_rules.0.file": "b.wav", "signature_rules.1.file": "c.wav" } } });
  await settle();
  assert.equal(selectedTab(page), "Filters");
  assert.equal(control(page, "filters.title").value, "Weekly");
  assert.equal(control(page, "signature_rules.1.file").value, "c.wav");
  assert.equal(control(page, "custom.title").value, "The Show", "values the draft lacks come from the file");
});

test("leaving with unsaved changes asks: Keep editing stays, Discard changes leaves", async () => {
  const { page, view, shell } = setup();
  await settle();
  assert.equal(view.canLeave(), true);
  fill(page, "custom.title", "Unsaved");
  const keep = view.canLeave();
  assert.ok(dialog(shell).textContent.includes("Your changes to this feed have not been saved."));
  button(dialog(shell), "Keep editing").click();
  assert.equal(await keep, false);
  const leave = view.canLeave();
  button(dialog(shell), "Discard changes").click();
  assert.equal(await leave, true);
  assert.equal(view.draft(), null);
});

test("Discard asks, then puts the file's values back", async () => {
  const { page, said } = setup();
  await settle();
  fill(page, "custom.title", "Changed");
  button(page, "Discard").click();
  await settle();
  button(pageDialog(page), "Discard changes").click();
  await settle();
  assert.equal(control(page, "custom.title").value, "The Show");
  assert.equal(said(), "Your changes were discarded.");
});

test("Switch podcast opens the other feed's settings", async () => {
  const { page, navigated } = setup();
  await settle();
  page.querySelector("ps-publication-selector").dispatchEvent(new CustomEvent("ps-select", { detail: { id: "other" }, bubbles: true }));
  assert.deepEqual(navigated, ["/app/feeds/other/settings"]);
});

// --- Audio profiles. ---

const PROFILE = { id: 7, name: "Talk", revision: 2, updated_at: "2026-12-12T10:00:00Z", settings: { "silence.enabled": true, "silence.min_seconds": 3 } };
const PREVIEW = {
  feed_id: "my show",
  profile: PROFILE,
  token: "tok-1",
  changes: [
    { field: "silence.enabled", current: null, profile: true },
    { field: "silence.min_seconds", current: null, profile: 3 },
    { field: "signature_rules", current: [{ file: "intro.wav", action: "cut_before" }], profile: null },
  ],
};
const profileAnswers = (extra = {}) => ({
  "GET /api/v1/profiles": [ok({ profiles: [PROFILE] })],
  "GET /api/v1/feeds/my%20show/profile": [ok({ profile: null })],
  "GET /api/v1/feeds/my%20show/profile-preview": [ok(PREVIEW)],
  ...extra,
});
const panel = (page) => page.querySelector(".ps-feed-profiles");

test("copying a profile previews every changed setting, copies with the token and shows the saved values", async () => {
  const copiedFeed = { ...FEED, silence: { enabled: true, min_seconds: 3 }, signature_rules: undefined };
  const { page, calls, said } = setup({
    search: "?section=processing",
    answers: profileAnswers({
      "GET /api/config": [ok(CONFIG), ok({ ...CONFIG, version: "c3", document: { ...DOCUMENT, feeds: { ...DOCUMENT.feeds, "my show": copiedFeed } } })],
      "POST /api/v1/feeds/my%20show/profile": [ok({ copied: PREVIEW.changes, reload_error: "" }, "POST")],
      "GET /api/v1/feeds/my%20show/profile": [ok({ profile: null }), ok({ profile: { profile_id: 7, profile_name: "Talk", copied_revision: 2, profile_revision: 2, copied_at: "2026-12-12T11:00:00Z" } })],
    }),
  });
  await settle();
  const host = panel(page);
  assert.equal(host.hidden, false);
  assert.ok(host.textContent.includes("These settings were not copied from a profile."));
  button(host, "Preview copy").click();
  await settle();
  assert.ok(calls.some((c) => c.path === "/api/v1/feeds/my%20show/profile-preview?profile_id=7"));
  const rows = host.querySelectorAll("tbody tr").map((row) => row.querySelectorAll("th, td").map((cell) => cell.textContent));
  assert.deepEqual(rows, [
    ["Shorten long silences", "Not set (default)", "On"],
    ["Shortest silence (seconds)", "Not set (default)", "3"],
    ["Signature rules", "intro.wav (cut_before)", "Not set (default)"],
  ]);
  assert.equal(said(), "Copying “Talk” changes 3 settings. Nothing is saved until you copy.");
  assert.equal(calls.filter((c) => c.key === "POST /api/v1/feeds/my%20show/profile").length, 0, "the preview writes nothing");

  button(host, "Copy into this feed").click();
  await settle();
  const post = calls.find((c) => c.key === "POST /api/v1/feeds/my%20show/profile");
  assert.deepEqual(post.body, { profile_id: 7, preview_token: "tok-1" });
  assert.equal(control(page, "silence.min_seconds").value, "3", "the form shows the copied values");
  assert.ok(host.textContent.includes("Copied from “Talk”"));
  assert.match(said(), /^Copied “Talk” into this feed\./);
  assert.equal(puts(calls).length, 0, "the copy is the server's save, not the form's");
});

test("a stale preview is refused and says to preview again; nothing is reloaded", async () => {
  const { page, calls, said } = setup({
    search: "?section=processing",
    answers: profileAnswers({
      "POST /api/v1/feeds/my%20show/profile": [{ status: 409, ok: false, method: "POST", body: { error: { kind: "conflict", message: "changed" } } }],
    }),
  });
  await settle();
  button(panel(page), "Preview copy").click();
  await settle();
  const configLoads = calls.filter((c) => c.key === "GET /api/config").length;
  button(panel(page), "Copy into this feed").click();
  await settle();
  assert.match(said(), /changed since the preview\. Nothing was copied; preview it again\./);
  assert.equal(panel(page).querySelector("table"), null, "the stale preview is withdrawn");
  assert.equal(calls.filter((c) => c.key === "GET /api/config").length, configLoads);
});

test("profiles wait for unsaved changes, and saving one sends the feed's saved Processing settings", async () => {
  const { page, calls, said } = setup({
    search: "?section=processing",
    answers: profileAnswers({ "POST /api/v1/profiles": [{ status: 201, ok: true, method: "POST", body: { ...PROFILE, id: 8, name: "Mine" } }] }),
  });
  await settle();
  fill(page, "custom.title", "Changed");
  button(panel(page), "Preview copy").click();
  await settle();
  assert.equal(said(), "Save or discard your changes before using profiles.");
  assert.ok(!calls.some((c) => c.key === "GET /api/v1/feeds/my%20show/profile-preview"));
  fill(page, "custom.title", "The Show");
  change(panel(page).querySelector("input"), "Mine");
  button(panel(page), "Save as new profile").click();
  await settle();
  const post = calls.find((c) => c.key === "POST /api/v1/profiles");
  assert.deepEqual(post.body, { name: "Mine", settings: { signature_rules: [{ file: "intro.wav", action: "cut_before" }] } });
  assert.equal(said(), "Saved this feed's Processing settings as “Mine”.");
});

test("without profile routes the panel stays hidden", async () => {
  const { page } = setup({ search: "?section=processing" });
  await settle();
  assert.equal(panel(page).hidden, true);
});
