// The fields of one feed's configuration as a form edits them, with no DOM: which options the
// form shows (FIELDS), what the server's schema (GET /api/schema) says about each, the feed object
// the values make for PUT /api/config, the checks the form makes before the server's, where a
// server validation issue belongs, and the part of the values a draft may keep. Add feed builds a
// new feed from FIELDS; Feed configuration (feed-settings.js) edits one with a larger table and
// writes back only what changed (valuesOf, applyChanges).
//
// Values are a flat map from a field's name to a string or a boolean. A name is the option's path
// inside the feed, dotted ("custom.title"), except the form's own fields (feed: false), which are
// not written as they are: "id" names the feed, "schedule_mode" picks update_period or
// cron_schedule, and "duplicate_ok" confirms a second feed for a source already configured. A list
// of tables (control "items") has a value per item and option, named "<list>.<index>.<option>".
import { holdsSecret } from "./drafts.js";
import { providerLabel } from "./library.js";

/**
 * @typedef {object} Field
 * @property {string} name the option's dotted path in the feed, or the form's own name
 * @property {string} step the step, or section, that shows it
 * @property {string} label
 * @property {"text" | "url" | "textarea" | "select" | "checkbox" | "integer" | "number" | "list" | "items"} control
 *   "list" is a list of strings, one per line; "items" a list of tables, each with the item fields
 * @property {string} [group] a part of the step ("more", "filters")
 * @property {[string, string][]} [options] value and label, for a select
 * @property {string} [placeholder]
 * @property {string} [help] from the schema's description unless the table sets it
 * @property {boolean} [feed] false for the form's own fields
 * @property {boolean} [secret] the schema marks the option x-secret
 * @property {Field[]} [item] the fields of one entry of an "items" list, named inside the entry
 * @property {string} [itemLabel] what one entry is called ("Signature rule")
 */

// The options the old Feeds page's add form had (services/admin/ui/manage.js), plus the podcast
// identity and filters of the approved design. Everything else (custom formats, downloader
// arguments, hooks, signature rules, silence, SponsorBlock, Audiobookshelf) is Feed configuration's.
/** @type {Field[]} */
export const FIELDS = [
  { name: "url", step: "source", label: "Source URL", control: "url", placeholder: "https://www.youtube.com/@creator" },
  {
    name: "id",
    step: "source",
    label: "Feed ID",
    control: "text",
    feed: false,
    help: "Names the feed in its podcast address and storage folder. Letters, digits, hyphens and underscores. It cannot be changed later.",
  },
  { name: "duplicate_ok", step: "source", label: "Add this source again as a separate feed", control: "checkbox", feed: false },

  { name: "custom.title", step: "metadata", label: "Podcast title", control: "text", placeholder: "Taken from the source" },
  { name: "custom.author", step: "metadata", label: "Author", control: "text", placeholder: "Taken from the source" },
  { name: "custom.description", step: "metadata", label: "Description", control: "textarea", placeholder: "Taken from the source" },
  { name: "custom.cover_art", step: "metadata", label: "Artwork URL (optional)", control: "url" },
  { name: "custom.rss_metadata_url", step: "metadata", label: "External RSS metadata URL (optional)", control: "url" },
  { name: "custom.category", step: "metadata", label: "Category", control: "text" },
  { name: "custom.lang", step: "metadata", label: "Language", control: "text", placeholder: "en" },
  { name: "custom.explicit", step: "metadata", label: "Explicit content", control: "checkbox" },
  { name: "custom.link", step: "metadata", group: "more", label: "Website link", control: "url" },
  { name: "custom.ownerName", step: "metadata", group: "more", label: "Owner name", control: "text" },
  { name: "custom.ownerEmail", step: "metadata", group: "more", label: "Owner email", control: "text" },

  {
    name: "format",
    step: "settings",
    label: "Output format",
    control: "select",
    options: [
      ["", "Default (video)"],
      ["audio", "Audio (mp3)"],
      ["video", "Video (mp4)"],
    ],
  },
  {
    name: "quality",
    step: "settings",
    label: "Quality",
    control: "select",
    options: [
      ["", "Default (high)"],
      ["high", "High"],
      ["low", "Low"],
    ],
  },
  { name: "max_height", step: "settings", label: "Maximum video height", control: "integer", placeholder: "e.g. 720", help: "Video feeds only, in pixels." },
  {
    name: "schedule_mode",
    step: "settings",
    label: "Update mode",
    control: "select",
    feed: false,
    options: [
      ["interval", "Regular interval"],
      ["cron", "Cron schedule"],
    ],
  },
  {
    name: "update_period",
    step: "settings",
    label: "Check for new episodes",
    control: "select",
    options: [
      ["", "Default (every 6 hours)"],
      ["1h", "Every hour"],
      ["3h", "Every 3 hours"],
      ["6h", "Every 6 hours"],
      ["12h", "Every 12 hours"],
      ["24h", "Every day"],
      ["168h", "Every week"],
    ],
  },
  { name: "cron_schedule", step: "settings", label: "Cron schedule", control: "text", placeholder: "0 */6 * * *" },
  { name: "page_size", step: "settings", label: "Episodes checked per update", control: "integer", placeholder: "50" },
  { name: "clean.keep_last", step: "settings", label: "Keep this many episodes", control: "integer", help: "Older episodes are deleted after each update." },
  { name: "opml", step: "settings", label: "Include in the OPML file", control: "checkbox" },
  { name: "private_feed", step: "settings", label: "Ask podcast directories not to index this feed", control: "checkbox" },
  {
    name: "playlist_sort",
    step: "settings",
    group: "filters",
    label: "Read a playlist",
    control: "select",
    options: [
      ["", "From the start (default)"],
      ["asc", "From the start"],
      ["desc", "From the end"],
    ],
  },
  { name: "filters.title", step: "settings", group: "filters", label: "Title must match", control: "text", placeholder: "Regular expression" },
  { name: "filters.not_title", step: "settings", group: "filters", label: "Title must not match", control: "text", placeholder: "Regular expression" },
  { name: "filters.description", step: "settings", group: "filters", label: "Description must match", control: "text", placeholder: "Regular expression" },
  { name: "filters.not_description", step: "settings", group: "filters", label: "Description must not match", control: "text", placeholder: "Regular expression" },
  { name: "filters.min_duration", step: "settings", group: "filters", label: "Shortest episode (seconds)", control: "integer" },
  { name: "filters.max_duration", step: "settings", group: "filters", label: "Longest episode (seconds)", control: "integer" },
  { name: "filters.min_age", step: "settings", group: "filters", label: "Skip episodes newer than (days)", control: "integer" },
  { name: "filters.max_age", step: "settings", group: "filters", label: "Skip episodes older than (days)", control: "integer" },
];

