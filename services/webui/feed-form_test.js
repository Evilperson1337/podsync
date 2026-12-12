import {
  FIELDS,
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
  sameSource,
  slugFor,
  validate,
  withFeed,
} from "./feed-form.js";
import { createDrafts } from "./drafts.js";
import { test } from "node:test";
import assert from "node:assert/strict";

// Test data: the parts of GET /api/schema the form reads, as the server describes a feed.
const prop = (type, description, extra = {}) => ({ type, description, ...extra });
const SCHEMA = {
  type: "object",
  properties: {
    feeds: {
      type: "object",
      additionalProperties: {
        type: "object",
        properties: {
          url: prop("string", "Channel, playlist, user or show URL."),
          page_size: prop("integer", "Number of episodes checked per update (default 50)."),
          update_period: prop("string", "How often to check for new episodes.", { format: "duration" }),
          cron_schedule: prop("string", "Cron expression for updates."),
          quality: prop("string", "Download quality.", { enum: ["high", "low"] }),
          max_height: prop("integer", "Maximum video height in pixels."),
          format: prop("string", "Episode format.", { enum: ["audio", "video", "custom"] }),
          filters: {
            type: "object",
            properties: {
              title: prop("string", "Only download episodes whose title matches."),
              not_title: prop("string", "Skip episodes whose title matches."),
              description: prop("string", "d"),
              not_description: prop("string", "d"),
              min_duration: prop("integer", "Minimum episode duration in seconds."),
              max_duration: prop("integer", "d"),
              min_age: prop("integer", "d"),
              max_age: prop("integer", "d"),
            },
          },
          clean: { type: "object", properties: { keep_last: prop("integer", "Number of most recent episodes to keep.") } },
          custom: {
            type: "object",
            properties: {
              title: prop("string", "Podcast title, replacing the channel title."),
              author: prop("string", "Podcast author."),
              description: prop("string", "d"),
              cover_art: prop("string", "Podcast artwork URL."),
              rss_metadata_url: prop("string", "Official RSS feed of the show."),
              category: prop("string", "iTunes category."),
              lang: prop("string", "Podcast language code."),
              explicit: prop("boolean", "Mark the podcast as explicit."),
              link: prop("string", "Website link."),
              ownerName: prop("string", "iTunes owner name."),
              ownerEmail: prop("string", "iTunes owner email."),
              // Not a real option: a secret field, to show that a draft never keeps one.
              hub_password: prop("string", "Hub password.", { "x-secret": true }),
            },
          },
          opml: prop("boolean", "Include this feed in the OPML file."),
          private_feed: prop("boolean", "Ask podcast directories not to index this feed."),
          playlist_sort: prop("string", "Order to read playlist items.", { enum: ["asc", "desc"] }),
        },
      },
    },
  },
};

const fields = fieldsFor(SCHEMA);
const named = (name) => fields.find((field) => field.name === name);
const valid = (url) => ({ url, state: "valid", provider: "youtube", kind: "channel" });
const EXISTING = [
  { id: "Quiet", url: "https://soundcloud.com/some/sets/quiet-hours" },
  { id: "talk", url: "https://rumble.com/c/TalkDaily" },
];

// --- Fields from the schema. ---

test("the form's fields are the ones the schema knows, with its descriptions as help", () => {
  assert.equal(named("page_size").help, "Number of episodes checked per update (default 50).");
  assert.equal(named("id").help.startsWith("Names the feed"), true, "the form's own help is kept");
  assert.equal(named("max_height").help, "Video feeds only, in pixels.", "the table's own help wins");
  assert.equal(named("custom.title").step, "metadata");
  assert.equal(named("filters.min_duration").group, "filters");
  const smaller = structuredClone(SCHEMA);
  delete smaller.properties.feeds.additionalProperties.properties.playlist_sort;
  delete smaller.properties.feeds.additionalProperties.properties.custom.properties.lang;
  const names = fieldsFor(smaller).map((field) => field.name);
  assert.ok(!names.includes("playlist_sort") && !names.includes("custom.lang"), "an option this server lacks is not offered");
  assert.ok(names.includes("id") && names.includes("schedule_mode"), "the form's own fields stay");
  assert.deepEqual(fieldsFor({}), []);
});

test("the form offers every option of the old add form", () => {
  // services/admin/ui/manage.js: url, feed ID, format, quality, update period, page size, maximum
  // height, keep last, OPML and the directories opt-out.
  for (const name of ["url", "id", "format", "quality", "update_period", "page_size", "max_height", "clean.keep_last", "opml", "private_feed"]) {
    assert.ok(named(name), name);
  }
  assert.deepEqual(
    named("format").options.map(([value]) => value),
    ["", "audio", "video"],
    "custom formats need options this form does not show",
  );
});

test("a blank form takes every default", () => {
  const values = blankValues(fields);
  assert.equal(values.url, "");
  assert.equal(values.opml, false);
  assert.equal(values.schedule_mode, "interval");
  assert.equal(values.format, "");
  assert.deepEqual(feedDocument({ ...values, url: "https://www.youtube.com/@creator" }, fields), { url: "https://www.youtube.com/@creator" });
});

