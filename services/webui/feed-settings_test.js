import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { FOLDED, SETTINGS, TABS, allowedHooks, canonicalFeed, coveredPaths, optionPaths, retentionDrop, scheduleChanged, withHookChoices } from "./feed-settings.js";
import { applyChanges, draftValue, expandItems, fieldsFor, itemCount, placeIssues, valuesOf } from "./feed-form.js";

// The server's feed schema, kept current by TestFeedSchemaFixtureIsCurrent (cmd/podsync).
const SCHEMA = JSON.parse(readFileSync(new URL("./testdata/feed-schema.json", import.meta.url), "utf8"));
const FIELDS = fieldsFor(SCHEMA, SETTINGS);

test("every feed option in the server's schema is edited here or folded into one that is", () => {
  const options = optionPaths(SCHEMA);
  const folded = (path) => FOLDED.some((name) => path === name || path.startsWith(`${name}.`));
  const covered = new Set(coveredPaths());
  const missing = options.filter((path) => !covered.has(path) && !folded(path));
  assert.deepEqual(missing, [], "a feed option this page neither shows nor folds: add it to SETTINGS");
  // Nothing here names an option the server does not have, and every fold still has something to fold.
  assert.deepEqual([...covered].filter((path) => !options.includes(path)), []);
  for (const name of FOLDED) assert.ok(options.some((path) => path === name || path.startsWith(`${name}.`)), `${name} is no longer an option`);
  // The schema keeps every field: none is dropped for want of a schema entry.
  assert.equal(coveredPaths(FIELDS).length, covered.size);
});

test("every field belongs to a section, every section has fields, in the design's order", () => {
  assert.deepEqual(
    TABS.map((tab) => tab.label),
    ["Source & output", "Schedule & retention", "Filters", "Metadata", "Processing", "Publishing & access", "Advanced"],
  );
  const ids = new Set(TABS.map((tab) => tab.id));
  for (const field of SETTINGS) assert.ok(ids.has(field.step), `${field.name} is in no section`);
  for (const tab of TABS) assert.ok(SETTINGS.some((field) => field.step === tab.id), `${tab.label} is empty`);
  const at = (name) => SETTINGS.find((field) => field.name === name).step;
  assert.equal(at("clean.keep_last"), "schedule");
  assert.equal(at("filters.min_duration"), "filters");
  assert.equal(at("custom.sponsorblock.enabled"), "processing");
  assert.equal(at("signature_rules"), "processing");
  assert.equal(at("audiobookshelf.directory"), "publishing");
  assert.equal(at("post_episode_download"), "advanced");
});

test("a feed's values, and writing back only what changed", () => {
  const feed = {
    url: "https://www.youtube.com/@show",
    update_period: "8h",
    opml: false,
    Custom: { Title: "Show", subcategories: ["News", "Tech"] },
    signature_rules: [{ file: "intro.wav", action: "cut_before", pre: 0.5 }],
    post_episode_download: [{ command: "echo done" }],
    unknown_but_kept: { nested: 1 },
  };
  const before = valuesOf(feed, FIELDS);
  assert.equal(before["custom.title"], "Show", "keys are read without regard to case");
  assert.equal(before["custom.subcategories"], "News\nTech");
  assert.equal(before.schedule_mode, "interval");
  assert.equal(before.update_period, "8h");
  assert.equal(before.opml, false);
  assert.equal(before["signature_rules.0.pre"], "0.5");
  assert.equal(before["post_episode_download.0.command"], "echo done", "a single command string reads as one line");
  assert.equal(itemCount(before, "signature_rules"), 1);

  // Nothing changed: the table comes back as it was, odd spellings and unknown keys included.
  assert.deepEqual(applyChanges(feed, before, { ...before }, FIELDS), feed);

  const after = {
    ...before,
    "custom.title": "New title",
    "custom.subcategories": "News",
    "clean.keep_last": "5",
    "filters.min_duration": "",
    "silence.threshold_db": "-35.5",
    "signature_rules.1.file": "outro.wav",
    "signature_rules.1.action": "cut_after",
    schedule_mode: "cron",
    cron_schedule: "0 * * * *",
  };
  const next = applyChanges(feed, before, after, FIELDS);
  assert.equal(next.Custom.Title, "New title", "a value is written where the file has it");
  assert.deepEqual(next.Custom.subcategories, ["News"]);
  assert.deepEqual(next.clean, { keep_last: 5 });
  assert.deepEqual(next.silence, { threshold_db: -35.5 });
  assert.equal(next.cron_schedule, "0 * * * *");
  assert.equal(next.update_period, undefined, "the cron schedule replaces the interval");
  assert.equal(next.opml, false, "an option left alone keeps its explicit value");
  assert.deepEqual(next.unknown_but_kept, { nested: 1 });
  assert.deepEqual(next.post_episode_download, [{ command: "echo done" }], "an unchanged list keeps its form");
  assert.deepEqual(next.signature_rules, [
    { file: "intro.wav", action: "cut_before", pre: 0.5 },
    { file: "outro.wav", action: "cut_after" },
  ]);

  // Clearing removes the option and any table it empties, so the server's default applies.
  const cleared = applyChanges(next, valuesOf(next, FIELDS), { ...valuesOf(next, FIELDS), "clean.keep_last": "", "silence.threshold_db": "" }, FIELDS);
  assert.equal(cleared.clean, undefined);
  assert.equal(cleared.silence, undefined);
});

