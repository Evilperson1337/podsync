"use strict";

// Podsync configuration editor. Forms are generated from the configuration schema; values are
// edited on a copy of the document and sent back whole. Secrets arrive as a placeholder and are
// only replaced when the user enters a new value. Built with DOM APIs and textContent only.

(function () {
  const PLACEHOLDER = "__podsync_secret_unchanged__";
  const FEED_ID = /^[A-Za-z0-9_-]+$/;
  const PROVIDERS = ["youtube", "vimeo", "soundcloud", "twitch", "rumble"];

  const state = {
    schema: null,
    snapshot: null,
    original: null,
    doc: null,
    openPaths: new Set(),
    // pending holds new map entries (such as a token provider) that have no value yet, by map path.
    pending: {},
    // issues are the latest validation problems, re-applied as highlights after each render.
    issues: [],
    loading: null,
  };

  // ----- document helpers -----

  const clone = (value) => (value === undefined ? undefined : JSON.parse(JSON.stringify(value)));

  function stableStringify(value) {
    if (Array.isArray(value)) return "[" + value.map(stableStringify).join(",") + "]";
    if (value && typeof value === "object") {
      return "{" + Object.keys(value).sort().map((key) => JSON.stringify(key) + ":" + stableStringify(value[key])).join(",") + "}";
    }
    return JSON.stringify(value);
  }

  // docKey finds the spelling of name used in obj (the decoder matches keys case-insensitively).
  function docKey(obj, name) {
    if (!obj || typeof obj !== "object") return name;
    if (Object.prototype.hasOwnProperty.call(obj, name)) return name;
    const lower = name.toLowerCase();
    return Object.keys(obj).find((key) => key.toLowerCase() === lower) || name;
  }

  function getAt(path) {
    let node = state.doc;
    for (const segment of path) {
      if (node == null || typeof node !== "object") return undefined;
      node = Array.isArray(node) ? node[segment] : node[docKey(node, segment)];
    }
    return node;
  }

  function setAt(path, value) {
    let node = state.doc;
    for (let i = 0; i < path.length - 1; i++) {
      const key = Array.isArray(node) ? path[i] : docKey(node, path[i]);
      if (node[key] == null || typeof node[key] !== "object") node[key] = {};
      node = node[key];
    }
    const last = path[path.length - 1];
    node[Array.isArray(node) ? last : docKey(node, last)] = value;
    changed();
  }

  // deleteAt removes a value and any nested tables it leaves empty (top-level sections stay).
  function deleteAt(path) {
    const parents = [];
    let node = state.doc;
    for (let i = 0; i < path.length - 1; i++) {
      if (node == null || typeof node !== "object") return;
      parents.push([node, Array.isArray(node) ? path[i] : docKey(node, path[i])]);
      node = node[parents[parents.length - 1][1]];
    }
    if (node == null || typeof node !== "object") return;
    const last = path[path.length - 1];
    if (Array.isArray(node)) node.splice(last, 1);
    else delete node[docKey(node, last)];
    for (let i = parents.length - 1; i >= 1; i--) {
      const [parent, key] = parents[i];
      const child = parent[key];
      if (child && typeof child === "object" && !Array.isArray(child) && Object.keys(child).length === 0) delete parent[key];
      else break;
    }
    changed();
  }

  const pathKey = (path) => path.map((p) => String(p).toLowerCase()).join("\u0000");

  function envOverride(path) {
    const key = pathKey(path);
    return (state.snapshot.env_overrides || []).find((o) => pathKey(o.path) === key);
  }

  // ----- ownership -----

  const samePrefix = (prefix, path) => prefix.length <= path.length && prefix.every((p, i) => p.toLowerCase() === String(path[i]).toLowerCase());

  // tierOf returns the owner of a path: the tier of the longest listed prefix.
  function tierOf(path) {
    let best = null;
    for (const entry of state.snapshot.tiers || []) {
      if (samePrefix(entry.path, path) && (!best || entry.path.length > best.path.length)) best = entry;
    }
    return best ? best.tier : "";
  }

  // readOnly is true for a deployment setting with nothing editable below it.
  function readOnly(path) {
    if (tierOf(path) !== "deployment") return false;
    return !(state.snapshot.tiers || []).some((entry) => entry.tier !== "deployment" && entry.path.length > path.length && samePrefix(path, entry.path));
  }

  function locked(children) {
    return el("div", { class: "read-only" }, [
      el("div", { class: "muted small", text: "Deployment setting: read-only here. Change it in the configuration file or with an environment variable." }),
      el("fieldset", { class: "plain", disabled: "" }, children),
    ]);
  }

  // ----- schema helpers -----

  function kind(schema) {
    if (!schema) return "string";
    if (Array.isArray(schema.type)) return "flex";
    if (schema.format === "duration") return "duration";
    if (schema.enum) return "enum";
    if (schema.type === "array") return schema.items && schema.items.type === "object" ? "objectlist" : "list";
    if (schema.type === "object") {
      if (schema.properties) return "object";
      const entry = schema.additionalProperties;
      return entry && entry.type === "object" && entry.properties ? "map" : "scalarmap";
    }
    return schema.type || "string";
  }

  const orderOf = (schema) => schema["x-order"] || Object.keys(schema.properties || {});
  const isSecret = (schema) => Boolean(schema && schema["x-secret"]);

  // ----- state -----

  function dirty() {
    return state.doc && stableStringify(state.doc) !== stableStringify(state.original);
  }

  function changed() {
    const isDirty = dirty();
    document.getElementById("editor-state").textContent = isDirty ? "Unsaved changes" : "No changes";
    document.getElementById("editor-state").className = isDirty ? "state warn-text" : "muted";
    document.getElementById("editor-save").disabled = !isDirty;
    document.getElementById("editor-discard").disabled = !isDirty;
  }

  function message(container, tone, title, items, action) {
    const box = el("div", { class: `notice ${tone}` }, [el("div", { class: "notice-title", text: title })]);
    if (items && items.length) box.append(el("ul", {}, issueList(items)));
    if (action) box.append(action);
    container.replaceChildren(box);
  }

  function clearMessages() {
    document.getElementById("editor-messages").replaceChildren();
  }

  // ----- validation issues -----

  function issueText(issue) {
    return typeof issue === "string" ? issue : issue.message;
  }

  // issueTarget finds the element for an issue: the option itself, or the closest enclosing
  // section that exists (for example for an unknown key).
  function issueTarget(path) {
    for (let length = path.length; length > 0; length--) {
      const key = path.slice(0, length).join(".");
      const node = document.querySelector(`#editor-form [data-path="${key.replace(/["\\]/g, "\\$&")}"]`);
      if (node) return node;
    }
    return null;
  }

  function openAncestors(node) {
    for (let parent = node; parent; parent = parent.parentElement) {
      if (parent.tagName === "DETAILS") {
        parent.open = true;
        if (parent.dataset.path) state.openPaths.add(pathKey(parent.dataset.path.split(".")));
      }
    }
  }

  function applyIssues() {
    for (const node of document.querySelectorAll("#editor-form .invalid")) node.classList.remove("invalid");
    for (const node of document.querySelectorAll("#editor-form .issue-note")) node.remove();
    for (const issue of state.issues) {
      if (!issue.path || issue.path.length === 0) continue;
      const target = issueTarget(issue.path);
      if (!target) continue;
      target.classList.add("invalid");
      openAncestors(target);
      const note = el("div", { class: "field-error issue-note", text: issue.message });
      const place = target.matches(".field") ? target.querySelector(".field-control") : target.querySelector(":scope > .body") || target;
      const input = target.matches(".field") && target.querySelector("input, select, textarea");
      if (input) {
        const id = `issue-${state.issues.indexOf(issue)}`;
        note.id = id;
        input.setAttribute("aria-invalid", "true");
        input.setAttribute("aria-describedby", [input.getAttribute("aria-describedby"), id].filter(Boolean).join(" "));
      }
      place.prepend(note);
    }
  }

  function setIssues(issues) {
    state.issues = issues || [];
    applyIssues();
  }

  // issueList renders issues with their option path; clicking a path shows the option.
  function issueList(issues) {
    return issues.map((issue) => {
      if (typeof issue === "string" || !issue.path || issue.path.length === 0) return el("li", { text: issueText(issue) });
      const link = el("button", { class: "link-button", type: "button", text: issue.path.join(".") });
      link.addEventListener("click", () => {
        const target = issueTarget(issue.path);
        if (!target) return;
        openAncestors(target);
        target.scrollIntoView({ block: "center", behavior: "smooth" });
        const input = target.querySelector("input, select, textarea");
        if (input) input.focus();
      });
      return el("li", {}, [link, " ", el("span", { text: issue.message })]);
    });
  }

  function showRestart(sections) {
    const box = document.getElementById("editor-restart");
    box.hidden = !sections || sections.length === 0;
    if (!box.hidden) {
      box.textContent = `Restart Podsync to apply saved changes to: ${sections.map((s) => `[${s}]`).join(", ")}. Everything else is already applied.`;
    }
  }

  function showPreview(text) {
    const wrap = document.getElementById("editor-preview-wrap");
    wrap.hidden = !text;
    document.getElementById("editor-preview").textContent = text || "";
    const live = document.getElementById("live-config-preview");
    if (live) live.textContent = text || "Configuration preview will appear here after Check.";
  }

  // ----- loading -----

  async function load(force) {
    if (state.loading) return state.loading;
    if (state.doc && !force) return undefined;
    state.loading = (async () => {
      try {
        if (!state.schema) state.schema = await api("api/schema");
        state.snapshot = await api("api/config");
        state.original = clone(state.snapshot.document) || {};
        state.doc = clone(state.original);
        state.pending = {};
        state.issues = [];
        lists.absDirs = null;
        lists.signatures = {};
        document.getElementById("editor-file").textContent = `${state.snapshot.path} (${state.snapshot.format.toUpperCase()})`;
        showRestart(state.snapshot.pending_restart);
        showPreview("");
        render();
        changed();
      } catch (err) {
        message(document.getElementById("editor-messages"), "error", "Could not load the configuration", [err.message]);
      } finally {
        state.loading = null;
      }
    })();
    return state.loading;
  }

  // ----- rendering -----

  function render() {
    const form = document.getElementById("editor-form");
    const sections = [];
    for (const name of orderOf(state.schema)) {
      const schema = state.schema.properties[name];
      sections.push(section([name], name, schema));
    }
    form.replaceChildren(...sections);
    for (const node of form.querySelectorAll("[data-path]")) {
      node.dataset.configTop = node.dataset.path.split(".")[0].toLowerCase();
    }
    applySearch();
    applyIssues();
  }

  // fieldSearchText covers only the option name and description, so values such as the "true" and
  // "false" choices of every select do not match.
  function fieldSearchText(field) {
    const parts = [field.dataset.path, field.querySelector(".option-name")?.textContent, field.querySelector(".field-help")?.textContent];
    return parts.filter(Boolean).join(" ").toLocaleLowerCase();
  }

  function applySearch() {
    const input = document.getElementById("editor-search-input");
    const count = document.getElementById("editor-search-count");
    if (!input || !count) return;
    const query = input.value.trim().toLocaleLowerCase();
    const category = document.querySelector("[data-config-category].active")?.dataset.configCategory || "all";
    const fields = [...document.querySelectorAll("#editor-form .field[data-path]")];
    const sections = [...document.querySelectorAll("#editor-form details[data-path]")];
    const groups = [...document.querySelectorAll("#editor-form .map, #editor-form .object-list")];
    if (!query) {
      fields.forEach((node) => { node.hidden = false; });
    }
    let matches = 0;
    const matchingPaths = new Set();
    const sectionPaths = new Set(sections.map((node) => node.dataset.path));
    for (const field of fields) {
      const top = field.dataset.path.split(".")[0].toLowerCase();
      const inCategory = category === "all" || top === category || (category === "advanced" && ["database", "downloader", "log", "signatures", "audiobookshelf", "admin"].includes(top));
      const matched = inCategory && (!query || fieldSearchText(field).includes(query));
      field.hidden = !matched;
      if (matched) {
        matches++;
        if (query || category !== "all") openAncestors(field);
        const parts = field.dataset.path.split(".");
        for (let i = 1; i <= parts.length; i++) {
          const candidate = parts.slice(0, i).join(".");
          if (sectionPaths.has(candidate)) matchingPaths.add(candidate);
        }
      }
    }
    for (const section of sections) {
      const path = section.dataset.path;
      const parent = section.parentElement.closest("details[data-path]");
      section.hidden = !matchingPaths.has(path) && !(parent && matchingPaths.has(parent.dataset.path));
    }
    for (const group of groups) {
      group.hidden = !group.querySelector(".field:not([hidden])");
    }
    if (!query && category === "all") {
      fields.forEach((node) => { node.hidden = false; });
      sections.forEach((node) => { node.hidden = false; });
      groups.forEach((node) => { node.hidden = false; });
      count.textContent = "";
      return;
    }
    count.textContent = matches ? `${matches} matching option${matches === 1 ? "" : "s"}` : "No matching options";
  }

  function collapsible(path, summaryChildren, bodyChildren, className) {
    const details = el("details", { class: className || "section", "data-path": path.join(".") }, [el("summary", {}, summaryChildren), el("div", { class: "body" }, bodyChildren)]);
    const key = pathKey(path);
    details.open = state.openPaths.has(key);
    details.addEventListener("toggle", () => {
      if (details.open) state.openPaths.add(key);
      else state.openPaths.delete(key);
    });
    return details;
  }

  function section(path, name, schema) {
    const body = [];
    if (schema.description) body.push(el("p", { class: "muted", text: schema.description }));
    const k = kind(schema);
    if (k === "object") body.push(...objectFields(path, schema));
    else if (k === "map") body.push(mapEditor(path, schema));
    else if (k === "scalarmap") body.push(scalarMapEditor(path, schema));
    else body.push(field(path, name, schema));
    if (readOnly(path)) {
      return collapsible(path, [el("span", { class: "section-name", text: name }), el("span", { class: "badge", text: "read-only" })], [locked(body)]);
    }
    return collapsible(path, [el("span", { class: "section-name", text: name })], body);
  }

  function objectFields(path, schema) {
    return orderOf(schema).map((name) => field(path.concat(name), name, schema.properties[name]));
  }

  // field draws one option. A deployment setting inside an editable section is drawn disabled.
  function field(path, name, schema) {
    const node = fieldNode(path, name, schema);
    return readOnly(path) && !readOnly(path.slice(0, -1)) ? locked([node]) : node;
  }

  function fieldNode(path, name, schema) {
    const k = kind(schema);
    if (k === "object") {
      return collapsible(path, [el("span", { class: "option-name", text: name }), schema.description ? el("span", { class: "muted small", text: " " + schema.description }) : null],
        objectFields(path, schema), "subsection");
    }
    if (k === "objectlist") return objectListEditor(path, name, schema);
    if (k === "map") return collapsible(path, [el("span", { class: "option-name", text: name })], [mapEditor(path, schema)], "subsection");
    if (k === "scalarmap") return collapsible(path, [el("span", { class: "option-name", text: name })], [scalarMapEditor(path, schema)], "subsection");

    const control = isSecret(schema) ? secretControl(path, schema) : valueControl(path, schema, k);
    enhance(path, control);
    return fieldRow(path, name, schema, control);
  }

  // ----- helpers for options that name files and folders -----

  const lists = { absDirs: null, signatures: {} };

  function fetchList(key, url) {
    if (!lists[key]) lists[key] = api(url).catch((err) => ({ error: err.message }));
    return lists[key];
  }

  function fetchSignatures(feedID) {
    if (!lists.signatures[feedID]) {
      lists.signatures[feedID] = api(`api/feeds/${encodeURIComponent(feedID)}/signatures`).catch((err) => ({ error: err.message }));
    }
    return lists.signatures[feedID];
  }

  function attachSuggestions(input, note, promise, values, describe) {
    const listId = "dl-" + Math.random().toString(36).slice(2);
    const datalist = el("datalist", { id: listId });
    input.setAttribute("list", listId);
    input.after(datalist);
    promise.then((result) => {
      if (result.error) {
        note.textContent = result.error.replace(/^\d+ [^:]*: /, "");
        return;
      }
      datalist.replaceChildren(...values(result).map((value) => el("option", { value })));
      note.textContent = describe(result);
    });
  }

  function enhance(path, control) {
    const input = control.querySelector && control.querySelector("input[type=text]");
    if (!input) return;
    const [section, feedID, option, index, leaf] = path;
    if (section !== "feeds") return;

    if (path.length === 4 && option === "audiobookshelf" && index === "directory") {
      const note = el("div", { class: "field-help" });
      control.append(note);
      attachSuggestions(input, note, fetchList("absDirs", "api/audiobookshelf/directories"),
        (r) => r.directories,
        (r) => r.directories.length ? `${r.directories.length} podcast folders under ${r.root}.` : `No folders under ${r.root} yet.`);
      return;
    }

    if (path.length === 5 && option === "signature_rules" && leaf === "file") {
      const note = el("div", { class: "field-help" });
      const picker = el("input", { type: "file", accept: "audio/*,.wav,.mp3,.m4a,.flac,.ogg,.opus,.aac", hidden: "" });
      const upload = button("Upload…", () => picker.click());
      picker.addEventListener("change", async () => {
        const file = picker.files && picker.files[0];
        if (!file) return;
        note.textContent = `Uploading ${file.name}…`;
        let response = await uploadSignature(feedID, file, false);
        if (response.status === 409 && confirm(`${file.name} already exists for ${feedID}. Replace it?`)) {
          response = await uploadSignature(feedID, file, true);
        }
        picker.value = "";
        if (!response.ok) {
          note.textContent = "Upload failed: " + ((response.data && response.data.error) || `HTTP ${response.status}`);
          return;
        }
        delete lists.signatures[feedID];
        setAt(path, response.data.name);
        input.value = response.data.name;
        note.textContent = `Uploaded ${response.data.name}.`;
      });
      control.append(el("div", { class: "add-row" }, [upload, picker]), note);
      attachSuggestions(input, note, fetchSignatures(feedID),
        (r) => r.files.map((f) => f.name),
        (r) => r.files.length ? `${r.files.length} signature files in ${r.directory}.` : `No signature files yet; upload one or place files in ${r.directory}.`);
    }
  }

  async function uploadSignature(feedID, file, replace) {
    const form = new FormData();
    form.append("file", file, file.name);
    if (replace) form.append("replace", "true");
    const response = await fetch(`api/feeds/${encodeURIComponent(feedID)}/signatures`, {
      method: "POST",
      credentials: "same-origin",
      headers: { Accept: "application/json", "X-Podsync-Admin": "1" },
      body: form,
    });
    let data = null;
    try {
      data = await response.json();
    } catch (err) {
      data = null;
    }
    return { ok: response.ok, status: response.status, data };
  }

  // fieldRow lays out a label, control and help. Options set by an environment variable are shown
  // but disabled: a disabled fieldset also disables controls a secret editor creates later.
  function fieldRow(path, name, schema, control) {
    const override = envOverride(path);
    const controlID = control.id || control.querySelector("input, select, textarea, button[role=switch]")?.id;
    const label = el("div", { class: "field-label" }, [el("span", { class: "option-name", text: name })]);
    const controlWrap = el("div", { class: "field-control" });
    if (override) {
      label.append(el("span", { class: "badge env", text: "set by " + override.variable }));
      controlWrap.append(el("fieldset", { class: "plain", disabled: "" }, [control]));
      controlWrap.append(el("div", { class: "muted small", text: `The environment variable wins over this file; changes here take effect only after ${override.variable} is removed.` }));
    } else {
      controlWrap.append(control);
    }
    const input = control.querySelector("input, select, textarea, button[role=switch]") || control;
    if (controlID) {
      label.id = "label-" + controlID;
      label.addEventListener("click", () => input.focus());
    }
    if (controlID) input.setAttribute("aria-labelledby", label.id);
    const guidance = schema.description || contextualHelp(path);
    if (guidance) {
      const help = el("div", { class: "field-help", text: guidance });
      if (controlID) {
        input.setAttribute("aria-describedby", [input.getAttribute("aria-describedby"), help.id || (help.id = "help-" + Math.random().toString(36).slice(2))].filter(Boolean).join(" "));
      }
      controlWrap.append(help);
    }
    return el("div", { class: "field", "data-path": path.join(".") }, [label, controlWrap]);
  }

  function contextualHelp(path) {
    if (path.join(".") === "storage.type") return "Choose local disk or S3. S3 needs endpoint_url, region, and bucket, and a public server hostname.";
    if (path.join(".") === "audiobookshelf.enabled") return "Enable the integration globally; individual feeds must also opt in.";
    if (path.join(".").endsWith(".audiobookshelf.enabled")) return "Requires audiobookshelf.enabled in the global section.";
    if (path.join(".").endsWith(".custom_format.youtube_dl_format")) return "Used when this feed's format is custom; also set custom_format.extension.";
    if (path.join(".").endsWith(".custom_format.extension")) return "Required with youtube_dl_format when format is custom.";
    return "";
  }

  // switchControl edits a boolean as a toggle. An unset option shows as off with a "Default" tag and
  // a Reset button appears once a value is stored, so "unset" stays reachable.
  function switchControl(path, id, value) {
    const toggle = el("button", { id, type: "button", class: "switch", role: "switch" });
    toggle.setAttribute("aria-label", path.join("."));
    const state = el("span", { class: "switch-state" });
    const reset = el("button", { type: "button", class: "link-button", text: "Reset to default" });
    let current = value;
    function paint() {
      toggle.setAttribute("aria-checked", String(current === true));
      state.textContent = current === undefined ? "Default" : current ? "On" : "Off";
      reset.hidden = current === undefined;
    }
    toggle.addEventListener("click", () => {
      current = current !== true;
      setAt(path, current);
      paint();
    });
    reset.addEventListener("click", () => {
      current = undefined;
      deleteAt(path);
      paint();
    });
    paint();
    return el("div", { class: "switch-row" }, [toggle, state, reset]);
  }

  function valueControl(path, schema, k) {
    const value = getAt(path);
    const id = "f-" + Math.random().toString(36).slice(2);

    if (k === "boolean") return switchControl(path, id, value);

    if (k === "enum") {
      const options = schema.enum;
      const select = el("select", { id }, [el("option", { value: "", text: "(not set)" }), ...options.map((o) => el("option", { value: o, text: o }))]);
      select.setAttribute("aria-label", path.join("."));
      select.value = value === undefined ? "" : String(value);
      if (value !== undefined && select.value !== String(value)) {
        select.append(el("option", { value: String(value), text: String(value) + " (current)" }));
        select.value = String(value);
      }
      select.addEventListener("change", () => {
        if (select.value === "") deleteAt(path);
        else setAt(path, select.value);
      });
      return select;
    }

    if (k === "list" || k === "flex") {
      const lines = value === undefined ? "" : Array.isArray(value) ? value.join("\n") : String(value);
      const area = el("textarea", { id, rows: String(Math.min(8, Math.max(2, lines.split("\n").length + 1))), placeholder: "One value per line" });
      area.setAttribute("aria-label", path.join("."));
      area.value = lines;
      area.addEventListener("change", () => {
        const items = area.value.split("\n").map((s) => s.trim()).filter(Boolean);
        if (items.length === 0) deleteAt(path);
        else if (k === "flex" && items.length === 1) setAt(path, items[0]);
        else setAt(path, items);
      });
      return area;
    }

    const input = el("input", { id, type: "text", autocomplete: "off", spellcheck: "false" });
    input.setAttribute("aria-label", path.join("."));
    if (k === "integer" || k === "number") input.setAttribute("inputmode", k === "integer" ? "numeric" : "decimal");
    if (k === "duration") input.placeholder = "e.g. 30m, 6h, 2h45m";
    if (path.join(".") === "cleanup.keep_last") input.placeholder = "0 disables cleanup";
    if (path.join(".") === "storage.type") input.placeholder = "local or s3";
    input.value = value === undefined ? "" : String(value);
    const error = el("div", { class: "field-error", hidden: "" });
    input.addEventListener("change", () => {
      const raw = input.value.trim();
      error.hidden = true;
      input.removeAttribute("aria-invalid");
      if (raw === "") return deleteAt(path);
      if (k === "integer" || k === "number") {
        const number = Number(raw);
        if (!Number.isFinite(number) || (k === "integer" && !Number.isInteger(number))) {
          error.textContent = k === "integer" ? "Enter a whole number." : "Enter a number.";
          error.hidden = false;
          input.setAttribute("aria-invalid", "true");
          error.id = error.id || id + "-error";
          input.setAttribute("aria-describedby", [input.getAttribute("aria-describedby"), error.id].filter(Boolean).join(" "));
          return undefined;
        }
        return setAt(path, number);
      }
      return setAt(path, raw);
    });
    const parts = [input, error];
    if (pathKey(path) === pathKey(["providers", "rumble", "cookies_file"]) && typeof uploadRumbleCookies === "function") {
      parts.push(cookiesUpload(path, input));
    }
    return el("div", {}, parts);
  }

  // cookiesUpload adds an upload button to the Rumble cookies_file option. The file is stored and
  // validated at once; the option is set in the editor like any other edit and applies on Save.
  function cookiesUpload(path, input) {
    const picker = el("input", { type: "file", accept: ".txt,text/plain", hidden: "" });
    const button = el("button", { class: "button small-button", type: "button", text: "Upload cookies.txt…" });
    const note = el("div", { class: "field-help" });
    button.addEventListener("click", () => picker.click());
    picker.addEventListener("change", async () => {
      const file = picker.files[0];
      picker.value = "";
      if (!file) return;
      button.disabled = true;
      note.className = "field-help";
      note.textContent = `Uploading ${file.name}…`;
      const uploaded = await uploadRumbleCookies(file);
      button.disabled = false;
      if (!uploaded.ok) {
        note.className = "field-error";
        note.textContent = (uploaded.data && uploaded.data.error) || `Upload failed (HTTP ${uploaded.status}).`;
        return;
      }
      input.value = uploaded.data.path;
      setAt(path, uploaded.data.path);
      note.textContent = `Stored privately: ${describeCookies(uploaded.data)}. Save to use it.`;
    });
    return el("div", { class: "cookies-upload" }, [button, picker, note]);
  }

  function isPasswordHash(path) {
    return pathKey(path) === pathKey(["admin", "password_hash"]);
  }

  function secretControl(path, schema) {
    const wrap = el("div", { class: "secret" });
    const draw = () => {
      const value = getAt(path);
      const originalValue = (function () {
        let node = state.original;
        for (const segment of path) node = node && typeof node === "object" ? node[docKey(node, segment)] : undefined;
        return node;
      })();
      const status = value === undefined ? "Not set" : value === PLACEHOLDER ? "Set (hidden)" : "Changed; saved with the configuration";
      const buttons = [];
      buttons.push(button(value === undefined ? "Set" : "Replace", () => edit()));
      if (value !== undefined) buttons.push(button("Remove", () => { deleteAt(path); draw(); }));
      if (value !== originalValue && originalValue !== undefined) buttons.push(button("Undo", () => { setAt(path, clone(originalValue)); draw(); }));
      wrap.replaceChildren(el("span", { class: value === undefined ? "muted" : "secret-set", text: status }), ...buttons);
    };
    const edit = () => {
      if (isPasswordHash(path)) return editPassword();
      const multi = kind(schema) === "flex";
      const input = multi
        ? el("textarea", { rows: "3", placeholder: "One key per line; several keys are rotated", autocomplete: "off", spellcheck: "false" })
        : el("input", { type: "password", autocomplete: "new-password" });
      wrap.replaceChildren(input, button("Apply", () => {
        const items = input.value.split("\n").map((s) => s.trim()).filter(Boolean);
        if (items.length === 0) return;
        setAt(path, multi && items.length > 1 ? items : items[0]);
        draw();
      }), button("Cancel", draw));
      input.focus();
      return undefined;
    };
    const editPassword = () => {
      const first = el("input", { type: "password", autocomplete: "new-password", placeholder: "New password (12+ characters)" });
      const second = el("input", { type: "password", autocomplete: "new-password", placeholder: "Repeat password" });
      const error = el("div", { class: "field-error", hidden: "" });
      wrap.replaceChildren(first, second, button("Set password", async () => {
        error.hidden = true;
        if (first.value !== second.value) {
          error.textContent = "The passwords do not match.";
          error.hidden = false;
          return;
        }
        const response = await apiSend("POST", "api/password-hash", { password: first.value });
        if (!response.ok) {
          error.textContent = (response.data && response.data.error) || "Could not set the password.";
          error.hidden = false;
          return;
        }
        setAt(path, response.data.hash);
        draw();
      }), button("Cancel", draw), error);
      first.focus();
    };
    draw();
    return wrap;
  }

  function button(text, onClick, className) {
    const node = el("button", { class: "button small-button" + (className ? " " + className : ""), type: "button", text });
    node.addEventListener("click", onClick);
    return node;
  }

  function mapEditor(path, schema) {
    const entrySchema = schema.additionalProperties;
    const values = getAt(path) || {};
    const container = el("div", { class: "map" });
    const keys = Object.keys(values).sort((a, b) => a.localeCompare(b));
    if (keys.length === 0) container.append(el("p", { class: "muted", text: "None yet." }));

    for (const key of keys) {
      const entryPath = path.concat(key);
      const entry = values[key] || {};
      const url = entry[docKey(entry, "url")];
      // A saved feed is deleted only in Sunset Desk (retire, back up, typed feed ID); the server
      // refuses to save a document that removes or renames one.
      const savedFeed = path.length === 1 && path[0] === "feeds" && Object.prototype.hasOwnProperty.call((state.original || {}).feeds || {}, key);
      const renameInput = el("input", { type: "text", value: key, "aria-label": "Rename " + key, class: "rename" });
      const actions = savedFeed ? el("div", { class: "entry-actions" }, [
        el("span", { class: "muted small", text: "To delete this feed, retire it in Sunset Desk and delete it there." }),
      ]) : el("div", { class: "entry-actions" }, [
        renameInput,
        button("Rename", () => {
          const next = renameInput.value.trim();
          if (next === key) return;
          if (!FEED_ID.test(next)) return alert("IDs may only contain letters, digits, '-' and '_'.");
          if (Object.keys(values).some((k) => k.toLowerCase() === next.toLowerCase())) return alert(`"${next}" already exists.`);
          const moved = values[key];
          delete values[key];
          values[next] = moved;
          state.openPaths.add(pathKey(path.concat(next)));
          changed();
          render();
          return undefined;
        }),
        button("Remove", () => {
          if (!confirm(`Remove "${key}"?`)) return;
          deleteAt(entryPath);
          render();
        }, "danger"),
      ]);
      container.append(collapsible(entryPath,
        [el("span", { class: "entry-name", text: key }), url ? el("span", { class: "muted small", text: "  " + url }) : null],
        [actions, ...objectFields(entryPath, entrySchema)], "entry"));
    }

    const idInput = el("input", { type: "text", placeholder: path[path.length - 1] === "feeds" ? "new feed ID, e.g. my_show" : "new ID", class: "rename" });
    container.append(el("div", { class: "add-row" }, [idInput, button(path[path.length - 1] === "feeds" ? "Add feed" : "Add", () => {
      const id = idInput.value.trim();
      if (!FEED_ID.test(id)) return alert("IDs may only contain letters, digits, '-' and '_'.");
      if (Object.keys(values).some((k) => k.toLowerCase() === id.toLowerCase())) return alert(`"${id}" already exists.`);
      state.openPaths.add(pathKey(path));
      state.openPaths.add(pathKey(path.concat(id)));
      setAt(path.concat(id), {});
      render();
      return undefined;
    })]));
    return container;
  }

  function scalarMapEditor(path, schema) {
    const entrySchema = schema.additionalProperties || { type: "string" };
    const values = getAt(path) || {};
    const mapKey = pathKey(path);
    // Pending entries disappear once they have a value in the document.
    const pending = (state.pending[mapKey] || []).filter((name) => !Object.keys(values).some((k) => k.toLowerCase() === name));
    state.pending[mapKey] = pending;
    const keys = Object.keys(values).concat(pending).sort();

    const container = el("div", { class: "map" });
    if (keys.length === 0) container.append(el("p", { class: "muted", text: "None yet." }));
    for (const key of keys) {
      const entryPath = path.concat(key);
      const control = isSecret(entrySchema) ? secretControl(entryPath, entrySchema) : valueControl(entryPath, entrySchema, kind(entrySchema));
      const row = fieldRow(entryPath, key, { description: "" }, el("div", {}, [control, button("Remove " + key, () => {
        state.pending[mapKey] = (state.pending[mapKey] || []).filter((name) => name !== key);
        deleteAt(entryPath);
        render();
      }, "danger")]));
      container.append(row);
    }

    const suggestions = PROVIDERS.filter((p) => !keys.includes(p));
    const listId = "list-" + mapKey.replace(/[^a-z0-9]/g, "-");
    const nameInput = el("input", { type: "text", placeholder: suggestions.length ? "e.g. " + suggestions[0] : "name", class: "rename", list: listId });
    const datalist = el("datalist", { id: listId }, suggestions.map((p) => el("option", { value: p })));
    container.append(el("div", { class: "add-row" }, [nameInput, datalist, button("Add", () => {
      const name = nameInput.value.trim().toLowerCase();
      if (!FEED_ID.test(name)) return alert("Use a name such as youtube or vimeo.");
      if (keys.includes(name)) return alert(`"${name}" already exists.`);
      state.openPaths.add(mapKey);
      state.pending[mapKey] = (state.pending[mapKey] || []).concat(name);
      render();
      return undefined;
    })]));
    return container;
  }

  function objectListEditor(path, name, schema) {
    const items = getAt(path) || [];
    const list = el("div", { class: "object-list" });
    items.forEach((item, index) => {
      const itemPath = path.concat(index);
      const move = (delta) => {
        const target = index + delta;
        if (target < 0 || target >= items.length) return;
        const copy = items.slice();
        [copy[index], copy[target]] = [copy[target], copy[index]];
        setAt(path, copy);
        render();
      };
      list.append(el("fieldset", { class: "list-item" }, [
        el("legend", {}, [el("span", { text: `${name} #${index + 1}` })]),
        el("div", { class: "entry-actions" }, [
          button("Move up", () => move(-1)),
          button("Move down", () => move(1)),
          button("Remove", () => {
            deleteAt(itemPath);
            if ((getAt(path) || []).length === 0) deleteAt(path);
            render();
          }, "danger"),
        ]),
        ...objectFields(itemPath, schema.items),
      ]));
    });
    list.append(el("div", { class: "add-row" }, [button("Add " + name.replace(/s$/, "").replace(/_/g, " "), () => {
      const next = (getAt(path) || []).slice();
      next.push({});
      state.openPaths.add(pathKey(path));
      setAt(path, next);
      render();
    })]));
    return collapsible(path, [el("span", { class: "option-name", text: name }), el("span", { class: "muted small", text: ` ${items.length} item${items.length === 1 ? "" : "s"}` })],
      [schema.description ? el("div", { class: "field-help", text: schema.description }) : null, list], "subsection");
  }

  // ----- actions -----

  async function validate() {
    const container = document.getElementById("editor-messages");
    const response = await apiSend("POST", "api/config/validate", { document: state.doc });
    if (!response.ok) {
      message(container, "error", "Check failed", [(response.data && response.data.error) || `HTTP ${response.status}`]);
      return;
    }
    const result = response.data;
    showPreview(result.preview);
    if (result.valid) {
      setIssues([]);
      const notes = (result.restart_required || []).map((s) => `Changes to [${s}] need a restart.`);
      message(container, "ok", "The configuration is valid.", notes);
    } else {
      setIssues(result.errors);
      message(container, "error", "The configuration has problems:", result.errors || []);
    }
  }

  async function save() {
    const container = document.getElementById("editor-messages");
    const saveButton = document.getElementById("editor-save");
    saveButton.disabled = true;
    try {
      const response = await apiSend("PUT", "api/config", { document: state.doc, version: state.snapshot.version });
      if (response.ok) {
        const result = response.data;
        const notes = [];
        if (result.backup) notes.push(`Previous version kept as ${result.backup}.`);
        if (result.feeds_added && result.feeds_added.length) notes.push(`Feeds added: ${result.feeds_added.join(", ")}.`);
        if (result.feeds_updated && result.feeds_updated.length) notes.push(`Feeds updated: ${result.feeds_updated.join(", ")}.`);
        if (result.feeds_removed && result.feeds_removed.length) notes.push(`Feeds removed: ${result.feeds_removed.join(", ")}.`);
        if (result.reload_error) notes.push(`Saved, but applying it reported: ${result.reload_error}`);
        setIssues([]);
        await load(true);
        message(container, result.reload_error ? "warn" : "ok", "Saved and applied.", notes);
        if (typeof loadStatus === "function") loadStatus();
        return;
      }
      if (response.status === 409) {
        const reload = button("Load the current file (discards your changes)", async () => {
          await load(true);
          message(container, "ok", "Loaded the current file.", []);
        });
        message(container, "error", "The configuration file changed since you opened it (a hand edit or another admin). Nothing was saved.", [], reload);
        return;
      }
      const errors = (response.data && response.data.validation && response.data.validation.errors) || [(response.data && response.data.error) || `HTTP ${response.status}`];
      if (response.data && response.data.validation) showPreview(response.data.validation.preview);
      setIssues(errors.filter((e) => typeof e !== "string"));
      message(container, "error", "Nothing was saved. Fix these problems:", errors);
    } finally {
      changed();
    }
  }

  function discard() {
    if (!confirm("Discard all unsaved changes?")) return;
    state.doc = clone(state.original);
    state.pending = {};
    state.issues = [];
    clearMessages();
    showPreview("");
    render();
    changed();
  }

  // ----- history -----

  async function showHistory() {
    const container = document.getElementById("history-messages");
    const body = document.getElementById("history").tBodies[0];
    try {
      const backups = await api("api/config/backups");
      if (backups.length === 0) {
        body.replaceChildren(el("tr", {}, [el("td", { colspan: "2", class: "muted", text: "No saved versions yet. Each save that rewrites the configuration file keeps the previous file here." })]));
        return;
      }
      body.replaceChildren(...backups.map((backup) => el("tr", {}, [
        el("td", {}, [
          el("div", { text: exact(backup.created_at) + " (" + relative(backup.created_at) + ")" }),
          el("div", { class: "muted small", text: backup.name }),
        ]),
        el("td", { text: formatBytes(backup.size) }),
      ])));
    } catch (err) {
      message(container, "error", "Could not list saved versions", [err.message]);
    }
  }

  // ----- wiring -----

  document.addEventListener("DOMContentLoaded", () => {
    document.getElementById("editor-validate").addEventListener("click", validate);
    document.getElementById("editor-save").addEventListener("click", save);
    document.getElementById("editor-discard").addEventListener("click", discard);
    document.getElementById("editor-search-input").addEventListener("input", applySearch);
    for (const button of document.querySelectorAll("[data-config-category]")) {
      button.addEventListener("click", () => {
        for (const item of document.querySelectorAll("[data-config-category]")) item.classList.toggle("active", item === button);
        const category = button.dataset.configCategory;
        for (const tab of document.querySelectorAll(".tab[data-nav]")) {
          if (tab.dataset.configNav) tab.setAttribute("aria-selected", String(tab.dataset.configNav === category));
          else if (tab.dataset.nav === "settings-root") tab.setAttribute("aria-selected", String(category === "all"));
        }
        applySearch();
      });
    }
  });
  window.addEventListener("beforeunload", (event) => {
    if (dirty()) {
      event.preventDefault();
      event.returnValue = "";
    }
  });

  // importFile reads a configuration file, has the server parse it (secrets in the file are kept) and
  // loads it into the editor as unsaved changes to be checked and saved like any other edit.
  async function importFile(file) {
    const container = document.getElementById("editor-messages");
    if (!file) return;
    if (file.size > 1 << 20) {
      message(container, "error", "Could not import the file", ["The file is larger than 1 MB."]);
      return;
    }
    await load(false);
    if (dirty() && !confirm("Importing replaces your unsaved changes. Continue?")) return;
    const response = await apiSend("POST", "api/config/import", { content: await file.text() });
    if (!response.ok) {
      message(container, "error", "Could not import the file", [(response.data && response.data.error) || `HTTP ${response.status}`]);
      return;
    }
    state.doc = response.data.document || {};
    state.pending = {};
    state.issues = [];
    clearMessages();
    showPreview("");
    render();
    changed();
    const notes = [
      "Review the changes, then use Check and Save. Nothing has been written yet.",
      "Feeds and settings in the file were added or updated. Feeds the file does not have were kept, and deployment settings were left as they are.",
    ];
    if (response.data.secrets_ignored) notes.push(`${response.data.secrets_ignored} redacted secret(s) in the file had no existing value to keep; enter them in the editor.`);
    message(container, "ok", `Imported ${file.name}`, notes);
  }

  // focusFeed opens the Feeds section of the editor on one feed's settings.
  async function focusFeed(id) {
    await load(false);
    const all = document.querySelector('[data-config-category="all"]');
    if (all && !all.classList.contains("active")) all.click();
    const search = document.getElementById("editor-search-input");
    if (search.value) { search.value = ""; applySearch(); }
    const target = [...document.querySelectorAll("#editor-form details[data-path]")].find((node) => node.dataset.path === "feeds." + id);
    if (!target) return;
    openAncestors(target);
    target.scrollIntoView({ block: "start", behavior: "smooth" });
  }

  window.PodsyncEditor = {
    // isDirty reports unsaved edits; invalidate drops the loaded copy after the file was changed elsewhere.
    isDirty: () => Boolean(dirty()),
    invalidate: () => { state.doc = null; },
    importFile,
    focusFeed,
    show: () => load(false),
    showHistory,
  };
})();
