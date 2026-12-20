// What Feed configuration edits, with no DOM: its sections (TABS) and every feed option in them
// (SETTINGS, built on Add feed's FIELDS so a shared option reads the same in both), the feed table
// rewritten without its older spellings (canonicalFeed), and what a change does beyond the file
// (retentionDrop, scheduleChanged).
//
// Every option the server's schema has for a feed is a field here or is folded by canonicalFeed
// (FOLDED); feed-settings_test.js checks that against a copy of the schema, which a Go test keeps
// current, so an option added to the server fails the tests until this page handles it.
import { FIELDS, changedFields, feedSchema, readAt } from "./feed-form.js";

/** @typedef {import("./feed-form.js").Field} Field */

// The sections, as the approved design names them.
export const TABS = [
  { id: "source", label: "Source & output", intro: "Change where Podsync finds episodes and what it makes of them." },
  { id: "schedule", label: "Schedule & retention", intro: "Control when updates run and how many episodes are kept." },
  { id: "filters", label: "Filters", intro: "Choose which source episodes become podcast episodes." },
  { id: "metadata", label: "Metadata", intro: "Shape the podcast's identity. Empty fields take the source's own values." },
  { id: "processing", label: "Processing", intro: "Trim sponsor segments, long silences and known audio clips from downloaded episodes." },
  { id: "publishing", label: "Publishing & access", intro: "Choose where the feed is listed and exported." },
  { id: "advanced", label: "Advanced", intro: "Extra downloader arguments, and commands Podsync runs on its host." },
];

// Headings inside a section.
export const GROUPS = {
  custom_format: "Custom format",
  sponsorblock: "SponsorBlock",
  silence: "Silence",
  signatures: "Audio signatures",
  audiobookshelf: "Audiobookshelf",
  hooks: "Commands",
};

const shared = (name, tab, changes = {}) => {
  const field = FIELDS.find((item) => item.name === name);
  if (!field) throw new Error(`feed-settings: no shared field ${name}`);
  const { group: _group, ...rest } = field; // Add feed's disclosures are not sections here
  return { ...rest, step: tab, ...changes };
};
const own = (name, tab, label, control, changes = {}) => ({ name, step: tab, label, control, ...changes });
const choice = (...values) => [["", "Default"], ...values.map((value) => [value, value])];
const SHELLS = [
  ["", "The platform's shell"],
  ["sh", "sh"],
  ["cmd", "cmd"],
  ["powershell", "powershell"],
  ["pwsh", "pwsh"],
  ["none", "none (run the first word directly)"],
];
// A hook entry names a command from the deployment's [[hooks.allow]] list (withHookChoices fills
// the choices). The other options belong to commands written in the configuration file: the page
// shows them read-only, and keeps them unchanged, but never offers them for a new entry.
const HOOK = [
  own("name", "", "Hook", "select", { options: [["", "Choose a hook"]] }),
  own("command", "", "Command", "list", { fileOnly: true }),
  own("shell", "", "Shell", "select", { options: SHELLS, fileOnly: true }),
  own("timeout", "", "Time limit (seconds)", "integer", { fileOnly: true }),
];
const HOOK_LISTS = ["post_episode_download", "on_episode_download_error"];