// Options that must be web addresses when set. The server checks rss_metadata_url itself.
const WEB_ADDRESSES = new Set(["custom.cover_art", "custom.rss_metadata_url", "custom.link"]);

export const ID_PATTERN = /^[A-Za-z0-9_-]+$/;

/**
 * feedSchema is the schema of one feed: the entries of the top-level feeds map.
 * @param {any} schema GET /api/schema
 */
export const feedSchema = (schema) => schema?.properties?.feeds?.additionalProperties ?? null;

/**
 * schemaAt is the schema of the option at a dotted name inside a feed, or null.
 * @param {any} feed feedSchema(schema)
 * @param {string} name
 */
export function schemaAt(feed, name) {
  let node = feed;
  for (const part of name.split(".")) {
    node = node?.properties?.[part];
    if (!node) return null;
  }
  return node;
}

/**
 * fieldsFor is the table of fields this server's schema knows, each with its description as help
 * unless the table has its own, and its x-secret mark. An option the schema lacks is left out, so
 * the form never writes an option the server would refuse.
 * @param {any} schema GET /api/schema
 * @returns {Field[]}
 */
export function fieldsFor(schema, table = FIELDS) {
  return described(feedSchema(schema), table);
}

function described(node, table) {
  if (!node) return [];
  return table.flatMap((field) => {
    if (field.feed === false) return [field];
    const option = schemaAt(node, field.name);
    if (!option) return [];
    const known = { ...field, help: field.help ?? option.description ?? "", secret: Boolean(option["x-secret"]) };
    if (field.item) known.item = described(option.items, field.item);
    return [known];
  });
}

/**
 * blankValues is a new feed's values: every field empty, interval updates.
 * @param {Field[]} fields
 */
export function blankValues(fields) {
  const values = {};
  for (const field of fields) values[field.name] = field.control === "checkbox" ? false : field.control === "select" ? (field.options?.[0]?.[0] ?? "") : "";
  return values;
}

/**
 * shown reports whether a field is part of the form for these values: the schedule shows the
 * option its mode writes, and the duplicate confirmation shows only for a source in use.
 * @param {Field} field
 * @param {Record<string, any>} values
 * @param {{sourceUsedBy?: string | null}} [context]
 */
