"use strict";

// Podsync admin UI. Built with DOM APIs and textContent only, so values from feeds and errors
// can never inject markup.

const REFRESH_MS = 30000;

function el(tag, attrs, children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(attrs || {})) {
    if (key === "class") node.className = value;
    else if (key === "text") node.textContent = value;
    // The page's CSP blocks inline style attributes, but setting styles through the CSSOM is allowed.
    else if (key === "style") node.style.cssText = value;
    else node.setAttribute(key, value);
  }
  for (const child of [].concat(children || [])) {
    if (child == null) continue;
    node.append(typeof child === "string" ? document.createTextNode(child) : child);
  }
  return node;
}

async function api(path) {
  const response = await fetch(path, { headers: { Accept: "application/json" }, credentials: "same-origin" });
  if (!response.ok) {
    const text = (await response.text()).trim();
    throw new Error(`${response.status} ${response.statusText}${text ? ": " + text : ""}`);
  }
  return response.json();
}

// apiSend makes a state-changing request. It always resolves with { ok, status, data } so callers
// can handle validation errors (422) and conflicts (409) themselves.
async function apiSend(method, path, body) {
  const response = await fetch(path, {
    method,
    credentials: "same-origin",
    headers: { "Content-Type": "application/json", Accept: "application/json", "X-Podsync-Admin": "1" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  let data = null;
  const text = await response.text();
  try {
    data = text ? JSON.parse(text) : null;
  } catch (err) {
    data = { error: text.trim() || response.statusText };
  }
  return { ok: response.ok, status: response.status, data };
}

function formatBytes(size) {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = size;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) { value /= 1024; unit++; }
  return unit === 0 ? `${value} B` : `${value.toFixed(1)} ${units[unit]}`;
}

function relative(iso) {
  if (!iso) return "";
  const diff = (new Date(iso).getTime() - Date.now()) / 1000;
  const abs = Math.abs(diff);
  const units = [["day", 86400], ["hour", 3600], ["minute", 60]];
  for (const [unit, seconds] of units) {
    if (abs >= seconds) {
      const value = Math.round(abs / seconds);
      const label = `${value} ${unit}${value === 1 ? "" : "s"}`;
      return diff < 0 ? `${label} ago` : `in ${label}`;
    }
  }
  return diff < 0 ? "just now" : "in under a minute";
}

function exact(iso) {
  return iso ? new Date(iso).toLocaleString() : "";
}

// ----- Feeds view -----

const EPISODE_ORDER = [
  ["published", "ok"], ["downloaded", "ok"], ["stored", "ok"],
  ["new", ""], ["planned", ""], ["downloading", "warn"], ["processing", "warn"],
  ["error", "bad"], ["cleaned", ""],
];

function lastRun(feed) {
  const success = feed.last_success_at ? new Date(feed.last_success_at).getTime() : 0;
  const failure = feed.last_failure_at ? new Date(feed.last_failure_at).getTime() : 0;
  if (!success && !failure) {
    return el("div", {}, [el("span", { class: "state idle", text: feed.synced ? "Not run yet" : "Waiting for first sync" })]);
  }
  if (failure > success) {
    return el("div", {}, [
      el("span", { class: "state bad", text: "Failed", title: exact(feed.last_failure_at) }),
      " ", el("span", { class: "muted", text: relative(feed.last_failure_at) }),
      feed.last_failure ? el("div", { class: "error-text", text: feed.last_failure }) : null,
    ]);
  }
  const node = el("div", {}, [
    el("span", { class: "state ok", text: "OK", title: exact(feed.last_success_at) }),
    " ", el("span", { class: "muted", text: relative(feed.last_success_at) }),
  ]);
  if (feed.last_failure) {
    node.append(el("div", { class: "error-text", text: "Episode failures: " + feed.last_failure }));
  }
  return node;
}

function episodeChips(counts) {
  const chips = el("div", { class: "chips" });
  const known = new Set(EPISODE_ORDER.map(([name]) => name));
  for (const [name, tone] of EPISODE_ORDER) {
    if (counts[name]) chips.append(el("span", { class: `chip ${tone}`, text: `${counts[name]} ${name}` }));
  }
  for (const [name, count] of Object.entries(counts)) {
    if (!known.has(name) && count) chips.append(el("span", { class: "chip", text: `${count} ${name}` }));
  }
  if (!chips.childElementCount) chips.append(el("span", { class: "muted", text: "None yet" }));
  return chips;
}

function feedRow(feed) {
  const abs = feed.audiobookshelf
    ? el("div", {}, [el("div", { text: feed.audiobookshelf.directory }), el("div", { class: "muted small", text: `${feed.audiobookshelf.linked} linked` })])
    : el("span", { class: "muted", text: "Off" });

  return el("tr", {}, [
    el("td", {}, [
      el("div", { class: "feed-title", text: feed.title || feed.id }),
      feed.title ? el("div", { class: "feed-id", text: feed.id }) : null,
      el("div", { class: "feed-url", text: feed.url }),
    ]),
    el("td", {}, [
      el("div", {}, [el("code", { text: feed.schedule })]),
      feed.next_run ? el("div", { class: "muted small", text: "Next " + relative(feed.next_run), title: exact(feed.next_run) }) : null,
    ]),
    el("td", {}, [lastRun(feed)]),
    el("td", {}, [
      episodeChips(feed.episodes || {}),
      feed.premium_skipped ? el("div", { class: "chips" }, [el("span", {
        class: "chip warn",
        text: `${feed.premium_skipped} need Premium`,
        title: "Premium episodes are skipped until a Rumble session with Premium access is configured",
      })]) : null,
    ]),
    el("td", {}, [abs]),
    el("td", {}, [updateNowButton(feed.id)]),
  ]);
}

function updateNowButton(feedID) {
  const button = el("button", { class: "button small-button", type: "button", text: "Update now" });
  button.addEventListener("click", async () => {
    button.disabled = true;
    const response = await apiSend("POST", `api/feeds/${encodeURIComponent(feedID)}/update`);
    if (!response.ok) {
      button.textContent = "Failed";
      button.title = (response.data && response.data.error) || `HTTP ${response.status}`;
    } else {
      button.textContent = response.data.queued ? "Queued" : "Already running";
    }
    setTimeout(() => {
      button.textContent = "Update now";
      button.title = "";
      button.disabled = false;
      loadStatus();
    }, 5000);
  });
  return button;
}

// Rumble session states from the server, mapped to a label and a notice tone.
const RUMBLE_SESSION = {
  entitled: ["Premium access confirmed", "ok"],
  unchecked: ["Not checked yet", ""],
  none: ["No session configured", ""],
  no_premium: ["No Premium access", "warn"],
  expired: ["Session expired", "warn"],
  error: ["Cookies file unusable", "error"],
};

// ----- Rumble cookies upload -----

let canUploadCookies = false;
let rumbleUploadNote = null; // { tone, text } shown in the Rumble session notice

// uploadRumbleCookies sends a cookies.txt to the server, which validates and stores it privately.
// It resolves with { ok, status, data }; data carries the stored path and cookie counts, never values.
async function uploadRumbleCookies(file) {
  const body = new FormData();
  body.append("file", file, file.name);
  let response;
  try {
    response = await fetch("api/rumble-cookies", { method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "X-Podsync-Admin": "1" }, body });
  } catch (err) {
    return { ok: false, status: 0, data: { error: err.message } };
  }
  let data = {};
  try { data = await response.json(); } catch (err) { /* Fall back to the status below. */ }
  return { ok: response.ok, status: response.status, data };
}

function describeCookies(stored) {
  const parts = [`${stored.cookies} rumble.com cookie${stored.cookies === 1 ? "" : "s"}`];
  if (stored.expired) parts.push(`${stored.expired} already expired`);
  parts.push(stored.earliest_expiry ? "earliest expiry " + relative(stored.earliest_expiry) : "session cookies only");
  return parts.join(", ");
}

// replaceRumbleCookies uploads a cookies file and makes sure providers.rumble.cookies_file points at
// it. When the configuration already names the stored file, replacing it is enough: Podsync reads
// the file on every update.
async function replaceRumbleCookies(file) {
  const note = (tone, text) => { rumbleUploadNote = { tone, text }; if (lastStatus) renderRumbleSession(lastStatus.rumble); };
  note("", `Uploading ${file.name}…`);
  const uploaded = await uploadRumbleCookies(file);
  if (!uploaded.ok) {
    note("error", (uploaded.data && uploaded.data.error) || `Upload failed (HTTP ${uploaded.status}).`);
    return;
  }
  const stored = uploaded.data;
  let snapshot;
  try {
    snapshot = await api("api/config");
  } catch (err) {
    note("warn", `The cookies were stored (${describeCookies(stored)}), but the configuration could not be read to point at them: ${err.message}. Set providers.rumble.cookies_file to ${stored.path}.`);
    return;
  }
  const doc = snapshot.document || {};
  const current = ((doc.providers || {}).rumble || {}).cookies_file;
  if (current !== stored.path) {
    doc.providers = doc.providers || {};
    doc.providers.rumble = Object.assign({}, doc.providers.rumble, { cookies_file: stored.path });
    const saved = await apiSend("PUT", "api/config", { document: doc, version: snapshot.version });
    if (!saved.ok) {
      const issues = (saved.data && saved.data.validation && saved.data.validation.errors) || [];
      const detail = issues.map((issue) => issue.message).join("; ") || (saved.data && saved.data.error) || `HTTP ${saved.status}`;
      note("warn", `The cookies were stored (${describeCookies(stored)}), but the configuration was not updated: ${detail}. Set providers.rumble.cookies_file to ${stored.path}.`);
      return;
    }
  }
  note("ok", `Cookies uploaded: ${describeCookies(stored)}. Premium access is confirmed the next time a Rumble feed updates.`);
  loadStatus();
}

function uploadCookiesButton(session) {
  const button = el("button", { class: "button small-button", type: "button", text: session.cookies_file ? "Replace cookies.txt…" : "Upload cookies.txt…" });
  button.addEventListener("click", () => document.getElementById("rumble-cookie-input").click());
  return el("div", {}, [button]);
}

function renderRumbleSession(session) {
  const box = document.getElementById("rumble-session");
  if (!session) {
    box.hidden = true;
    return;
  }
  const [label, tone] = RUMBLE_SESSION[session.state] || [session.state, ""];
  const details = [];
  if (session.cookies_file) details.push(session.cookies_file);
  if (session.state !== "none" && session.state !== "error") {
    details.push(`${session.cookies} rumble.com cookie${session.cookies === 1 ? "" : "s"}` +
      (session.expired_cookies ? ` (${session.expired_cookies} expired)` : ""));
  }
  if (session.earliest_expiry) details.push("earliest expiry " + relative(session.earliest_expiry));
  if (session.last_check_at) details.push(`last checked ${relative(session.last_check_at)} by ${session.last_check_feed}`);

  box.className = `notice session ${tone}`.trim();
  // replaceChildren would render a null argument as the text "null", so drop absent parts first.
  box.replaceChildren(...[
    el("div", { class: "notice-title" }, ["Rumble session: ", el("span", { class: `state ${tone === "ok" ? "ok" : tone ? "bad" : "idle"}`, text: label })]),
    el("div", { text: session.message }),
    details.length ? el("div", { class: "muted small", text: details.join(" · "), title: session.earliest_expiry ? "Earliest expiry: " + exact(session.earliest_expiry) : "" }) : null,
    session.insecure_permissions ? el("div", { class: "warn-text small", text: "The cookies file is readable by other users. It holds a login session: restrict it with chmod 600." }) : null,
    rumbleUploadNote ? el("div", { class: rumbleUploadNote.tone === "error" ? "error-text" : rumbleUploadNote.tone === "ok" ? "ok-text" : rumbleUploadNote.tone === "warn" ? "warn-text small" : "muted small", text: rumbleUploadNote.text }) : null,
    canUploadCookies ? uploadCookiesButton(session) : null,
  ].filter(Boolean));
  box.hidden = false;
}

function stat(value, label) {
  return el("div", { class: "stat" }, [el("div", { class: "value", text: String(value) }), el("div", { class: "label", text: label })]);
}

let lastStatus = null;

// providerOf names the media platform behind a feed URL, for the card label and colour dot.
function providerOf(url) {
  let host = "";
  try { host = new URL(url).hostname.toLowerCase(); } catch (err) { /* Show a generic label. */ }
  for (const [key, name, match] of [["youtube", "YouTube", /youtube\.com|youtu\.be/], ["vimeo", "Vimeo", /vimeo\.com/], ["soundcloud", "SoundCloud", /soundcloud\.com/], ["rumble", "Rumble", /rumble\.com/], ["twitch", "Twitch", /twitch\.tv/]]) {
    if (match.test(host)) return { key, name };
  }
  return { key: "other", name: host || "Custom source" };
}

// humanSchedule turns the "@every 12h0m0s" form the status API reports into plain words.
function humanSchedule(schedule) {
  const match = /^@every (?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s)?$/.exec(schedule || "");
  if (!match) return schedule || "Manual schedule";
  const [h, m, s] = [Number(match[1] || 0), Number(match[2] || 0), Number(match[3] || 0)];
  const unit = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;
  if (h && !m && !s) return "Every " + (h === 1 ? "hour" : unit(h, "hour"));
  if (m && !h && !s) return "Every " + (m === 1 ? "minute" : unit(m, "minute"));
  return "Every " + [h && unit(h, "hour"), m && unit(m, "minute"), s && unit(s, "second")].filter(Boolean).join(" ");
}

function renderStatus(status) {
  lastStatus = status;
  const feeds = status.feeds || [];
  const failing = feeds.filter((f) => f.last_failure_at && (!f.last_success_at || new Date(f.last_failure_at) > new Date(f.last_success_at))).length;
  const published = feeds.reduce((sum, f) => sum + ((f.episodes || {}).published || 0), 0);
  const errored = feeds.reduce((sum, f) => sum + ((f.episodes || {}).error || 0), 0);

  document.getElementById("stats").replaceChildren(
    stat(feeds.length, "Feeds"),
    stat(failing, "Failing feeds"),
    stat(published, "Published episodes"),
    stat(errored, "Episodes with errors"),
  );

  const table = document.getElementById("feeds");
  table.tBodies[0].replaceChildren(...feeds.map(feedRow));
  table.hidden = true;
  const cards = document.getElementById("feed-cards");
  const search = (document.getElementById("shell-search")?.value || "").trim().toLowerCase();
  if (cards) {
    const visibleFeeds = feeds.filter((feed) => !search || [feed.id, feed.title, feed.url, feed.schedule].some((value) => String(value || "").toLowerCase().includes(search)));
    cards.replaceChildren(...visibleFeeds.map((feed) => {
      const title = feed.title || feed.id;
      const provider = providerOf(feed.url);
      const state = feed.last_failure_at && (!feed.last_success_at || new Date(feed.last_failure_at) > new Date(feed.last_success_at))
        ? el("span", { class: "chip bad", text: "Needs attention" })
        : el("span", { class: "chip ok", text: "Active" });
      return el("article", { class: "feed-card" }, [
        el("div", { class: "feed-card-head" }, [el("div", {}, [
          (() => { const open = el("button", { class: "card-title", type: "button" }, [el("h2", { text: title })]); open.addEventListener("click", () => showView("feed", "feeds", feed.id)); return open; })(),
          el("div", { class: "feed-card-provider" }, [el("span", { class: "provider-dot provider-" + provider.key }), provider.name, feed.title ? " · " + feed.id : ""]),
        ]), state]),
        el("div", { class: "feed-card-url", text: feed.url }),
        el("div", { class: "feed-card-meta" }, [
          el("span", {}, ["◷ ", humanSchedule(feed.schedule)]),
          el("span", {}, ["▤ ", String(Object.values(feed.episodes || {}).reduce((n, value) => n + value, 0)), " episodes"]),
          feed.format ? el("span", {}, ["♪ ", feed.format === "audio" ? "Audio" : feed.format === "video" ? "Video" : feed.format]) : null,
        ]),
        el("div", { class: "feed-card-run" }, [lastRun(feed)]),
        el("div", { class: "feed-card-actions" }, [updateNowButton(feed.id), (() => { const edit = el("button", { class: "button small-button", text: "Edit settings", type: "button" }); edit.addEventListener("click", () => { showView("config"); if (window.PodsyncEditor) window.PodsyncEditor.focusFeed(feed.id); }); return edit; })()]),
      ]);
    }));
  }
  document.getElementById("feeds-empty").hidden = feeds.length !== 0;
  const noMatch = document.getElementById("feeds-no-match");
  if (noMatch) noMatch.hidden = !(feeds.length && cards && !cards.children.length);
  renderRumbleSession(status.rumble);
  if (status.config_path) document.getElementById("config-path").textContent = status.config_path;
  document.getElementById("updated").textContent = "Updated " + new Date(status.generated_at).toLocaleTimeString();
  const health = document.querySelector(".health");
  if (health) {
    health.replaceChildren(el("span", { class: "status-dot" }), feeds.length && failing === feeds.length ? "Needs attention" : "Podsync is healthy");
    health.classList.toggle("unhealthy", Boolean(feeds.length && failing === feeds.length));
  }
}

async function loadStatus() {
  const errorBox = document.getElementById("feeds-error");
  try {
    renderStatus(await api("api/status"));
    errorBox.hidden = true;
  } catch (err) {
    errorBox.textContent = "Could not load status: " + err.message;
    errorBox.hidden = false;
  }
}

// ----- Settings reference view -----

function typeLabel(schema) {
  if (Array.isArray(schema.type)) return schema.type.join(" or ");
  if (schema.format === "duration") return "duration";
  if (schema.type === "array" && schema.items) return `list of ${schema.items.type === "object" ? "tables" : typeLabel(schema.items)}`;
  if (schema.type === "object" && schema.additionalProperties) return "map";
  return schema.type || "value";
}

function optionNode(name, schema) {
  const head = el("div", { class: "option-head" }, [
    el("span", { class: "option-name", text: name }),
    el("span", { class: "badge", text: typeLabel(schema) }),
    schema["x-secret"] ? el("span", { class: "badge secret", text: "secret" }) : null,
  ]);
  const node = el("div", { class: "option" }, [head]);
  if (schema.description) node.append(el("div", { class: "option-desc", text: schema.description }));
  if (schema.enum) node.append(el("div", { class: "option-desc", text: "One of: " + schema.enum.join(", ") }));

  const nested = schema.properties ? schema
    : schema.items && schema.items.properties ? schema.items
      : schema.additionalProperties && schema.additionalProperties.properties ? schema.additionalProperties
        : null;
  if (nested) {
    const children = el("div", { class: "nested" });
    for (const key of nested["x-order"] || Object.keys(nested.properties)) {
      children.append(optionNode(key, nested.properties[key]));
    }
    node.append(children);
  }
  return node;
}

function renderSchema(schema) {
  const container = document.getElementById("settings");
  const sections = [];
  for (const key of schema["x-order"] || Object.keys(schema.properties || {})) {
    const section = schema.properties[key];
    const body = el("div", { class: "body" });
    const target = section.properties ? section
      : section.additionalProperties && section.additionalProperties.properties ? section.additionalProperties
        : null;
    if (section.description) body.append(el("p", { class: "muted", text: section.description }));
    if (target) {
      if (target !== section) body.append(el("p", { class: "muted small", text: "Each entry, keyed by ID, has these options:" }));
      for (const name of target["x-order"] || Object.keys(target.properties)) body.append(optionNode(name, target.properties[name]));
    } else {
      body.append(optionNode(key, section));
    }
    sections.push(el("details", { class: "section" }, [el("summary", { text: key }), body]));
  }
  container.replaceChildren(...sections);
}

let schemaLoaded = false;
async function loadSchema() {
  if (schemaLoaded) return;
  try {
    renderSchema(await api("api/schema"));
    schemaLoaded = true;
  } catch (err) {
    document.getElementById("settings").replaceChildren(el("div", { class: "notice error", text: "Could not load settings: " + err.message }));
  }
}

// ----- Shell -----

// navKey identifies the sidebar entry to highlight; several entries can open the same view.
function showView(name, navKey, arg) {
  const key = navKey || (name === "config" ? "settings-root" : name);
  for (const tab of document.querySelectorAll(".tab")) tab.setAttribute("aria-selected", String((tab.dataset.nav || tab.dataset.view) === key));
  document.body.dataset.view = name;
  for (const view of document.querySelectorAll(".view")) view.hidden = view.id !== `view-${name}`;
  if (name === "settings") loadSchema();
  if (window.PodsyncViews) {
    if (name === "feed") window.PodsyncViews.showFeed(arg);
    if (name === "episode" && window.PodsyncEpisode) window.PodsyncEpisode.show(arg);
    if (name === "manage" && window.PodsyncManage) window.PodsyncManage.show();
  }
  if (window.PodsyncLogs) {
    if (name === "logs") window.PodsyncLogs.show();
    if (name === "users" && window.PodsyncUsers) window.PodsyncUsers.show();
    else window.PodsyncLogs.hide();
    if (name === "activity") window.PodsyncViews.showActivity();
    if (name === "storage") window.PodsyncViews.showStorage();
  }
  if (window.PodsyncSignatures) {
    if (name === "signatures") window.PodsyncSignatures.show();
    else window.PodsyncSignatures.hide();
  }
  if (name === "config" && window.PodsyncEditor) window.PodsyncEditor.show();
  if (name === "history" && window.PodsyncEditor) window.PodsyncEditor.showHistory();
}

// saveSetup persists only global cleanup and provider settings; it never writes feed configuration.
async function saveSetup(event) {
  event.preventDefault();
  const box = document.getElementById("setup-message");
  const show = (tone, text, items) => {
    box.className = `notice ${tone}`;
    box.replaceChildren(...[
      el("div", { text }),
      items && items.length ? el("ul", {}, items.map((item) => el("li", { text: item }))) : null,
    ].filter(Boolean));
    box.hidden = false;
  };

  const password = document.getElementById("setup-password").value;
  if (password !== document.getElementById("setup-password-repeat").value) {
    show("error", "The admin passwords do not match.");
    return;
  }
  let loaded;
  try {
    loaded = await api("api/config");
  } catch (err) {
    show("error", "Could not load the configuration: " + err.message);
    return;
  }
  const doc = loaded.document;
  doc.cleanup = doc.cleanup || {};
  const keep = document.getElementById("setup-keep-last").value;
  if (keep === "") delete doc.cleanup.keep_last;
  else doc.cleanup.keep_last = Number(keep);
  if (Object.keys(doc.cleanup).length === 0) delete doc.cleanup;
  const cookieInput = document.getElementById("setup-rumble-cookies");
  if (cookieInput.files.length) {
    const uploaded = await uploadRumbleCookies(cookieInput.files[0]);
    if (!uploaded.ok) {
      show("error", (uploaded.data && uploaded.data.error) || "Could not upload the cookies file.");
      return;
    }
    const result = uploaded.data;
    doc.providers = doc.providers || {};
    doc.providers.rumble = Object.assign({}, doc.providers.rumble, { cookies_file: result.path });
  }
  const hashResponse = await apiSend("POST", "api/password-hash", { password });
  if (!hashResponse.ok) {
    show("error", (hashResponse.data && hashResponse.data.error) || "Could not create the admin password.");
    return;
  }
  doc.admin = doc.admin || {};
  doc.admin.password_hash = hashResponse.data.hash;

  // Save against the version this form was built from, so a concurrent edit is reported, not lost.
  const response = await apiSend("PUT", "api/config", { document: doc, version: loaded.version });
  if (!response.ok) {
    const issues = (response.data && response.data.validation && response.data.validation.errors) || [];
    show("error", (response.data && response.data.error) || `Setup could not be saved (HTTP ${response.status}).`,
      issues.map((issue) => (issue.path && issue.path.length ? issue.path.join(".") + ": " : "") + issue.message));
    return;
  }
  show("ok", "Global settings saved and live. No feed was created; add feeds later in Configuration. The new admin password takes effect after restart.");
  loadStatus();
}

async function loadIdentity() {
  try {
    const me = await api("api/me");
    document.getElementById("who").textContent = me.user;
    document.getElementById("sidebar-meta").textContent = `${me.version} · ${me.auth_mode} auth`;
    document.getElementById("setup-banner").hidden = !me.setup;
    for (const node of document.querySelectorAll("[data-requires-setup]")) node.hidden = !me.setup;
    for (const node of document.querySelectorAll("[data-requires-signatures]")) node.hidden = !me.signatures;
    for (const node of document.querySelectorAll("[data-requires-logs]")) node.hidden = !me.logs;
    for (const node of document.querySelectorAll("[data-requires-users]")) node.hidden = !me.session_login;
    // Show "Sign out" only when signed in with a session; Basic and proxy sign-in have no sign-out.
    fetch("api/v1/session", { credentials: "same-origin", headers: { Accept: "application/json" } })
      .then((response) => {
        document.getElementById("sign-out").hidden = !response.ok;
        // HTTP Basic sign-in is deprecated for the browser (decision 0009); warn only when it is what this browser used.
        document.getElementById("basic-auth-banner").hidden = response.ok || me.auth_mode !== "password";
      })
      .catch(() => {});
    canUploadCookies = Boolean(me.files && me.editable);
    if (lastStatus) renderRumbleSession(lastStatus.rumble);
    if (window.PodsyncSignatures) window.PodsyncSignatures.setIdentity(me);
    if (window.PodsyncManage) window.PodsyncManage.setIdentity(me);
    if (me.setup) showView("setup");
    // With the editor available, it replaces the read-only settings reference.
    for (const tab of document.querySelectorAll("[data-requires-editor]")) tab.hidden = !me.editable;
    for (const tab of document.querySelectorAll("[data-read-only]")) tab.hidden = me.editable;
  } catch (err) {
    document.getElementById("who").textContent = "";
  }
}

document.addEventListener("DOMContentLoaded", () => {
  for (const tab of document.querySelectorAll(".tab")) tab.addEventListener("click", () => {
    showView(tab.dataset.view, tab.dataset.nav);
    const category = tab.dataset.configNav && document.querySelector(`[data-config-category="${tab.dataset.configNav}"]`);
    if (category) category.click();
    else if (tab.dataset.nav === "settings-root") document.querySelector('[data-config-category="all"]')?.click();
  });
  for (const link of document.querySelectorAll("[data-open-view]")) {
    link.addEventListener("click", (event) => {
      event.preventDefault();
      showView(link.dataset.openView);
    });
  }
  document.getElementById("refresh").addEventListener("click", loadStatus);
  document.getElementById("sign-out").addEventListener("click", async () => {
    await apiSend("DELETE", "api/v1/session");
    window.location.assign("login.html");
  });
  document.getElementById("refresh-feeds").addEventListener("click", loadStatus);
  document.getElementById("shell-search").addEventListener("input", () => { if (lastStatus) renderStatus(lastStatus); });
  document.addEventListener("keydown", (event) => {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") {
      event.preventDefault();
      document.getElementById("shell-search").focus();
    }
  });
  document.getElementById("setup-form").addEventListener("submit", saveSetup);
  const cookieInput = document.getElementById("rumble-cookie-input");
  cookieInput.addEventListener("change", () => {
    const file = cookieInput.files[0];
    cookieInput.value = "";
    if (file) replaceRumbleCookies(file);
  });
  const importInput = document.getElementById("config-import");
  importInput.addEventListener("change", () => {
    if (window.PodsyncEditor) window.PodsyncEditor.importFile(importInput.files[0]);
    importInput.value = "";
  });
  loadIdentity();
  loadStatus();
  setInterval(() => { if (!document.hidden) loadStatus(); }, REFRESH_MS);
});