// --- Checks before the server's. ---

test("the source step needs a checked address, a free ID and, for a source in use, a confirmation", () => {
  const values = { ...blankValues(fields), url: "https://www.youtube.com/@creator", id: "creator" };
  assert.deepEqual(validate("source", values, fields, { existing: EXISTING, check: valid("https://www.youtube.com/@creator") }), {});
  assert.deepEqual(validate("source", { ...values, url: " ", id: "" }, fields, {}), { url: "Enter the source URL.", id: "Enter a feed ID." });
  assert.equal(validate("source", values, fields, { check: null }).url, "Check this address first.");
  assert.equal(validate("source", values, fields, { check: { ...valid("https://other.example/"), state: "valid" } }).url, "Check this address first.");
  assert.equal(validate("source", values, fields, { check: { url: values.url, state: "checking" } }).url, "Wait for the address check to finish.");
  assert.equal(
    validate("source", values, fields, { check: { url: values.url, state: "invalid", error: "unsupported host" } }).url,
    "Podsync cannot use this address: unsupported host",
  );
  assert.equal(validate("source", values, fields, { check: { url: values.url, state: "unreachable" } }).url, "Podsync could not be reached to check this address.");
  const check = valid(values.url);
  assert.equal(validate("source", { ...values, id: "my show" }, fields, { check }).id, "Use only letters, digits, hyphens and underscores.");
  assert.equal(validate("source", { ...values, id: "quiet" }, fields, { check, existing: EXISTING }).id, 'A feed with the ID "Quiet" already exists.', "IDs are compared without case");

  const reused = { ...values, url: "http://rumble.com/c/TalkDaily/" };
  const context = { existing: EXISTING, check: valid(reused.url) };
  assert.equal(validate("source", reused, fields, context).duplicate_ok, 'This source is already the feed "talk". Tick the box to add it again as a separate feed.');
  assert.deepEqual(validate("source", { ...reused, duplicate_ok: true }, fields, context), {});
});

test("metadata addresses must be web addresses; settings numbers whole; a cron mode needs a schedule", () => {
  const values = blankValues(fields);
  assert.deepEqual(validate("metadata", values, fields), {});
  assert.deepEqual(validate("metadata", { ...values, "custom.cover_art": "javascript:alert(1)", "custom.link": "https://example.com" }, fields), {
    "custom.cover_art": "Enter an address that starts with http:// or https://.",
  });
  assert.deepEqual(validate("settings", { ...values, page_size: "-1", "clean.keep_last": "3.5", "filters.max_age": "30" }, fields), {
    page_size: "Enter a whole number, 0 or more.",
    "clean.keep_last": "Enter a whole number, 0 or more.",
  });
  assert.deepEqual(validate("settings", { ...values, schedule_mode: "cron" }, fields), { cron_schedule: "Enter a cron schedule, or choose Regular interval." });
  assert.deepEqual(validate("settings", { ...values, schedule_mode: "interval", cron_schedule: "" }, fields), {}, "a hidden field is not checked");
});

test("a source check reads as a sentence", () => {
  assert.equal(describeCheck(valid("x")), "Podsync can use this YouTube channel.");
  assert.equal(describeCheck({ state: "valid", provider: "rumble", kind: "" }), "Podsync can use this Rumble source.");
  assert.equal(describeCheck({ state: "invalid", error: "" }), "Podsync cannot use this address: it is not a supported source.");
  assert.equal(describeCheck({ state: "checking" }), "Checking the address…");
  assert.equal(describeCheck(null), "");
});

test("sources compare without scheme, case, www or a trailing slash", () => {
  assert.ok(sameSource("https://www.YouTube.com/@creator/", "http://youtube.com/@creator"));
  assert.ok(!sameSource("https://youtube.com/@creator", "https://youtube.com/@other"));
  assert.ok(!sameSource("https://youtube.com/playlist?list=a", "https://youtube.com/playlist?list=b"));
  assert.ok(!sameSource("", ""));
});

// --- The feed written. ---

test("the values make the feed the configuration file holds", () => {
  const values = {
    ...blankValues(fields),
    url: " https://www.youtube.com/@creator ",
    id: "creator",
    duplicate_ok: true,
    "custom.title": "The Show",
    "custom.explicit": true,
    format: "audio",
    update_period: "24h",
    cron_schedule: "0 * * * *",
    page_size: "15",
    "clean.keep_last": "0",
    "filters.min_duration": "60",
    opml: true,
  };
  assert.deepEqual(feedDocument(values, fields), {
    url: "https://www.youtube.com/@creator",
    format: "audio",
    update_period: "24h",
    page_size: 15,
    clean: { keep_last: 0 },
    filters: { min_duration: 60 },
    custom: { title: "The Show", explicit: true },
    opml: true,
  });
  const cron = feedDocument({ ...values, schedule_mode: "cron" }, fields);
  assert.equal(cron.cron_schedule, "0 * * * *");
  assert.equal(cron.update_period, undefined, "the schedule writes the option its mode names");
});