/** @type {Field[]} */
export const SETTINGS = [
  shared("url", "source"),
  shared("format", "source", {
    options: [
      ["", "Default (video)"],
      ["audio", "Audio (mp3)"],
      ["video", "Video (mp4)"],
      ["custom", "Custom (a downloader format)"],
    ],
  }),
  own("custom_format.youtube_dl_format", "source", "Downloader format", "text", { group: "custom_format", placeholder: "bestaudio[ext=m4a]" }),
  own("custom_format.extension", "source", "File extension", "text", { group: "custom_format", placeholder: "m4a" }),
  shared("quality", "source"),
  shared("max_height", "source"),
  shared("page_size", "source"),
  shared("playlist_sort", "source"),

  shared("schedule_mode", "schedule"),
  shared("update_period", "schedule"),
  shared("cron_schedule", "schedule"),
  shared("clean.keep_last", "schedule"),

  shared("filters.title", "filters"),
  shared("filters.not_title", "filters"),
  shared("filters.description", "filters"),
  shared("filters.not_description", "filters"),
  shared("filters.min_duration", "filters"),
  shared("filters.max_duration", "filters"),
  shared("filters.min_age", "filters"),
  shared("filters.max_age", "filters"),

  shared("custom.title", "metadata"),
  shared("custom.author", "metadata"),
  shared("custom.description", "metadata"),
  shared("custom.cover_art", "metadata"),
  own("custom.cover_art_quality", "metadata", "Source artwork quality", "select", { options: choice("high", "low") }),
  shared("custom.category", "metadata"),
  own("custom.subcategories", "metadata", "Subcategories", "list"),
  shared("custom.lang", "metadata"),
  shared("custom.explicit", "metadata"),
  shared("custom.ownerName", "metadata"),
  shared("custom.ownerEmail", "metadata"),
  shared("custom.link", "metadata"),
  shared("custom.rss_metadata_url", "metadata"),

  own("custom.sponsorblock.enabled", "processing", "Remove SponsorBlock segments", "checkbox", { group: "sponsorblock" }),
  own("custom.sponsorblock.categories", "processing", "Segment categories", "list", {
    group: "sponsorblock",
    placeholder: "sponsor\nintro\noutro",
    help: "One per line: sponsor, intro, outro, interaction, selfpromo, music_offtopic, preview or filler.",
  }),
  own("custom.sponsorblock.min_votes", "processing", "Fewest community votes", "integer", { group: "sponsorblock", placeholder: "0" }),
  own("silence.enabled", "processing", "Shorten long silences", "checkbox", { group: "silence" }),
  own("silence.min_seconds", "processing", "Shortest silence (seconds)", "number", { group: "silence", placeholder: "5" }),
  own("silence.threshold_db", "processing", "Silence level (dB)", "number", { group: "silence", placeholder: "-40" }),
  own("silence.keep_seconds", "processing", "Silence kept each side (seconds)", "number", { group: "silence", placeholder: "0.5" }),
  own("signature_rules", "processing", "Signature rules", "items", {
    group: "signatures",
    itemLabel: "Signature rule",
    item: [
      own("file", "", "Signature file", "text"),
      own("action", "", "Action", "select", { options: choice("cut_before", "cut_after", "remove_segment") }),
      own("pre", "", "Padding before (seconds)", "number"),
      own("post", "", "Padding after (seconds)", "number"),
      own("max_matches", "", "Occurrences to act on", "integer", { placeholder: "1" }),
      own("min_score", "", "Lowest score (0 to 1)", "number", { placeholder: "0.6" }),
      own("min_peak_ratio", "", "Lowest peak ratio", "number", { placeholder: "1.2" }),
    ],
  }),

  shared("opml", "publishing"),
  shared("private_feed", "publishing"),
  own("audiobookshelf.enabled", "publishing", "Export to Audiobookshelf", "checkbox", { group: "audiobookshelf" }),
  own("audiobookshelf.directory", "publishing", "Audiobookshelf folder", "text", { group: "audiobookshelf" }),

  own("youtube_dl_args", "advanced", "Downloader arguments", "list", { placeholder: "One argument per line" }),
  own("post_episode_download", "advanced", "After each download", "items", { group: "hooks", itemLabel: "Hook after download", item: HOOK }),
  own("on_episode_download_error", "advanced", "When a download fails", "items", { group: "hooks", itemLabel: "Hook on failure", item: HOOK }),
];

// Options the page does not show because canonicalFeed moves them into the ones it does, with the
// same effect: feed_custom is an older name for custom, and the flat SponsorBlock keys an older
// form of custom.sponsorblock.
export const FOLDED = ["feed_custom", "custom.sponsorBlockEnabled", "custom.sponsorBlockCategories"];

/**
 * optionPaths lists every option a feed has in the schema: dotted paths to values, with "[]" for
 * the entries of a list of tables ("signature_rules[].file").
 * @param {any} schema GET /api/schema
 */
export function optionPaths(schema) {
  const paths = [];
  const walk = (node, prefix) => {
    for (const [name, option] of Object.entries(node?.properties ?? {})) {
      const path = prefix + name;
      if (option.properties) walk(option, `${path}.`);
      else if (option.type === "array" && option.items?.properties) walk(option.items, `${path}[].`);
      else paths.push(path);
    }
  };
  walk(feedSchema(schema), "");
  return paths;
}

/**
 * coveredPaths lists the options SETTINGS edits, in optionPaths' form.
 * @param {Field[]} [fields]
 */
export function coveredPaths(fields = SETTINGS) {
  return fields.flatMap((field) => {
    if (field.feed === false) return [];
    if (field.control === "items") return (field.item ?? []).map((option) => `${field.name}[].${option.name}`);
    return [field.name];
  });
}

// --- Older spellings, folded the way the server reads them (cmd/podsync canonicalFeedTable). ---

const isTable = (value) => value !== null && typeof value === "object" && !Array.isArray(value);
const scalarZero = (value) => value === undefined || value === null || value === "" || value === false || value === 0;

// active is the runtime's test for a sponsorblock table: enabled, or categories present.
const active = (table) => isTable(table) && (table.enabled === true || Object.hasOwn(table, "categories"));

// aliasZero is the runtime's isCustomZero for a feed_custom table.
function aliasZero(alias) {
  return Object.entries(alias).every(([key, value]) => {
    if (key === "sponsorblock") return !isTable(value) || (value.enabled !== true && !(Array.isArray(value.categories) && value.categories.length) && !value.min_votes);
    if (Array.isArray(value)) return value.length === 0;
    return scalarZero(value);
  });
}