export function shown(field, values, context = {}) {
  if (field.name === "update_period") return values.schedule_mode !== "cron";
  if (field.name === "cron_schedule") return values.schedule_mode === "cron";
  if (field.name === "duplicate_ok") return Boolean(context.sourceUsedBy);
  if (field.name.startsWith("custom_format.")) return values.format === "custom";
  return true;
}

const text = (value) => (typeof value === "string" ? value.trim() : "");

/**
 * sameSource compares two source addresses the way a person would: scheme, host case, a "www."
 * prefix and a trailing slash do not matter.
 */
export function sameSource(a, b) {
  const key = (link) => {
    try {
      const url = new URL(text(link));
      return `${url.hostname.toLowerCase().replace(/^www\./, "")}${url.pathname.replace(/\/+$/, "")}${url.search}`;
    } catch {
      return text(link).toLowerCase();
    }
  };
  return text(a) !== "" && key(a) === key(b);
}

/**
 * existingFeeds reads what the configuration already has, for the duplicate checks.
 * @param {any} document GET /api/config's document
 * @returns {{id: string, url: string}[]}
 */
export function existingFeeds(document) {
  const feeds = document?.feeds;
  if (!feeds || typeof feeds !== "object") return [];
  return Object.entries(feeds).map(([id, feed]) => ({ id, url: typeof feed?.url === "string" ? feed.url : "" }));
}

/**
 * slugFor suggests a feed ID from a source address: its last path segment, lower case, with
 * anything but letters, digits, hyphens and underscores made a hyphen, kept unique among taken
 * (compared without case) with a number. As the old Feeds page did.
 * @param {string} link
 * @param {string[]} taken
 */
export function slugFor(link, taken) {
  let slug = "";
  let host = "";
  try {
    const url = new URL(text(link));
    host = url.hostname;
    const parts = url.pathname.split("/").filter(Boolean);
    slug = (parts.at(-1) ?? "").replace(/^@/, "");
  } catch {
    return "";
  }
  slug = slug
    .toLowerCase()
    .replace(/[^a-z0-9_-]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 24);
  if (!slug) slug = host.replace(/^www\./, "").split(".")[0] || "feed";
  const used = new Set(taken.map((id) => id.toLowerCase()));
  let candidate = slug;
  for (let n = 2; used.has(candidate); n++) candidate = `${slug}-${n}`;
  return candidate;
}

/**
 * @typedef {object} SourceCheck what GET /api/feed-url said about an address
 * @property {string} url the address checked
 * @property {"checking" | "valid" | "invalid" | "unreachable"} state
 * @property {string} [provider]
 * @property {string} [kind]
 * @property {string} [error]
 */

/**
 * describeCheck is the sentence the form shows and announces for a source check.
 * @param {SourceCheck | null} check
 */
export function describeCheck(check) {
  switch (check?.state) {
    case "checking":
      return "Checking the address…";
    case "valid":
      return `Podsync can use this ${providerLabel(check.provider ?? "")} ${check.kind || "source"}.`;
    case "invalid":
      return `Podsync cannot use this address: ${check.error || "it is not a supported source."}`;
    case "unreachable":
      return "Podsync could not be reached to check this address.";
    default:
      return "";
  }
}

/**
 * @typedef {object} Context what the checks need besides the values
 * @property {{id: string, url: string}[]} [existing] the feeds already configured
 * @property {SourceCheck | null} [check] the last source check
 */

/**
 * sourceUser is the ID of a configured feed with the same source, or null.
 * @param {Record<string, any>} values
 * @param {Context} context
 */
export function sourceUser(values, { existing = [] } = {}) {
  return existing.find((feed) => sameSource(feed.url, values.url))?.id ?? null;
}

/**
 * validate checks the fields of one step before the server does, and returns a message per field
 * name that has a problem. Hidden fields are not checked.
 * @param {string} step
 * @param {Record<string, any>} values
 * @param {Field[]} fields
 * @param {Context} [context]
 * @returns {Record<string, string>}
 */
export function validate(step, values, fields, context = {}) {
  const errors = {};
  const usedBy = sourceUser(values, context);
  for (const field of fields) {
    if (field.step !== step || !shown(field, values, { sourceUsedBy: usedBy })) continue;
    const message = problem(field, values, context, usedBy);
    if (message) errors[field.name] = message;
  }
  return errors;
}

