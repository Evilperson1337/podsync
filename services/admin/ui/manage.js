"use strict";

// Feeds page: list, add, edit and remove feeds without going through the full settings editor.
// Changes go through the same configuration API the editor uses (validated, backed up and applied
// immediately), and the common options are here; everything else stays in the settings editor.
// Built with DOM APIs and textContent only, like app.js, whose el/api/apiSend helpers it uses.
window.PodsyncManage = (() => {
  const state = { editable: false, feeds: {}, status: {}, editing: null, loaded: false };

  const $ = (id) => document.getElementById(id);

  const FORMATS = [["", "Default (video)"], ["audio", "Audio (mp3)"], ["video", "Video (mp4)"]];
  const QUALITIES = [["", "Default (high)"], ["high", "High"], ["low", "Low"]];
  const PERIODS = [["", "Default (every 6 hours)"], ["1h", "Every hour"], ["3h", "Every 3 hours"], ["6h", "Every 6 hours"], ["12h", "Every 12 hours"], ["24h", "Every day"], ["168h", "Every week"]];

  // ----- Helpers -----

  // slugFor suggests a feed ID from a source URL: its last path segment, lowercased and trimmed.
  function slugFor(url, taken) {
    let slug = "";
    try {
      const parts = new URL(url).pathname.split("/").filter(Boolean);
      slug = (parts[parts.length - 1] || "").replace(/^@/, "");
    } catch (err) { /* Not a URL yet. */ }
    slug = slug.toLowerCase().replace(/[^a-z0-9_-]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 24);
    if (!slug) slug = providerOf(url).key === "other" ? "feed" : providerOf(url).key;
    let candidate = slug;
    for (let n = 2; taken.has(candidate); n++) candidate = `${slug}-${n}`;
    return candidate;
  }

  function notice(tone, text, items) {
    const box = $("manage-message");
    if (!text) {
      box.replaceChildren();
      return;
    }
    box.replaceChildren(el("div", { class: `notice ${tone}` }, [
      el("div", { text }),
      items && items.length ? el("ul", {}, items.map((item) => el("li", { text: item }))) : null,
    ]));
    box.scrollIntoView({ block: "nearest", behavior: "smooth" });
  }

  function issueLines(response) {
    const issues = (response.data && response.data.validation && response.data.validation.errors) || [];
    return issues.map((issue) => (issue.path && issue.path.length ? issue.path.join(".") + ": " : "") + issue.message);
  }

  function saveError(response, action) {
    if (response.status === 409) {
      notice("error", "The configuration file changed since this page loaded. Reload the page and try again.");
      return;
    }
    notice("error", `Could not ${action}: ${(response.data && response.data.error) || "HTTP " + response.status}`, issueLines(response));
  }

  // withConfig loads the current configuration, lets change edit it, and saves it. It refuses to run
  // while the settings editor holds unsaved edits, which a save from here would otherwise outdate.
  async function withConfig(change, action) {
    if (window.PodsyncEditor && window.PodsyncEditor.isDirty()) {
      notice("warn", "The Settings tab has unsaved changes. Save or discard them there first, so they are not lost.");
      return false;
    }
    let snapshot;
    try {
      snapshot = await api("api/config");
    } catch (err) {
      notice("error", "Could not load the configuration: " + err.message);
      return false;
    }
    const doc = snapshot.document || {};
    const problem = change(doc);
    if (problem) {
      notice("error", problem);
      return false;
    }
    const response = await apiSend("PUT", "api/config", { document: doc, version: snapshot.version });
    if (!response.ok) {
      saveError(response, action);
      return false;
    }
    if (window.PodsyncEditor) window.PodsyncEditor.invalidate();
    return response.data;
  }

  // ----- List -----

  async function load() {
    const body = $("manage-table").tBodies[0];
    const [status, snapshot] = await Promise.allSettled([api("api/status"), state.editable ? api("api/config") : Promise.resolve(null)]);
    state.status = {};
    if (status.status === "fulfilled") for (const feed of status.value.feeds || []) state.status[feed.id] = feed;
    state.feeds = {};
    if (snapshot.status === "fulfilled" && snapshot.value) {
      state.feeds = (snapshot.value.document || {}).feeds || {};
    } else {
      for (const [id, feed] of Object.entries(state.status)) state.feeds[id] = { url: feed.url, format: feed.format };
    }
    if (status.status === "rejected" && snapshot.status === "rejected") {
      body.replaceChildren(el("tr", {}, [el("td", { colspan: "6", class: "error-text", text: "Could not load feeds: " + status.reason.message })]));
      return;
    }
    state.loaded = true;
    render();
  }

  function render() {
    const ids = Object.keys(state.feeds).sort();
    $("manage-count").textContent = ids.length ? `${ids.length} feed${ids.length === 1 ? "" : "s"}` : "";
    const body = $("manage-table").tBodies[0];
    if (!ids.length) {
      body.replaceChildren(el("tr", {}, [el("td", { colspan: "6", class: "muted", text: state.editable ? "No feeds yet. Use Add feed to create the first one." : "No feeds are configured." })]));
      return;
    }
    body.replaceChildren(...ids.map((id) => row(id)));
  }

  function actionButton(label, onClick, extra) {
    const button = el("button", { class: "button small-button" + (extra ? " " + extra : ""), type: "button", text: label });
    button.addEventListener("click", onClick);
    return button;
  }

  function row(id) {
    const config = state.feeds[id] || {};
    const live = state.status[id];
    const provider = providerOf(config.url || (live && live.url) || "");
    const failing = live && live.last_failure_at && (!live.last_success_at || new Date(live.last_failure_at) > new Date(live.last_success_at));
    const total = live ? Object.values(live.episodes || {}).reduce((n, v) => n + v, 0) : 0;
    const open = el("button", { class: "text-link", type: "button", text: (live && live.title) || id });
    open.addEventListener("click", () => showView("feed", "feeds", id));
    const actions = el("div", { class: "row-actions" }, [updateNowButton(id)]);
    if (state.editable) {
      actions.append(
        actionButton("Edit", () => openForm(id)),
        actionButton("Remove", () => removeFeed(id), "danger"),
      );
    }
    return el("tr", {}, [
      el("td", {}, [open, el("div", { class: "feed-card-provider" }, [el("span", { class: "provider-dot provider-" + provider.key }), provider.name, " · ", el("code", { text: id })])]),
      el("td", {}, [el("div", { class: "feed-url", text: config.url || "" })]),
      el("td", {}, [live ? humanSchedule(live.schedule) : humanSchedule(config.cron_schedule ? config.cron_schedule : config.update_period ? `@every ${config.update_period}` : "")]),
      el("td", { text: config.format || "video" }),
      el("td", {}, [live ? el("span", { text: String(total) }) : el("span", { class: "muted", text: "Not running yet" }), failing ? el("div", {}, [el("span", { class: "chip bad", text: "Failing" })]) : null]),
      el("td", {}, [actions]),
    ]);
  }

  // ----- Form -----

  function field(label, control, help) {
    return el("label", { class: "manage-field" }, [el("span", { class: "manage-label", text: label }), control, help ? el("span", { class: "muted small", text: help }) : null]);
  }

  function select(id, options) {
    return el("select", { id }, options.map(([value, text]) => el("option", { value, text })));
  }

  function textInput(id, attrs) {
    return el("input", Object.assign({ id, type: "text", autocomplete: "off", spellcheck: "false" }, attrs || {}));
  }

  function buildForm() {
    const form = $("manage-form");
    form.replaceChildren(
      el("h2", { id: "manage-form-title", text: "Add a feed" }),
      el("div", { class: "manage-grid" }, [
        field("Source URL", textInput("mf-url", { placeholder: "https://www.youtube.com/@channel" }), "A channel, playlist, user or show on YouTube, Vimeo, SoundCloud, Twitch or Rumble."),
        field("Feed ID", textInput("mf-id", { placeholder: "my-show" }), "Names the feed in its podcast URL and storage folder. It cannot be changed here once created."),
        field("Format", select("mf-format", FORMATS)),
        field("Quality", select("mf-quality", QUALITIES)),
        field("Check for new episodes", select("mf-period", PERIODS), "Set a cron schedule under Advanced settings for exact times."),
        field("Episodes checked per update", textInput("mf-page", { inputmode: "numeric", placeholder: "50" })),
        field("Maximum video height", textInput("mf-height", { inputmode: "numeric", placeholder: "e.g. 720" }), "Video feeds only."),
        field("Keep this many episodes", textInput("mf-keep", { inputmode: "numeric", placeholder: "Use the global setting" }), "Older episodes are deleted after each update."),
      ]),
      el("div", { class: "manage-checks" }, [
        el("label", {}, [el("input", { id: "mf-opml", type: "checkbox" }), " Include in the OPML file"]),
        el("label", {}, [el("input", { id: "mf-private", type: "checkbox" }), " Ask podcast directories not to index this feed"]),
      ]),
      el("div", { class: "manage-buttons" }, [
        el("button", { class: "button primary", id: "mf-save", type: "submit", text: "Add feed" }),
        el("button", { class: "button", id: "mf-cancel", type: "button", text: "Cancel" }),
        el("button", { class: "button", id: "mf-advanced", type: "button", text: "Advanced settings…", hidden: "" }),
      ]),
    );
    $("mf-cancel").addEventListener("click", closeForm);
    $("mf-advanced").addEventListener("click", () => {
      const id = state.editing;
      showView("config");
      if (id && window.PodsyncEditor) window.PodsyncEditor.focusFeed(id);
    });
    $("mf-url").addEventListener("input", () => {
      if (state.editing === null && !$("mf-id").dataset.touched) $("mf-id").value = $("mf-url").value.trim() ? slugFor($("mf-url").value.trim(), new Set(Object.keys(state.feeds))) : "";
    });
    $("mf-id").addEventListener("input", () => { $("mf-id").dataset.touched = "1"; });
    $("mf-url").parentElement.append(el("span", { id: "mf-url-hint", class: "small" }));
    $("mf-url").addEventListener("change", () => checkUrl());
    $("mf-url").addEventListener("input", () => notice("", ""));
  }

  // checkUrl asks the server whether Podsync can build a feed from the URL and shows the answer.
  async function checkUrl() {
    const hint = $("mf-url-hint");
    const link = $("mf-url").value.trim();
    hint.textContent = "";
    if (!link) return null;
    try {
      const result = await api(`api/feed-url?url=${encodeURIComponent(link)}`);
      hint.className = "small " + (result.valid ? "ok-text" : "error-text");
      hint.textContent = result.valid ? `Recognised: ${providerOf(link).name} ${result.kind}.` : `Podsync cannot use this URL: ${result.error}`;
      return result;
    } catch (err) {
      return null; // The check is advisory; saving still validates the configuration.
    }
  }

  function openForm(id) {
    const form = $("manage-form");
    if (!$("mf-url")) buildForm();
    const editing = id !== undefined;
    state.editing = editing ? id : null;
    const config = editing ? state.feeds[id] || {} : {};
    $("manage-form-title").textContent = editing ? `Edit ${id}` : "Add a feed";
    $("mf-save").textContent = editing ? "Save changes" : "Add feed";
    $("mf-advanced").hidden = !editing;
    $("mf-url").value = config.url || "";
    $("mf-url-hint").textContent = "";
    $("mf-id").value = editing ? id : "";
    $("mf-id").disabled = editing;
    delete $("mf-id").dataset.touched;
    $("mf-format").value = ["audio", "video"].includes(config.format) ? config.format : "";
    $("mf-quality").value = ["high", "low"].includes(config.quality) ? config.quality : "";
    const period = typeof config.update_period === "string" ? config.update_period : "";
    if (period && ![...$("mf-period").options].some((option) => option.value === period)) {
      $("mf-period").append(el("option", { value: period, text: `Every ${period} (current)` }));
    }
    $("mf-period").value = period;
    $("mf-page").value = config.page_size || "";
    $("mf-height").value = config.max_height || "";
    $("mf-keep").value = (config.clean && config.clean.keep_last) || "";
    $("mf-opml").checked = Boolean(config.opml);
    $("mf-private").checked = Boolean(config.private_feed);
    // A custom format or cron schedule is left alone here and shown as such.
    $("mf-format").disabled = config.format === "custom";
    if (config.format === "custom") $("mf-format").title = "This feed uses a custom format; change it under Advanced settings.";
    $("mf-period").disabled = Boolean(config.cron_schedule);
    if (config.cron_schedule) $("mf-period").title = `This feed uses the cron schedule ${config.cron_schedule}; change it under Advanced settings.`;
    form.hidden = false;
    notice("", "");
    form.scrollIntoView({ block: "start", behavior: "smooth" });
    (editing ? $("mf-page") : $("mf-url")).focus();
  }

  function closeForm() {
    $("manage-form").hidden = true;
    state.editing = null;
  }

  function number(id, label) {
    const raw = $(id).value.trim();
    if (raw === "") return { value: undefined };
    const value = Number(raw);
    if (!Number.isInteger(value) || value < 0) return { error: `${label} must be a whole number.` };
    return { value };
  }

  // applyForm writes the form's values into a feed object, leaving options it does not show alone.
  function applyForm(feed) {
    const set = (key, value) => { if (value === undefined || value === "" || value === false) delete feed[key]; else feed[key] = value; };
    set("url", $("mf-url").value.trim());
    if (!$("mf-format").disabled) set("format", $("mf-format").value);
    set("quality", $("mf-quality").value);
    if (!$("mf-period").disabled) set("update_period", $("mf-period").value);
    const page = number("mf-page", "Episodes checked per update");
    const height = number("mf-height", "Maximum video height");
    const keep = number("mf-keep", "Episodes to keep");
    const error = page.error || height.error || keep.error;
    if (error) return error;
    set("page_size", page.value);
    set("max_height", height.value);
    if (keep.value === undefined) {
      if (feed.clean) { delete feed.clean.keep_last; if (!Object.keys(feed.clean).length) delete feed.clean; }
    } else {
      feed.clean = Object.assign({}, feed.clean, { keep_last: keep.value });
    }
    set("opml", $("mf-opml").checked);
    set("private_feed", $("mf-private").checked);
    return "";
  }

  async function submit(event) {
    event.preventDefault();
    const editing = state.editing;
    const id = editing !== null ? editing : $("mf-id").value.trim();
    if (!$("mf-url").value.trim()) {
      notice("error", "Enter the source URL.");
      return;
    }
    if (!id) {
      notice("error", "Enter a feed ID.");
      return;
    }
    if (!/^[A-Za-z0-9_-]+$/.test(id)) {
      notice("error", "A feed ID may only contain letters, digits, hyphens and underscores.");
      return;
    }
    const button = $("mf-save");
    button.disabled = true;
    const checked = await checkUrl();
    if (checked && !checked.valid) {
      button.disabled = false;
      notice("error", `Podsync cannot use this URL: ${checked.error}`);
      return;
    }
    const saved = await withConfig((doc) => {
      doc.feeds = doc.feeds || {};
      if (editing === null && Object.keys(doc.feeds).some((existing) => existing.toLowerCase() === id.toLowerCase())) return `A feed named "${id}" already exists.`;
      const feed = editing !== null ? doc.feeds[id] : {};
      if (!feed) return `Feed "${id}" is no longer in the configuration.`;
      const problem = applyForm(feed);
      if (problem) return problem;
      doc.feeds[id] = feed;
      return "";
    }, editing !== null ? "save the feed" : "add the feed");
    button.disabled = false;
    if (!saved) return;
    closeForm();
    notice("ok", editing !== null ? `Saved ${id}. The change applies now.` : `Added ${id}. Podsync starts its first update right away.`);
    await load();
    loadStatus();
  }

  async function removeFeed(id) {
    const live = state.status[id];
    const detail = live ? ` Its ${Object.values(live.episodes || {}).reduce((n, v) => n + v, 0)} stored episodes stay on disk.` : "";
    if (!window.confirm(`Remove the feed "${id}" from the configuration? It stops updating and its podcast feed is no longer served.${detail} The previous configuration is kept in History.`)) return;
    const saved = await withConfig((doc) => {
      if (!doc.feeds || !doc.feeds[id]) return `Feed "${id}" is no longer in the configuration.`;
      delete doc.feeds[id];
      return "";
    }, "remove the feed");
    if (!saved) return;
    notice("ok", `Removed ${id}. Restore the earlier configuration from History to bring it back.`);
    await load();
    loadStatus();
  }

  // ----- Shell -----

  async function show() {
    state.editable = Boolean(window.PodsyncManage.editable);
    $("manage-add").hidden = !state.editable;
    $("manage-readonly").hidden = state.editable;
    if (!$("mf-url")) buildForm();
    await load();
  }

  document.addEventListener("DOMContentLoaded", () => {
    $("manage-add").addEventListener("click", () => openForm());
    $("manage-form").addEventListener("submit", submit);
  });

  return { show, setIdentity: (me) => { window.PodsyncManage.editable = Boolean(me.editable); }, editable: false, slugFor };
})();