test("the feed is added to a copy of the document", () => {
  const document = { server: { hostname: "https://pods.example/" }, feeds: { talk: { url: "u" } } };
  const next = withFeed(document, "creator", { url: "x" });
  assert.deepEqual(next.feeds, { talk: { url: "u" }, creator: { url: "x" } });
  assert.deepEqual(document.feeds, { talk: { url: "u" } }, "the loaded document is not changed");
  assert.deepEqual(withFeed({}, "a", {}).feeds, { a: {} });
  assert.equal(feedAddress(document, "creator"), "https://pods.example/creator.xml");
  assert.equal(feedAddress({}, "creator"), "");
  assert.deepEqual(existingFeeds(document), [{ id: "talk", url: "u" }]);
  assert.deepEqual(existingFeeds({}), []);
});

test("server issues go to the fields they name, and the rest are kept apart", () => {
  const issues = [
    { path: ["feeds", "creator", "cron_schedule"], message: "invalid cron_schedule" },
    { path: ["feeds", "creator", "custom", "rss_metadata_url"], message: "must use http or https" },
    { path: ["feeds", "creator", "custom", "sponsorblock", "categories"], message: "invalid category" },
    { path: ["feeds", "creator", "filters", "title", "x"], message: "below a field" },
    { path: ["feeds", "talk", "url"], message: "another feed" },
    { path: ["server", "port"], message: "a server option" },
    { message: "no path" },
  ];
  assert.deepEqual(placeIssues(issues, "creator", fields), {
    fields: { cron_schedule: "invalid cron_schedule", "custom.rss_metadata_url": "must use http or https", "filters.title": "below a field" },
    other: ["invalid category", "another feed", "a server option", "no path"],
  });
  assert.deepEqual(placeIssues(undefined, "x", fields), { fields: {}, other: [] });
});

// --- Drafts. ---

test("a draft keeps no secret, so the draft policy accepts it", () => {
  const values = { ...blankValues(fields), url: "https://www.youtube.com/@creator", "custom.hub_password": "hunter2" };
  assert.ok(named("custom.hub_password") === undefined, "the table does not offer the secret option");
  const withSecret = [...fields, { name: "custom.hub_password", step: "metadata", label: "Hub password", control: "text", secret: true }];
  const draft = draftValue(values, withSecret);
  assert.equal(draft.url, "https://www.youtube.com/@creator");
  assert.ok(!("custom.hub_password" in draft));
  assert.ok(!("api_key" in draftValue({ api_key: "k", url: "u" }, fields)), "a name the policy takes for a secret is dropped too");
  const drafts = createDrafts();
  drafts.signIn("admin");
  assert.equal(drafts.keep("/app/feeds/new", { eligible: true, sensitive: false, value: { step: "metadata", values: draft } }), true);
  assert.equal(drafts.keep("/app/feeds/new", { eligible: true, sensitive: false, value: { values } }), false, "the policy would refuse the values as they are");
});

// --- Review. ---

test("select values read as their option's words", () => {
  assert.equal(optionLabel(named("format"), "audio"), "Audio (mp3)");
  assert.equal(optionLabel(named("format"), ""), "Default (video)");
  assert.equal(optionLabel(named("format"), "custom"), "custom");
  assert.equal(optionLabel(undefined, 3), "3");
});

// A configuration preview as POST /api/config/validate returns it (TOML), shortened.
const PREVIEW = `[server]
port = 8080

# Podcast feeds, keyed by feed ID.
[feeds]

  [feeds.creator]
  # Channel, playlist, user or show URL.
  url = "https://www.youtube.com/@creator"
  format = "audio"

    # Only download episodes that match these filters.
    [feeds.creator.filters]
    min_duration = 60

  [feeds.creator-two]
  url = "https://example.com"

# API keys per provider.
[tokens]
youtube = "SECRET-KEY"
`;

test("the review shows only the new feed's part of the file, never the rest", () => {
  assert.equal(
    feedSection(PREVIEW, "creator"),
    `[feeds.creator]
# Channel, playlist, user or show URL.
url = "https://www.youtube.com/@creator"
format = "audio"

  # Only download episodes that match these filters.
  [feeds.creator.filters]
  min_duration = 60`,
  );
  const last = feedSection(PREVIEW, "creator-two");
  assert.equal(last, `[feeds.creator-two]\nurl = "https://example.com"`, "the next table's comment is not part of it");
  assert.ok(!last.includes("SECRET"));
  assert.equal(feedSection(PREVIEW, "missing"), null);
  assert.equal(feedSection(PREVIEW, "bad id"), null);
  assert.equal(feedSection(undefined, "creator"), null);
});

test("an ID suggestion comes from the address and stays unique", () => {
  assert.equal(slugFor("https://www.youtube.com/@Creator.Name", []), "creator-name");
  assert.equal(slugFor("https://www.youtube.com/@creator", ["Creator", "creator-2"]), "creator-3");
  assert.equal(slugFor("https://soundcloud.com/", []), "soundcloud");
  assert.equal(slugFor("not a url", []), "");
  assert.ok(FIELDS.every((field) => field.step && field.label && field.control), "every field is complete");
});