function problem(field, values, context, usedBy) {
  const value = values[field.name];
  const raw = text(value);
  switch (field.name) {
    case "url": {
      if (!raw) return "Enter the source URL.";
      // Without a source check (Feed configuration), the server checks the address on save.
      if (!("check" in context)) return /^https?:\/\/\S+$/i.test(raw) ? "" : "Enter an address that starts with http:// or https://.";
      const check = context.check;
      if (!check || check.url !== raw) return "Check this address first.";
      if (check.state === "valid") return "";
      if (check.state === "checking") return "Wait for the address check to finish.";
      return describeCheck(check);
    }
    case "id": {
      if (!raw) return "Enter a feed ID.";
      if (!ID_PATTERN.test(raw)) return "Use only letters, digits, hyphens and underscores.";
      const taken = (context.existing ?? []).find((feed) => feed.id.toLowerCase() === raw.toLowerCase());
      return taken ? `A feed with the ID "${taken.id}" already exists.` : "";
    }
    case "duplicate_ok":
      return usedBy && value !== true ? `This source is already the feed "${usedBy}". Tick the box to add it again as a separate feed.` : "";
    case "cron_schedule":
      return raw ? "" : "Enter a cron schedule, or choose Regular interval.";
  }
  if (raw && field.control === "integer" && !/^\d+$/.test(raw)) return "Enter a whole number, 0 or more.";
  if (raw && field.control === "number" && !Number.isFinite(Number(raw))) return "Enter a number, such as 0.5 or -40.";
  if (raw && WEB_ADDRESSES.has(field.name) && !/^https?:\/\/\S+$/i.test(raw)) return "Enter an address that starts with http:// or https://.";
  return "";
}

/**
 * feedDocument is the feed object the values make, as the configuration file holds it. Empty
 * text, unticked boxes and default choices are left out, so the server's defaults apply, as the
 * old Feeds page did.
 * @param {Record<string, any>} values
 * @param {Field[]} fields
 */
export function feedDocument(values, fields) {
  const feed = {};
  for (const field of fields) {
    if (field.feed === false || !shown(field, values)) continue;
    const value = values[field.name];
    let out;
    if (field.control === "checkbox") out = value === true ? true : undefined;
    else if (field.control === "integer") out = text(value) === "" ? undefined : Number(text(value));
    else out = text(value) === "" ? undefined : text(value);
    if (out !== undefined) setPath(feed, field.name.split("."), out);
  }
  return feed;
}

function setPath(target, parts, value) {
  let node = target;
  for (const part of parts.slice(0, -1)) node = node[part] ??= {};
  node[parts.at(-1)] = value;
}

/**
 * withFeed is a copy of the configuration document with the feed added under id.
 * @param {any} document
 * @param {string} id
 * @param {object} feed
 */
export function withFeed(document, id, feed) {
  const next = structuredClone(document ?? {});
  next.feeds = { ...(next.feeds ?? {}), [id]: feed };
  return next;
}

/**
 * placeIssues sorts the server's validation issues (POST /api/config/validate, or a 422 from
 * PUT /api/config) into the fields they name, for the feed with this ID, and the rest. An issue
 * below a field the form does not show belongs to the nearest field above it, if any.
 * @param {{path?: string[], message: string}[]} issues
 * @param {string} id
 * @param {Field[]} fields
 * @returns {{fields: Record<string, string>, other: string[]}}
 */
export function placeIssues(issues, id, fields) {
  const placed = { fields: {}, other: [] };
  const names = new Set(fields.map((field) => field.name));
  for (const issue of issues ?? []) {
    const path = Array.isArray(issue?.path) ? issue.path : [];
    const message = typeof issue?.message === "string" ? issue.message : "";
    let name = null;
    if (path[0] === "feeds" && path[1] === id) {
      for (let length = path.length; length > 2 && !name; length--) {
        const candidate = path.slice(2, length).join(".");
        if (names.has(candidate)) name = candidate;
      }
    }
    if (name && !placed.fields[name]) placed.fields[name] = message;
    else placed.other.push(message);
  }
  return placed;
}

/**
 * draftValue is what a draft may keep of the values: no option the schema marks secret, and no
 * name the draft policy would take for a secret (drafts.js refuses a whole draft that has one).
 * @param {Record<string, any>} values
 * @param {Field[]} fields
 */
export function draftValue(values, fields) {
  const secret = new Set(fields.filter((field) => field.secret).map((field) => field.name));
  return Object.fromEntries(Object.entries(values).filter(([name]) => !secret.has(name) && !holdsSecret({ [name]: true })));
}

