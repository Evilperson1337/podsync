// Audio profiles in Feed configuration's Processing section. A profile is a named copy of the
// Processing settings: copying one into a feed writes its values into the feed after a preview of
// every setting it changes, and the feed remembers only which profile it came from. Editing a
// profile later changes no feed; a feed takes the edit only when it is updated from the profile.
//
// The server's routes are services/admin/profile_api.go. Copying needs the preview's token, which
// the server refuses (409) when the profile or the feed's Processing settings changed since.
import { h, uid } from "./components/base.js";
import "./components/notice.js";
import { SETTINGS } from "./feed-settings.js";

// The settings a profile carries, in the server's order (services/admin/profiles.go).
export const PROFILE_FIELDS = [
  "custom.sponsorblock.enabled",
  "custom.sponsorblock.categories",
  "custom.sponsorblock.min_votes",
  "silence.enabled",
  "silence.min_seconds",
  "silence.threshold_db",
  "silence.keep_seconds",
  "signature_rules",
];

const PROFILES = "/api/v1/profiles";
const feedPath = (feedId, rest) => `/api/v1/feeds/${encodeURIComponent(feedId)}/${rest}`;
const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

/** processingOf reads the profile settings a feed's table sets, keyed by field. */
export function processingOf(feed) {
  const out = {};
  for (const field of PROFILE_FIELDS) {
    let value = feed;
    for (const key of field.split(".")) value = value !== null && typeof value === "object" ? value[key] : undefined;
    if (value !== undefined && value !== null) out[field] = structuredClone(value);
  }
  return out;
}

/** labelOf names a profile field as the Processing section does. */
export function labelOf(field) {
  return SETTINGS.find((setting) => setting.name === field)?.label ?? field;
}

/** describe writes a setting's value in words. null or undefined is unset. */
export function describe(value) {
  if (value === null || value === undefined) return "Not set (default)";
  if (typeof value === "boolean") return value ? "On" : "Off";
  if (Array.isArray(value)) {
    if (value.length === 0) return "None";
    return value.map((item) => (item && typeof item === "object" ? `${item.file ?? "?"} (${item.action ?? "?"})` : String(item))).join(", ");
  }
  return String(value);
}

/** provenanceText says where a feed's Processing settings came from. */
export function provenanceText(provenance) {
  if (!provenance) return "These settings were not copied from a profile.";
  const when = provenance.copied_at ? ` on ${dateTime.format(new Date(provenance.copied_at))}` : "";
  const moved = provenance.profile_revision > provenance.copied_revision ? " The profile has changed since; preview it to see what updating would change." : "";
  return `Copied from “${provenance.profile_name}”${when}.${moved}`;
}

const failure = (outcome, fallback) => outcome.body?.error?.message || fallback;

/**
 * mountFeedProfiles draws the profile panel for one feed.
 * @param {object} ctx
 * @param {{request: Function}} ctx.api
 * @param {string} ctx.feedId
 * @param {() => any} ctx.feed the feed's saved table
 * @param {() => boolean} ctx.dirty whether the form has unsaved changes
 * @param {{open: Function}} ctx.confirm
 * @param {(message: string) => void} ctx.announce
 * @param {() => Promise<void>} ctx.copied reloads the feed's settings after a copy
 * @returns {{node: Element, load: () => Promise<void>}}
 */