test("list entries are fields for checks, issues and drafts", () => {
  const values = { "signature_rules.0.file": "a.wav", "signature_rules.0.min_score": "high", "signature_rules.1.file": "" };
  const flat = expandItems(FIELDS, values);
  assert.ok(flat.some((field) => field.name === "signature_rules.1.file" && field.step === "processing"));
  const placed = placeIssues([{ path: ["feeds", "show", "signature_rules", "0", "file"], message: "not found" }], "show", flat);
  assert.deepEqual(placed.fields, { "signature_rules.0.file": "not found" });
  assert.deepEqual(Object.keys(draftValue(values, flat)).sort(), Object.keys(values).sort());
});

test("feed_custom and the flat SponsorBlock keys fold into custom the way the server reads them", () => {
  // feed_custom wins per value; empty values do not override.
  assert.deepEqual(canonicalFeed({ custom: { title: "A", author: "X" }, feed_custom: { title: "B", author: "" } }), {
    feed: { custom: { title: "B", author: "X" } },
    folded: true,
  });
  // A zero alias table is ignored.
  assert.deepEqual(canonicalFeed({ custom: { title: "A" }, feed_custom: { title: "" } }).feed, { custom: { title: "A" } });
  // Flat keys become the table when it is inactive; the table's min_votes was ignored, so it goes.
  assert.deepEqual(canonicalFeed({ custom: { sponsorBlockEnabled: true, sponsorBlockCategories: ["sponsor"], sponsorblock: { min_votes: 3 } } }).feed, {
    custom: { sponsorblock: { enabled: true, categories: ["sponsor"] } },
  });
  // An active table wins; the flat keys were ignored and are dropped.
  assert.deepEqual(canonicalFeed({ custom: { sponsorBlockEnabled: true, sponsorblock: { enabled: false, categories: ["intro"] } } }).feed, {
    custom: { sponsorblock: { enabled: false, categories: ["intro"] } },
  });
  // An alias's active sponsorblock replaces custom's.
  assert.deepEqual(canonicalFeed({ custom: { sponsorblock: { enabled: true, min_votes: 2 } }, feed_custom: { sponsorblock: { enabled: true, categories: ["outro"] } } }).feed, {
    custom: { sponsorblock: { enabled: true, categories: ["outro"] } },
  });
  // A feed without older keys is untouched.
  assert.deepEqual(canonicalFeed({ url: "u", custom: { title: "T" } }), { feed: { url: "u", custom: { title: "T" } }, folded: false });
});

test("a retention change that keeps fewer episodes is caught, against the server's default too", () => {
  const document = { cleanup: { keep_last: 40 } };
  const feed = {};
  assert.deepEqual(retentionDrop({ "clean.keep_last": "" }, { "clean.keep_last": "10" }, { document, feed }), { from: 40, to: 10 });
  assert.equal(retentionDrop({ "clean.keep_last": "" }, { "clean.keep_last": "100" }, { document, feed }), null);
  assert.deepEqual(retentionDrop({ "clean.keep_last": "100" }, { "clean.keep_last": "" }, { document, feed }), { from: 100, to: 40 });
  assert.deepEqual(retentionDrop({ "clean.keep_last": "" }, { "clean.keep_last": "3" }, { document: {}, feed }), { from: Infinity, to: 3 });
  assert.equal(retentionDrop({ "clean.keep_last": "3" }, { "clean.keep_last": "0" }, { document, feed }), null, "0 keeps every episode");
  // A feed with its own empty clean table keeps everything, whatever the server's default.
  assert.deepEqual(retentionDrop({ "clean.keep_last": "" }, { "clean.keep_last": "5" }, { document, feed: { clean: {} } }), { from: Infinity, to: 5 });
});

test("hook choices are the allow-list's names, for both hook lists", () => {
  const document = { hooks: { allow: [{ name: "notify", command: ["curl", "x"] }, { name: "" }, { command: ["no name"] }, { name: "archive", command: "tar" }] } };
  assert.deepEqual(allowedHooks(document), [{ name: "notify", command: "curl x" }, { name: "archive", command: "tar" }]);
  assert.deepEqual(allowedHooks({}), []);
  const fields = withHookChoices(FIELDS, document);
  for (const list of ["post_episode_download", "on_episode_download_error"]) {
    const field = fields.find((f) => f.name === list);
    assert.equal(field.hookChoices, 2);
    assert.deepEqual(field.item.find((option) => option.name === "name").options, [["", "Choose a hook"], ["notify", "notify"], ["archive", "archive"]]);
    assert.deepEqual(field.item.filter((option) => option.fileOnly).map((option) => option.name), ["command", "shell", "timeout"]);
  }
  assert.equal(fields.find((f) => f.name === "signature_rules"), FIELDS.find((f) => f.name === "signature_rules"), "other lists are untouched");
});

test("schedule changes are noticed", () => {
  const base = valuesOf({ update_period: "6h" }, FIELDS);
  assert.equal(scheduleChanged(base, { ...base, "custom.title": "x" }, FIELDS), false);
  assert.equal(scheduleChanged(base, { ...base, update_period: "12h" }, FIELDS), true);
});