/**
 * optionLabel is how a select's value reads: its option's words.
 * @param {Field | undefined} field
 * @param {any} value
 */
export function optionLabel(field, value) {
  return field?.options?.find(([option]) => option === value)?.[1] ?? String(value ?? "");
}

/**
 * feedAddress is where the feed will be served: <hostname>/<ID>.xml (pkg/feed.XMLURL), or "" when
 * the configuration sets no hostname.
 * @param {any} document
 * @param {string} id
 */
export function feedAddress(document, id) {
  const hostname = text(document?.server?.hostname);
  return hostname && text(id) ? `${hostname.replace(/\/+$/, "")}/${text(id)}.xml` : "";
}

/**
 * feedSection is the part of a configuration file preview (TOML) that holds the feed with this ID:
 * from its table header to the next table that is not one of its own, without the comment that
 * belongs to that next table. Only the feed is shown, since the rest of the preview holds secrets.
 * It is null when the preview has no such table.
 * @param {string} preview
 * @param {string} id
 */
export function feedSection(preview, id) {
  if (typeof preview !== "string" || !ID_PATTERN.test(id)) return null;
  const lines = preview.split("\n");
  const own = (header) => header === `[feeds.${id}]` || header.startsWith(`[feeds.${id}.`) || header.startsWith(`[[feeds.${id}.`);
  const start = lines.findIndex((line) => line.trim() === `[feeds.${id}]`);
  if (start < 0) return null;
  const kept = [];
  for (const line of lines.slice(start)) {
    const trimmed = line.trim();
    if (trimmed.startsWith("[") && !own(trimmed)) break;
    kept.push(line);
  }
  while (kept.length && (kept.at(-1).trim() === "" || kept.at(-1).trim().startsWith("#"))) kept.pop();
  const indent = Math.min(...kept.filter((line) => line.trim()).map((line) => line.length - line.trimStart().length));
  return kept.map((line) => line.slice(indent)).join("\n");
}

// --- Editing a feed that exists: its values, and writing back only what changed. ---

// keyIn is the spelling of name that obj uses: the server reads keys without regard to case, so a
// hand-written "Custom" is the same table as "custom".
function keyIn(obj, name) {
  if (!obj || typeof obj !== "object" || Object.hasOwn(obj, name)) return name;
  const lower = name.toLowerCase();
  return Object.keys(obj).find((key) => key.toLowerCase() === lower) ?? name;
}

/**
 * readAt is the value at a dotted path inside obj, or undefined.
 * @param {any} obj
 * @param {string} path
 */
export function readAt(obj, path) {
  let node = obj;
  for (const part of path.split(".")) {
    if (node === null || typeof node !== "object") return undefined;
    node = node[keyIn(node, part)];
  }
  return node;
}

function writeAt(obj, path, value) {
  const parts = path.split(".");
  let node = obj;
  for (const part of parts.slice(0, -1)) {
    const key = keyIn(node, part);
    if (node[key] === null || typeof node[key] !== "object" || Array.isArray(node[key])) node[key] = {};
    node = node[key];
  }
  node[keyIn(node, parts.at(-1))] = value;
}

// removeAt deletes the value at path and the tables it leaves empty, up to the feed itself.
function removeAt(obj, path) {
  const parts = path.split(".");
  const trail = [];
  let node = obj;
  for (const part of parts.slice(0, -1)) {
    const key = keyIn(node, part);
    if (node[key] === null || typeof node[key] !== "object") return;
    trail.push([node, key]);
    node = node[key];
  }
  delete node[keyIn(node, parts.at(-1))];
  for (const [parent, key] of trail.reverse()) {
    if (Object.keys(parent[key]).length > 0) break;
    delete parent[key];
  }
}

// asText is how an option's value reads in its control.
function asText(field, value) {
  if (field.secret) return ""; // never shown; typing replaces it
  if (value === undefined || value === null) return "";
  if (field.control === "list") return Array.isArray(value) ? value.join("\n") : String(value);
  return String(value);
}

// fromText is the option's value for what its control holds, or undefined for "not set".
function fromText(field, raw) {
  if (field.control === "checkbox") return raw === true ? true : undefined;
  const value = text(raw);
  if (value === "") return undefined;
  if (field.control === "integer" || field.control === "number") return Number(value);
  if (field.control === "list") {
    const lines = value.split("\n").map((line) => line.trim()).filter(Boolean);
    return lines.length ? lines : undefined;
  }
  return value;
}