/**
 * canonicalFeed is the feed table with feed_custom merged into custom and the flat SponsorBlock
 * keys moved into custom.sponsorblock, with the effect the server gives them: a copy of
 * canonicalFeedTable in cmd/podsync/feed_import.go. folded says whether anything moved.
 * @param {any} feed
 * @returns {{feed: any, folded: boolean}}
 */
export function canonicalFeed(feed) {
  const out = structuredClone(isTable(feed) ? feed : {});
  const hadCustom = isTable(out.custom);
  const custom = hadCustom ? out.custom : {};
  const alias = out.feed_custom;
  let folded = Object.hasOwn(out, "feed_custom");
  delete out.feed_custom;
  if (isTable(alias) && !aliasZero(alias)) {
    for (const [key, value] of Object.entries(alias)) {
      if (key === "sponsorblock") {
        if (active(value)) custom[key] = structuredClone(value);
        else if (!Object.hasOwn(custom, key) && isTable(value) && Object.values(value).every(scalarZero)) custom[key] = structuredClone(value);
      } else if (key === "subcategories" || key === "sponsorBlockCategories") custom[key] = structuredClone(value);
      else if (!scalarZero(value) || !Object.hasOwn(custom, key)) custom[key] = structuredClone(value);
    }
  }
  const hasEnabled = Object.hasOwn(custom, "sponsorBlockEnabled");
  const hasCategories = Object.hasOwn(custom, "sponsorBlockCategories");
  if (hasEnabled || hasCategories) {
    folded = true;
    if (!active(custom.sponsorblock)) {
      const resolved = {};
      if (hasEnabled) resolved.enabled = custom.sponsorBlockEnabled;
      if (hasCategories) resolved.categories = structuredClone(custom.sponsorBlockCategories);
      custom.sponsorblock = resolved;
    }
    delete custom.sponsorBlockEnabled;
    delete custom.sponsorBlockCategories;
  }
  if (Object.keys(custom).length > 0 || hadCustom) out.custom = custom;
  return { feed: out, folded };
}

// --- What a change does beyond the file. ---

// keeps is how many episodes a retention setting keeps, Infinity for all of them (0 or unset).
const keeps = (raw) => {
  const n = Number(String(raw ?? "").trim());
  return String(raw ?? "").trim() !== "" && Number.isInteger(n) && n >= 1 ? n : Infinity;
};

/**
 * retentionDrop says how many episodes the feed keeps before and after the change, when it keeps
 * fewer after: the next update then deletes the older ones from storage. A feed without its own
 * setting follows the server's [cleanup], unless its table has a clean section of its own.
 * @param {Record<string, any>} before
 * @param {Record<string, any>} after
 * @param {{document: any, feed: any}} context the configuration document and the feed as loaded
 * @returns {{from: number, to: number} | null}
 */
export function retentionDrop(before, after, { document, feed }) {
  const server = keeps(document?.cleanup?.keep_last);
  const ownTable = isTable(readAt(feed, "clean"));
  const from = String(before["clean.keep_last"] ?? "").trim() !== "" || ownTable ? keeps(before["clean.keep_last"]) : server;
  const to = String(after["clean.keep_last"] ?? "").trim() !== "" ? keeps(after["clean.keep_last"]) : server;
  return to < from ? { from, to } : null;
}

/**
 * allowedHooks is the deployment's [[hooks.allow]] list from GET /api/config: the only commands a
 * hook may run. The server refuses any other, so the page offers no other.
 * @param {any} document
 * @returns {{name: string, command: string}[]}
 */
export function allowedHooks(document) {
  const list = Array.isArray(document?.hooks?.allow) ? document.hooks.allow : [];
  return list
    .filter((hook) => typeof hook?.name === "string" && hook.name !== "")
    .map((hook) => ({ name: hook.name, command: [].concat(hook.command ?? []).join(" ") }));
}

/**
 * withHookChoices is the fields with each hook list's choice limited to the allow-list.
 * @param {Field[]} fields
 * @param {any} document GET /api/config's document
 * @returns {Field[]}
 */
export function withHookChoices(fields, document) {
  const choices = [["", "Choose a hook"], ...allowedHooks(document).map((hook) => [hook.name, hook.name])];
  return fields.map((field) =>
    HOOK_LISTS.includes(field.name)
      ? { ...field, hookChoices: choices.length - 1, item: field.item.map((option) => (option.name === "name" ? { ...option, options: choices } : option)) }
      : field,
  );
}

/**
 * scheduleChanged says whether the change moves the feed's update schedule.
 * @param {Record<string, any>} before
 * @param {Record<string, any>} after
 * @param {Field[]} fields
 */
export function scheduleChanged(before, after, fields) {
  return changedFields(before, after, fields).some((field) => field.name === "update_period" || field.name === "cron_schedule");
}
