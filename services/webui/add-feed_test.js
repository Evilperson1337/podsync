import { change, mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { createFeeds } from "./feeds.js";
import { ADMINISTRATOR, LISTENER } from "./routes.js";
import { mountAddFeed } from "./add-feed.js";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

// Test data: GET /api/schema (the feed options the form reads), GET /api/config and the answers
// of the configuration API, as services/admin/config_api.go gives them.
const prop = (type, description, extra = {}) => ({ type, description, ...extra });
const SCHEMA = {
  properties: {
    feeds: {
      additionalProperties: {
        properties: {
          url: prop("string", "Channel, playlist, user or show URL."),
          page_size: prop("integer", "Episodes checked per update."),
          update_period: prop("string", "How often to check.", { format: "duration" }),
          cron_schedule: prop("string", "Cron expression for updates."),
          quality: prop("string", "Download quality.", { enum: ["high", "low"] }),
          max_height: prop("integer", "Maximum video height."),
          format: prop("string", "Episode format.", { enum: ["audio", "video", "custom"] }),
          clean: { properties: { keep_last: prop("integer", "Episodes to keep.") } },
          filters: { properties: { title: prop("string", "Title filter."), min_duration: prop("integer", "Minimum duration.") } },
          custom: { properties: { title: prop("string", "Podcast title."), author: prop("string", "Author."), cover_art: prop("string", "Artwork.") } },
          opml: prop("boolean", "Include in OPML."),
          private_feed: prop("boolean", "Not indexed."),
        },
      },
    },
    tokens: { "x-secret": true },
  },
};
const DOCUMENT = {
  server: { hostname: "https://pods.example" },
  tokens: { youtube: "__podsync_secret_unchanged__" },
  cleanup: { keep_last: 40 },
  feeds: { talk: { url: "https://rumble.com/c/TalkDaily", format: "video" } },
};
const CONFIG = { path: "/etc/podsync/config.toml", format: "toml", version: "aaaaaaaaaaaaaaaa1", document: DOCUMENT };
const PREVIEW = `[feeds]\n\n  [feeds.creator]\n  url = "https://www.youtube.com/@creator"\n\n[tokens]\nyoutube = "SECRET-KEY"\n`;

const ok = (body, method = "GET") => ({ status: 200, ok: true, method, body });
const SOURCE = "https://www.youtube.com/@creator";
const CHECKED = ok({ valid: true, provider: "youtube", kind: "channel" });

// setup mounts the page on a shell, as app.js does. answers maps "METHOD path" (without the query)
// to replies in order; the last reply repeats. A reply may be a function of the request.
function setup({ role = ADMINISTRATOR, search = "", draft = null, answers = {} } = {}) {
  const queues = {
    "GET /api/schema": [ok(SCHEMA)],
    "GET /api/config": [ok(CONFIG)],
    "GET /api/feed-url": [CHECKED],
    "POST /api/config/validate": [ok({ valid: true, preview: PREVIEW }, "POST")],
    "PUT /api/config": [ok({ version: "bbbbbbbbbbbbbbbb2", feeds_added: ["creator"] }, "PUT")],
    "POST /api/feeds/creator/update": [{ status: 202, ok: true, method: "POST", body: { queued: true, operation_id: "op-1" } }],
    "GET /api/v1/library": [ok({ feeds: [{ id: "talk", title: "Talk Daily" }] })],
    ...answers,
  };
  const calls = [];
  const api = {
    request: async (path, { method = "GET", body, signal } = {}) => {
      const key = `${method} ${path.split("?")[0]}`;
      calls.push({ key, path, body, signal });
      const queue = queues[key] ?? [{ status: 404, ok: false, method, body: null }];
      const reply = queue.length > 1 ? queue.shift() : queue[0];
      return typeof reply === "function" ? reply({ path, body, signal }) : reply;
    },
  };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/feeds/new", search } });
  const finish = new Set();
  const tracked = [];
  const operations = {
    track: (id, label, options) => tracked.push({ id, label, ...options }),
    onFinish: (fn) => (finish.add(fn), () => finish.delete(fn)),
    list: () => tracked.map(({ id, label }) => ({ id, label, error: "The update failed. The Podsync log has the details." })),
  };
  const pushed = [];
  const replaced = [];
  const view = mountAddFeed({
    api,
    states,
    operations,
    feeds: createFeeds({ api }),
    role,
    search,
    draft,
    push: (s) => pushed.push(s),
    replace: (s) => replaced.push(s),
    navigate: () => {},
    checkDelay: 0,
  });
  shell.stage.append(view.page);
  const end = (state, id = "op-1") => [...finish].forEach((fn) => fn({ id, label: "Update creator", state }));
  return { shell, view, page: view.page, calls, tracked, pushed, replaced, end, said: () => shell.announcer.textContent };
}

const settle = async () => {
  for (let i = 0; i < 5; i++) await new Promise((resolve) => setTimeout(resolve, 0));
};
const control = (page, name) => page.querySelectorAll("[name]").find((el) => el.getAttribute("name") === name);
const fill = (page, name, value) => change(control(page, name), value);
const visibleStep = (page) => page.querySelectorAll("section[data-step]").find((s) => !s.hidden)?.getAttribute("data-step");
const button = (root, text) => root.querySelectorAll("button").find((b) => b.textContent.trim() === text);
const errorOf = (page, name) => {
  const field = page.querySelectorAll("[data-field]").find((el) => el.getAttribute("data-field") === name);
  const error = field.querySelector(".ps-field-error");
  return error.hidden ? "" : error.textContent;
};
const submit = (page) => page.querySelector("form").requestSubmit();

// fillSource enters a usable source and waits for its check.
async function fillSource(page, url = SOURCE) {
  fill(page, "url", url);
  await settle();
}

// toReview walks a filled form to Review.
async function toReview(page) {
  await fillSource(page);
  for (let i = 0; i < 3; i++) {
    submit(page);
    await settle();
  }
  assert.equal(visibleStep(page), "review");
}

// --- Loading. ---

test("loads the schema and the configuration, then shows the source step", async () => {
  const { page, view, calls } = setup();
  assert.equal(view.title, "Add feed");
  assert.equal(view.heading.textContent, "Create a podcast");
  assert.ok(page.querySelector("ps-skeleton"), "loading first");
  await settle();
  assert.deepEqual(
    calls.map((c) => c.key),
    ["GET /api/schema", "GET /api/config"],
  );
  assert.equal(visibleStep(page), "source");
  assert.equal(page.querySelector("ps-steps").current, "source");
  assert.equal(page.querySelector(".ps-add-feed-position").textContent, "Step 1 of 5 · Source");
  assert.ok(button(page, "← Back").hidden, "nothing comes before Source");
  // Fields come from the schema, with its descriptions as help.
  assert.equal(control(page, "page_size").getAttribute("inputmode"), "numeric");
  assert.ok(page.textContent.includes("Episodes checked per update."));
  assert.equal(control(page, "clean.keep_last").getAttribute("placeholder"), "Server setting: 40");
  assert.equal(control(page, "custom.lang"), undefined, "an option the schema lacks is not offered");
});

test("a failed load shows the failure with Try again, and no connection says so", async () => {
  const broken = { status: 500, ok: false, method: "GET", body: { error: "failed to read the configuration file" } };
  const { page, calls } = setup({ answers: { "GET /api/config": [broken, ok(CONFIG)] } });
  await settle();
  const panel = page.querySelector("ps-error-panel");
  assert.equal(panel.message, "failed to read the configuration file");
  button(panel, "Try again").click();
  await settle();
  assert.equal(visibleStep(page), "source");
  assert.equal(calls.filter((c) => c.key === "GET /api/config").length, 2);

  reset();
  const lost = setup({ answers: { "GET /api/schema": [{ status: 0, ok: false, method: "GET", body: null }] } });
  await settle();
  assert.equal(lost.page.querySelector("ps-error-panel").message, "Podsync could not be reached.");
});

test("a listener is told the page is not for them, and nothing is requested", async () => {
  const { page, calls } = setup({ role: LISTENER });
  await settle();
  assert.deepEqual(calls, []);
  assert.ok(page.querySelector('[data-state="permission"]'));
});

// --- The source step. ---

test("the address is checked once typing pauses, the result announced, and an ID suggested", async () => {
  const { page, calls, said } = setup();
  await settle();
  await fillSource(page);
  const check = calls.find((c) => c.key === "GET /api/feed-url");
  assert.equal(check.path, `/api/feed-url?url=${encodeURIComponent(SOURCE)}`);
  assert.equal(page.querySelector(".ps-add-feed-check").textContent, "Podsync can use this YouTube channel.");
  assert.equal(said(), "Podsync can use this YouTube channel.");
  assert.equal(control(page, "id").value, "creator");
  assert.ok(control(page, "url").getAttribute("aria-describedby").includes(page.querySelector(".ps-add-feed-check").id));

  // An ID the user typed is theirs: a new address does not replace it.
  fill(page, "id", "my-show");
  await fillSource(page, "https://www.youtube.com/@other");
  assert.equal(control(page, "id").value, "my-show");
});

test("a newer address aborts the check in flight, whose answer then draws nothing", async () => {
  let release;
  const slow = ({ signal }) =>
    new Promise((resolve, reject) => {
      release = () => resolve(ok({ valid: false, error: "stale answer" }));
      signal.addEventListener?.("abort", () => reject(Object.assign(new Error("aborted"), { name: "AbortError" })));
    });
  const { page, calls } = setup({ answers: { "GET /api/feed-url": [slow, ok({ valid: false, error: "unsupported host" })] } });
  await settle();
  fill(page, "url", "https://first.example/a");
  await settle();
  const first = calls.find((c) => c.key === "GET /api/feed-url");
  fill(page, "url", "https://second.example/b");
  assert.equal(first.signal.aborted, true);
  await settle();
  release();
  await settle();
  assert.equal(page.querySelector(".ps-add-feed-check").textContent, "Podsync cannot use this address: unsupported host");
});

test("Continue checks the step: errors appear in place and the first one takes focus", async () => {
  const { page, pushed, said } = setup();
  await settle();
  submit(page);
  await settle();
  assert.equal(visibleStep(page), "source");
  assert.deepEqual(pushed, []);
  assert.equal(errorOf(page, "url"), "Enter the source URL.");
  assert.equal(errorOf(page, "id"), "Enter a feed ID.");
  const url = control(page, "url");
  assert.equal(url.getAttribute("aria-invalid"), "true");
  assert.ok(url.getAttribute("aria-describedby").includes(`${url.id}-error`));
  assert.equal(document.activeElement, url);
  assert.equal(said(), "2 fields on this step need attention.");
  assert.deepEqual(page.querySelector("ps-steps").invalid, ["source"]);

  // Correcting a field clears its error as the user types.
  await fillSource(page);
  assert.equal(errorOf(page, "url"), "");
  assert.equal(errorOf(page, "id"), "");
  submit(page);
  await settle();
  assert.equal(visibleStep(page), "metadata");
  assert.deepEqual(pushed, ["?step=metadata"]);
  assert.equal(document.activeElement.textContent, "Give it an identity");
  assert.equal(said(), "Step 2 of 5: Metadata.");
  assert.deepEqual(page.querySelector("ps-steps").done, ["source"]);
});

test("an address Podsync cannot use stops the source step with the server's reason", async () => {
  const { page } = setup({ answers: { "GET /api/feed-url": [ok({ valid: false, error: "unsupported host" })] } });
  await settle();
  await fillSource(page, "https://example.com/x");
  submit(page);
  await settle();
  assert.equal(errorOf(page, "url"), "Podsync cannot use this address: unsupported host");
  assert.equal(visibleStep(page), "source");
});

test("a feed ID or a source already configured is caught before saving", async () => {
  const { page } = setup();
  await settle();
  await fillSource(page, "https://rumble.com/c/TalkDaily/");
  fill(page, "id", "TALK");
  assert.equal(page.querySelector(".ps-add-feed-duplicate").hidden, false);
  assert.ok(page.querySelector(".ps-add-feed-duplicate").textContent.includes('the feed "talk" already uses this address'));
  submit(page);
  await settle();
  assert.equal(errorOf(page, "id"), 'A feed with the ID "talk" already exists.');
  assert.equal(errorOf(page, "duplicate_ok"), 'This source is already the feed "talk". Tick the box to add it again as a separate feed.');
  fill(page, "id", "talk-2");
  fill(page, "duplicate_ok", true);
  submit(page);
  await settle();
  assert.equal(visibleStep(page), "metadata");
});

// --- Steps in the address. ---

test("Back, the step list, and the browser's Back and Forward move between steps", async () => {
  const { page, view, pushed, replaced } = setup();
  await settle();
  await fillSource(page);
  submit(page);
  await settle();
  submit(page);
  await settle();
  assert.equal(visibleStep(page), "settings");
  button(page, "← Back").click();
  assert.equal(visibleStep(page), "metadata");
  assert.equal(pushed.at(-1), "?step=metadata");
  page.querySelector("ps-steps").querySelector("button").click(); // Source, done
  assert.equal(visibleStep(page), "source");
  assert.equal(pushed.at(-1), "");

  view.update("?step=settings"); // Forward
  assert.equal(visibleStep(page), "settings");
  view.update(""); // Back
  assert.equal(visibleStep(page), "source");

  fill(page, "url", "");
  view.update("?step=review");
  assert.equal(visibleStep(page), "source", "a step opens only when the steps before it pass");
  assert.equal(replaced.at(-1), "", "the address is corrected");
});

test("a deep link to a later step with nothing typed starts at the source", async () => {
  const { page, replaced } = setup({ search: "?step=review" });
  await settle();
  assert.equal(visibleStep(page), "source");
  assert.deepEqual(replaced, [""]);
  assert.notEqual(document.activeElement, page.querySelector("section[data-step=source] h2"), "the first step leaves focus on the page heading");
});

test("a kept draft comes back on its step, and holds no secret", async () => {
  const draft = { step: "settings", values: { url: SOURCE, id: "creator", "custom.title": "The Show", format: "audio" } };
  const { page, view, replaced } = setup({ search: "?step=settings", draft });
  await settle();
  assert.equal(visibleStep(page), "settings");
  assert.deepEqual(replaced, [], "the address was right");
  assert.equal(control(page, "custom.title").value, "The Show");
  assert.equal(control(page, "format").value, "audio");

  const offered = view.draft();
  assert.equal(offered.eligible, true);
  assert.equal(offered.sensitive, false);
  assert.equal(offered.value.step, "settings");
  assert.equal(offered.value.values["custom.title"], "The Show");
  assert.ok(!JSON.stringify(offered).match(/password|secret|token|cookie/i));
});

test("an untouched page offers no draft and leaves without asking", async () => {
  const { view } = setup();
  await settle();
  assert.equal(view.draft(), null);
  assert.equal(view.canLeave(), true);
});

test("leaving with unsaved input asks: Keep editing stays, Discard leaves and drops the draft", async () => {
  const { page, shell, view } = setup();
  await settle();
  await fillSource(page);
  const keep = view.canLeave();
  assert.ok(keep instanceof Promise);
  const dialog = shell.querySelector("ps-confirm");
  assert.ok(dialog.textContent.includes("The new feed has not been saved."));
  button(dialog, "Keep editing").click();
  assert.equal(await keep, false);
  assert.notEqual(view.draft(), null);

  const leave = view.canLeave();
  button(dialog, "Discard changes").click();
  assert.equal(await leave, true);
  assert.equal(view.draft(), null, "nothing is kept after Discard");
});

// --- Review. ---

test("Review shows what will be written, checked by the server, with only the new feed's part of the file", async () => {
  const { page, calls } = setup();
  await settle();
  fill(page, "custom.title", "The Show");
  fill(page, "format", "audio");
  fill(page, "page_size", "15");
  fill(page, "filters.min_duration", "60");
  fill(page, "opml", true);
  await toReview(page);
  const rows = Object.fromEntries(page.querySelectorAll(".ps-add-feed-row").map((row) => [row.querySelector("dt").textContent, row.querySelector("dd").textContent]));
  assert.equal(rows.Source, `${SOURCE}YouTube channel`);
  assert.equal(rows["Feed ID"], "creatorServed at https://pods.example/creator.xml");
  assert.equal(rows.Podcast, "The Show");
  assert.equal(rows.Output, "Audio (mp3) · Default (high)");
  assert.equal(rows.Schedule, "Default (every 6 hours)");
  assert.equal(rows["Discovery and retention"], "15 episodes checked per update · keep as the server does: 40");
  assert.equal(rows.Filters, "Shortest episode (seconds): 60");
  assert.equal(rows.Publication, "In the OPML file · directories may index it");

  const validation = calls.find((c) => c.key === "POST /api/config/validate");
  assert.equal(validation.body.version, CONFIG.version);
  assert.deepEqual(validation.body.document.feeds.creator, {
    url: SOURCE,
    format: "audio",
    page_size: 15,
    filters: { min_duration: 60 },
    custom: { title: "The Show" },
    opml: true,
  });
  assert.deepEqual(validation.body.document.feeds.talk, DOCUMENT.feeds.talk, "the other feeds are kept");
  const file = page.querySelector(".ps-add-feed-file");
  assert.equal(file.hidden, false);
  assert.equal(file.querySelector("pre").textContent, `[feeds.creator]\nurl = "https://www.youtube.com/@creator"`);
  assert.ok(!page.textContent.includes("SECRET-KEY"), "the rest of the preview, secrets and all, is not shown");
  assert.equal(button(page, "Save feed").getAttribute("type"), "submit");

  button(page.querySelector(".ps-add-feed-summary"), "Edit").click();
  assert.equal(visibleStep(page), "source");
});

test("problems the server finds on Review are shown on their fields and their steps", async () => {
  const issues = [
    { path: ["feeds", "creator", "custom", "cover_art"], message: "bad artwork" },
    { path: ["server", "port"], message: "port in use" },
  ];
  const { page } = setup({ answers: { "POST /api/config/validate": [ok({ valid: false, errors: issues, preview: PREVIEW }, "POST")] } });
  await settle();
  await toReview(page);
  assert.equal(errorOf(page, "custom.cover_art"), "bad artwork");
  assert.deepEqual(page.querySelector("ps-steps").invalid, ["metadata"]);
  assert.ok(page.querySelector(".ps-add-feed-issues ps-error-panel").message.includes("port in use"));
  assert.ok(page.querySelector(".ps-add-feed-summary").textContent.includes("Needs attention"));
});

// --- Saving. ---

test("Save writes the feed with the revision it builds on, then follows the first update", async () => {
  const { page, view, calls, tracked, pushed, shell, end, said } = setup();
  await settle();
  await toReview(page);
  submit(page);
  await settle();
  const put = calls.find((c) => c.key === "PUT /api/config");
  assert.equal(put.body.version, CONFIG.version);
  assert.deepEqual(put.body.document.feeds.creator, { url: SOURCE });
  assert.equal(put.body.document.tokens.youtube, "__podsync_secret_unchanged__", "secrets go back masked, as loaded");

  assert.equal(visibleStep(page), "processing");
  assert.equal(pushed.at(-1), "?step=processing&feed=creator");
  assert.equal(page.querySelector("ps-revision-form").hidden, true);
  assert.equal(page.querySelector("ps-steps").locked, true, "no way back into a saved form");
  assert.ok(shell.notices.textContent.includes("Saved creator."));
  assert.equal(view.draft(), null, "nothing is unsaved");
  assert.equal(view.canLeave(), true);

  assert.ok(calls.some((c) => c.key === "POST /api/feeds/creator/update"));
  assert.deepEqual(tracked, [{ id: "op-1", label: "Update creator", retry: { method: "POST", path: "/api/feeds/creator/update" } }]);
  assert.ok(page.querySelector(".ps-add-feed-update ps-progress"));
  const open = page.querySelectorAll("a").find((a) => a.textContent === "Open podcast");
  assert.equal(open.getAttribute("href"), "/app/feeds/creator");

  end("succeeded");
  assert.equal(page.querySelector(".ps-add-feed-done").textContent, "The first update finished. The podcast is ready.");
  assert.equal(said(), "The first update of creator finished.");
});

test("a first update that fails says the feed is still saved, and Retry starts it again", async () => {
  const { page, calls, end } = setup();
  await settle();
  await toReview(page);
  submit(page);
  await settle();
  end("failed");
  const panel = page.querySelector(".ps-add-feed-update ps-error-panel");
  assert.equal(
    panel.message,
    "The first update did not finish: The update failed. The Podsync log has the details. The feed is still saved; Podsync tries again at its next scheduled update.",
  );
  button(panel, "Try again").click();
  await settle();
  assert.equal(calls.filter((c) => c.key === "POST /api/feeds/creator/update").length, 2);
  assert.equal(page.querySelectorAll("a").find((a) => a.textContent === "Open podcast").getAttribute("href"), "/app/feeds/creator");
});

test("a refused save (422) opens the step with the problem and focuses its field", async () => {
  const refused = {
    status: 422,
    ok: false,
    method: "PUT",
    body: { error: "the configuration is not valid", validation: { valid: false, errors: [{ path: ["feeds", "creator", "cron_schedule"], message: 'invalid cron_schedule "nope"' }] } },
  };
  const { page, said } = setup({ answers: { "PUT /api/config": [refused] } });
  await settle();
  await fillSource(page);
  submit(page);
  await settle();
  submit(page);
  await settle();
  fill(page, "schedule_mode", "cron");
  fill(page, "cron_schedule", "nope");
  submit(page);
  await settle();
  submit(page); // Save
  await settle();
  assert.equal(visibleStep(page), "settings");
  assert.equal(errorOf(page, "cron_schedule"), 'invalid cron_schedule "nope"');
  assert.equal(document.activeElement, control(page, "cron_schedule"));
  assert.deepEqual(page.querySelector("ps-steps").invalid, ["settings"]);
  assert.equal(said(), "Nothing was saved. Podsync found 1 problem.");
});

test("a conflict (409) overwrites nothing; Compare labels both sides and the feed can be added to the newer file", async () => {
  const newer = { ...CONFIG, version: "cccccccccccccccc3", document: { ...DOCUMENT, feeds: { ...DOCUMENT.feeds, other: { url: "https://vimeo.com/x" } } } };
  const conflict = { status: 409, ok: false, method: "PUT", body: { error: "the configuration file was changed since it was loaded", current: newer } };
  const { page, calls } = setup({
    answers: {
      "PUT /api/config": [conflict, ok({ version: "dddd" }, "PUT")],
      "GET /api/config": [ok(CONFIG), ok(newer)],
    },
  });
  await settle();
  await toReview(page);
  submit(page);
  await settle();
  const state = page.querySelector('[data-state="conflict"]');
  assert.ok(state.textContent.includes("Your draft is based on revision aaaaaaaaaaaa; the server has revision cccccccccccc."));
  assert.equal(visibleStep(page), "review", "the draft stays");

  submit(page); // saving again is refused until the conflict is resolved
  await settle();
  assert.equal(calls.filter((c) => c.key === "PUT /api/config").length, 1);

  button(state, "Compare revisions").click();
  await settle();
  const comparison = page.querySelector(".ps-add-feed-comparison");
  const sides = comparison.querySelectorAll("h3").map((h) => h.textContent);
  assert.deepEqual(sides, ["Your draft, not saved (based on revision aaaaaaaaaaaa)", "On the server now (revision cccccccccccc)"]);
  assert.ok(comparison.textContent.includes("Added since: other"));
  assert.ok(comparison.textContent.includes("The feed ID creator is still free"));

  button(comparison, "Add my feed to the newer version").click();
  await settle();
  assert.equal(page.querySelector('[data-state="conflict"]'), null);
  submit(page);
  await settle();
  const second = calls.filter((c) => c.key === "PUT /api/config")[1];
  assert.equal(second.body.version, "cccccccccccccccc3");
  assert.deepEqual(Object.keys(second.body.document.feeds), ["talk", "other", "creator"]);
  assert.equal(visibleStep(page), "processing");
});

test("a save without a connection keeps everything and says nothing was saved; Try again saves", async () => {
  const lost = { status: 0, ok: false, method: "PUT", body: null };
  const { page, view, calls } = setup({ answers: { "PUT /api/config": [lost, ok({ version: "eeee" }, "PUT")] } });
  await settle();
  await toReview(page);
  submit(page);
  await settle();
  const panel = page.querySelector(".ps-add-feed-save-result ps-error-panel");
  assert.equal(panel.message, "Podsync could not be reached. Nothing was saved, and the new feed is still here.");
  assert.equal(visibleStep(page), "review");
  assert.notEqual(view.draft(), null, "the draft is still offered");
  button(panel, "Try again").click();
  await settle();
  assert.equal(calls.filter((c) => c.key === "PUT /api/config").length, 2);
  assert.equal(visibleStep(page), "processing");
});

test("another failed save is shown with its reason and can be tried again", async () => {
  const broken = { status: 500, ok: false, method: "PUT", body: { error: "failed to back up the configuration file; nothing was changed" } };
  const { page } = setup({ answers: { "PUT /api/config": [broken] } });
  await settle();
  await toReview(page);
  submit(page);
  await settle();
  const panel = page.querySelector(".ps-add-feed-save-result ps-error-panel");
  assert.ok(panel.message.startsWith("failed to back up the configuration file; nothing was changed"));
  assert.equal(panel.retryable, true);
});

// --- After a reload on Processing. ---

test("Processing after a reload finds the saved feed in the Library", async () => {
  const library = ok({ feeds: [{ id: "creator", title: "The Show" }] });
  const { page } = setup({ search: "?step=processing&feed=creator", answers: { "GET /api/v1/library": [library] } });
  await settle();
  assert.equal(visibleStep(page), "processing");
  assert.ok(page.textContent.includes("“The Show” is saved in the configuration file as creator."));
  assert.equal(page.querySelectorAll("a").find((a) => a.textContent === "Open podcast").getAttribute("href"), "/app/feeds/creator");

  reset();
  const gone = setup({ search: "?step=processing&feed=nope" });
  await settle();
  assert.equal(visibleStep(gone.page), "source");
  assert.deepEqual(gone.replaced, [""]);
});

test("unmounting stops the address check", async () => {
  const pending = ({ signal }) => new Promise((resolve, reject) => signal.addEventListener?.("abort", () => reject(Object.assign(new Error("aborted"), { name: "AbortError" }))));
  const { page, view, calls } = setup({ answers: { "GET /api/feed-url": [pending] } });
  await settle();
  fill(page, "url", SOURCE);
  await settle();
  view.unmount();
  assert.equal(calls.find((c) => c.key === "GET /api/feed-url").signal.aborted, true);
});