/**
 * valuesOf is the values a form shows for an existing feed: every field's option as text, a box
 * ticked for true, a secret empty, and the schedule mode the feed uses.
 * @param {any} feed the feed's table from the configuration document
 * @param {Field[]} fields
 */
export function valuesOf(feed, fields) {
  const values = {};
  for (const field of fields) {
    if (field.name === "schedule_mode") values.schedule_mode = text(readAt(feed, "cron_schedule")) ? "cron" : "interval";
    if (field.feed === false) continue;
    const value = readAt(feed, field.name);
    if (field.control === "items") {
      (Array.isArray(value) ? value : []).forEach((entry, index) => {
        for (const option of field.item ?? []) values[`${field.name}.${index}.${option.name}`] = asText(option, readAt(entry, option.name));
      });
    } else if (field.control === "checkbox") values[field.name] = value === true;
    else values[field.name] = asText(field, value);
  }
  return values;
}

/**
 * itemCount is how many entries an "items" list has in the values.
 * @param {Record<string, any>} values
 * @param {string} name
 */
export function itemCount(values, name) {
  let count = 0;
  for (const key of Object.keys(values)) {
    const match = key.startsWith(`${name}.`) ? /^(\d+)\./.exec(key.slice(name.length + 1)) : null;
    if (match) count = Math.max(count, Number(match[1]) + 1);
  }
  return count;
}

/**
 * expandItems is the fields with each "items" list replaced by its entries' fields, named as
 * their values are, so checks, issues and drafts treat them like any other field.
 * @param {Field[]} fields
 * @param {Record<string, any>} values
 * @returns {Field[]}
 */
export function expandItems(fields, values) {
  return fields.flatMap((field) => {
    if (field.control !== "items") return [field];
    return Array.from({ length: itemCount(values, field.name) }, (_, index) =>
      (field.item ?? []).map((option) => ({ ...option, name: `${field.name}.${index}.${option.name}`, step: field.step, group: field.group })),
    ).flat();
  });
}

// effective is a field's value as it would be written: "" for a field the values hide.
function effective(field, values) {
  if (!shown(field, values)) return field.control === "checkbox" ? false : "";
  return values[field.name] ?? (field.control === "checkbox" ? false : "");
}

// entriesOf is an "items" list's values, for comparing and writing.
function entriesOf(field, values) {
  return Array.from({ length: itemCount(values, field.name) }, (_, index) =>
    Object.fromEntries((field.item ?? []).map((option) => [option.name, values[`${field.name}.${index}.${option.name}`] ?? ""])),
  );
}

/**
 * changedFields is the fields whose written value differs between two sets of values.
 * @param {Record<string, any>} before
 * @param {Record<string, any>} after
 * @param {Field[]} fields
 * @returns {Field[]}
 */
export function changedFields(before, after, fields) {
  return fields.filter((field) => {
    if (field.feed === false) return false;
    if (field.control === "items") return JSON.stringify(entriesOf(field, before)) !== JSON.stringify(entriesOf(field, after));
    if (field.secret) return text(after[field.name]) !== "";
    const a = effective(field, before);
    const b = effective(field, after);
    return typeof a === "string" && typeof b === "string" ? a.trim() !== b.trim() : a !== b;
  });
}

/**
 * applyChanges is a copy of the feed with the options that changed written, and nothing else
 * touched: an option the form does not show, or one left as it was, keeps its value and spelling.
 * A cleared option is removed, with any table it leaves empty, so the server's default applies.
 * An "items" list that changed is written whole, without its empty entries.
 * @param {any} feed the feed's table as loaded
 * @param {Record<string, any>} before the values it was loaded as (valuesOf)
 * @param {Record<string, any>} after the values now
 * @param {Field[]} fields
 */
export function applyChanges(feed, before, after, fields) {
  const next = structuredClone(feed ?? {});
  for (const field of changedFields(before, after, fields)) {
    let value;
    if (field.control === "items") {
      const entries = entriesOf(field, after)
        .map((entry) => {
          const table = {};
          for (const option of field.item ?? []) {
            const out = fromText(option, entry[option.name]);
            if (out !== undefined) table[option.name] = out;
          }
          return table;
        })
        .filter((table) => Object.keys(table).length > 0);
      value = entries.length ? entries : undefined;
    } else value = fromText(field, effective(field, after));
    if (value === undefined) removeAt(next, field.name);
    else writeAt(next, field.name, value);
  }
  return next;
}