export function mountFeedProfiles(ctx) {
  const { api, feedId } = ctx;
  let profiles = [];
  let preview = null;

  const provenanceLine = h("p", { class: "ps-muted" });
  const choiceId = uid("fp-choice");
  const choice = h("select", { id: choiceId });
  const nameId = uid("fp-name");
  // Enter here creates the profile rather than submitting the settings form around it.
  const nameInput = h("input", {
    id: nameId,
    type: "text",
    maxlength: "100",
    autocomplete: "off",
    onkeydown: (event) => event.key === "Enter" && (event.preventDefault(), createProfile()),
  });
  const message = h("div", { class: "ps-feed-profiles-message" });
  const previewHost = h("div", { class: "ps-feed-profiles-preview" });
  const chosen = () => profiles.find((profile) => String(profile.id) === choice.value) ?? null;
  const tell = (tone, text) => {
    message.replaceChildren(text ? h("ps-notice", { kind: "banner", tone, message: text }) : "");
    if (text) ctx.announce(text);
  };

  const pick = h(
    "div",
    { class: "ps-field-row" },
    h("div", { class: "ps-field" }, h("label", { for: choiceId }, "Profile"), choice),
    h(
      "div",
      { class: "ps-feed-profiles-actions" },
      h("button", { type: "button", onclick: () => showPreview() }, "Preview copy"),
      h("button", { type: "button", onclick: () => replaceProfile() }, "Replace with this feed's settings"),
      h("button", { type: "button", onclick: () => removeProfile() }, "Delete profile"),
    ),
  );
  const create = h(
    "div",
    { class: "ps-field-row" },
    h("div", { class: "ps-field" }, h("label", { for: nameId }, "New profile name"), nameInput),
    h("div", { class: "ps-feed-profiles-actions" }, h("button", { type: "button", onclick: () => createProfile() }, "Save as new profile")),
  );
  const node = h(
    "section",
    { class: "ps-feed-config-group ps-feed-profiles", "data-group": "profiles", hidden: true },
    h("h3", {}, "Audio profile"),
    h("p", { class: "ps-muted" }, "A profile is a named copy of these settings. Copying one writes its values into this feed after a preview. Editing a profile later does not change feeds that copied it."),
    provenanceLine,
    pick,
    create,
    message,
    previewHost,
  );

  async function load() {
    const [list, provenance] = await Promise.all([api.request(PROFILES), api.request(feedPath(feedId, "profile"))]);
    if (!list.ok) return; // a server without profiles: the panel stays hidden
    node.hidden = false;
    drawProfiles(list.body?.profiles ?? []);
    provenanceLine.textContent = provenanceText(provenance.ok ? provenance.body?.profile : null);
    if (provenance.ok && provenance.body?.profile) choice.value = String(provenance.body.profile.profile_id);
  }

  function drawProfiles(list, keep = choice.value) {
    profiles = list;
    choice.replaceChildren(...(profiles.length ? profiles.map((p) => h("option", { value: String(p.id) }, p.name)) : [h("option", { value: "" }, "No profiles yet")]));
    choice.value = profiles.some((p) => String(p.id) === keep) ? keep : String(profiles[0]?.id ?? "");
    pick.querySelectorAll("button").forEach((b) => (b.disabled = profiles.length === 0));
  }

  // Profiles read the saved settings, so unsaved edits must be saved or discarded first.
  function blocked() {
    if (!ctx.dirty()) return false;
    tell("warning", "Save or discard your changes before using profiles.");
    return true;
  }

  async function reloadList() {
    const list = await api.request(PROFILES);
    if (list.ok) drawProfiles(list.body?.profiles ?? []);
  }

  async function createProfile() {
    if (blocked()) return;
    const name = nameInput.value.trim();
    if (!name) {
      tell("warning", "Name the new profile first.");
      nameInput.focus();
      return;
    }
    const outcome = await api.request(PROFILES, { method: "POST", body: { name, settings: processingOf(ctx.feed()) } });
    if (!outcome.ok) return tell("danger", failure(outcome, "The profile was not saved."));
    nameInput.value = "";
    await reloadList();
    choice.value = String(outcome.body.id);
    tell("success", `Saved this feed's Processing settings as “${outcome.body.name}”.`);
  }

  async function replaceProfile() {
    const profile = chosen();
    if (!profile || blocked()) return;
    const sure = await ctx.confirm.open({
      title: `Replace “${profile.name}”?`,
      message: `“${profile.name}” will hold this feed's Processing settings. Feeds that copied it keep their own values until they are updated from it.`,
      confirmLabel: "Replace profile",
    });
    if (!sure) return;
    const outcome = await api.request(`${PROFILES}/${profile.id}`, { method: "PUT", body: { name: profile.name, revision: profile.revision, settings: processingOf(ctx.feed()) } });
    if (!outcome.ok) {
      await reloadList();
      return tell("danger", failure(outcome, "The profile was not changed."));
    }
    await load();
    tell("success", `“${profile.name}” now holds this feed's Processing settings. No feed was changed.`);
  }

  async function removeProfile() {
    const profile = chosen();
    if (!profile) return;
    const sure = await ctx.confirm.open({
      title: `Delete “${profile.name}”?`,
      message: "Feeds that copied it keep their settings; they only stop showing where they came from.",
      confirmLabel: "Delete profile",
      destructive: true,
    });
    if (!sure) return;
    const outcome = await api.request(`${PROFILES}/${profile.id}`, { method: "DELETE" });
    if (!outcome.ok && outcome.status !== 404) return tell("danger", failure(outcome, "The profile was not deleted."));
    preview = null;
    previewHost.replaceChildren();
    await load();
    tell("success", `Deleted “${profile.name}”.`);
  }

  async function showPreview() {
    const profile = chosen();
    if (!profile || blocked()) return;
    const outcome = await api.request(`${feedPath(feedId, "profile-preview")}?profile_id=${profile.id}`);
    if (!outcome.ok) return tell("danger", failure(outcome, "The preview could not be made."));
    tell("", "");
    preview = outcome.body;
    drawPreview();
  }

  function drawPreview() {
    const changes = preview.changes ?? [];
    const name = preview.profile?.name ?? "the profile";
    const summary =
      changes.length === 0
        ? `This feed's Processing settings already match “${name}”. Copying only records where they came from.`
        : `Copying “${name}” changes ${changes.length === 1 ? "1 setting" : `${changes.length} settings`}. Nothing is saved until you copy.`;
    const table = changes.length
      ? h(
          "table",
          { class: "ps-feed-profiles-diff" },
          h("caption", {}, `Changes from “${name}”`),
          h("thead", {}, h("tr", {}, h("th", { scope: "col" }, "Setting"), h("th", { scope: "col" }, "This feed now"), h("th", { scope: "col" }, "From the profile"))),
          h(
            "tbody",
            {},
            changes.map((change) => h("tr", { "data-field": change.field }, h("th", { scope: "row" }, labelOf(change.field)), h("td", {}, describe(change.current)), h("td", {}, describe(change.profile)))),
          ),
        )
      : "";
    previewHost.replaceChildren(
      h("p", { role: "status" }, summary),
      table,
      h(
        "div",
        { class: "ps-feed-profiles-actions" },
        h("button", { type: "button", class: "ps-primary", onclick: () => copy() }, "Copy into this feed"),
        h("button", { type: "button", onclick: () => cancel() }, "Cancel"),
      ),
    );
    ctx.announce(summary);
  }

  function cancel() {
    preview = null;
    previewHost.replaceChildren();
    ctx.announce("Nothing was copied.");
  }

  async function copy() {
    if (!preview || blocked()) return;
    const outcome = await api.request(feedPath(feedId, "profile"), { method: "POST", body: { profile_id: preview.profile.id, preview_token: preview.token } });
    const name = preview.profile.name;
    preview = null;
    previewHost.replaceChildren();
    if (outcome.status === 409) {
      await reloadList();
      return tell("warning", "The profile or this feed's Processing settings changed since the preview. Nothing was copied; preview it again.");
    }
    if (!outcome.ok) return tell("danger", failure(outcome, "Nothing was copied."));
    await ctx.copied();
    await load();
    const late = outcome.body?.reload_error ? ` Podsync could not apply all of it yet: ${outcome.body.reload_error}` : "";
    tell(late ? "warning" : "success", `Copied “${name}” into this feed. New episodes use these settings; downloaded ones change only when reprocessed.${late}`);
  }

  return { node, load };
}
