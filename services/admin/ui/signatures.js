"use strict";

// Signatures tab: verify that a signature clip appears in a show's episodes, apply it to individual
// episodes (re-downloaded and trimmed), and save it as a rule so future downloads are trimmed.
// Built with DOM APIs and textContent only, like app.js, whose el/api/apiSend helpers it uses.
window.PodsyncSignatures = (() => {
  const POLL_MS = 2000;
  const ACTIONS = [
    ["remove_segment", "Remove the clip itself (e.g. an ad stinger)"],
    ["cut_before", "Remove everything before the clip ends (e.g. an intro)"],
    ["cut_after", "Remove everything after the clip starts (e.g. an outro)"],
  ];
  // refreshedApplies records finished apply jobs whose new episode length is already shown.
  const state = { editable: false, feedID: "", jobID: "", pollTimer: null, episodes: [], refreshedApplies: new Set() };

  const $ = (id) => document.getElementById(id);

  function clock(seconds) {
    if (seconds == null || Number.isNaN(seconds)) return "";
    const total = Math.max(0, Math.round(seconds));
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const s = String(total % 60).padStart(2, "0");
    return h ? `${h}:${String(m).padStart(2, "0")}:${s}` : `${m}:${s}`;
  }

  function notice(container, tone, text, items) {
    container.replaceChildren(...[
      el("div", { class: `notice ${tone}` }, [
        el("div", { text }),
        items && items.length ? el("ul", {}, items.map((item) => el("li", { text: item }))) : null,
      ].filter(Boolean)),
    ]);
  }

  function errorText(response) {
    return (response.data && response.data.error) || `HTTP ${response.status}`;
  }

  // ----- Rule form -----

  function numberValue(id) {
    const raw = $(id).value.trim();
    return raw === "" ? 0 : Number(raw);
  }

  // currentRule reads the form. Optional fields left blank are omitted, so a saved rule stays tidy
  // and Podsync's defaults apply.
  function currentRule() {
    const rule = { file: $("sig-file").value, action: $("sig-action").value };
    const pre = numberValue("sig-pre");
    const post = numberValue("sig-post");
    const maxMatches = Math.trunc(numberValue("sig-max-matches"));
    const minScore = numberValue("sig-min-score");
    const minPeakRatio = numberValue("sig-min-peak-ratio");
    if (pre) rule.pre = pre;
    if (post) rule.post = post;
    if (maxMatches > 1) rule.max_matches = maxMatches;
    if (minScore) rule.min_score = minScore;
    if (minPeakRatio) rule.min_peak_ratio = minPeakRatio;
    return rule;
  }

  function loadRuleIntoForm(rule) {
    $("sig-file").value = rule.file || "";
    $("sig-action").value = rule.action || "remove_segment";
    $("sig-pre").value = rule.pre || "";
    $("sig-post").value = rule.post || "";
    $("sig-max-matches").value = rule.max_matches > 1 ? rule.max_matches : "";
    $("sig-min-score").value = rule.min_score || "";
    $("sig-min-peak-ratio").value = rule.min_peak_ratio || "";
  }

  function describeRule(rule) {
    const parts = [rule.file, rule.action];
    if (rule.pre) parts.push(`pre ${rule.pre}s`);
    if (rule.post) parts.push(`post ${rule.post}s`);
    if (rule.max_matches > 1) parts.push(`${rule.max_matches} matches`);
    return parts.join(" · ");
  }

  async function loadClips() {
    const select = $("sig-file");
    const help = $("sig-file-help");
    select.replaceChildren(el("option", { value: "", text: "Loading…" }));
    try {
      const listing = await api(`api/feeds/${encodeURIComponent(state.feedID)}/signatures`);
      select.replaceChildren(...listing.files.map((file) => el("option", { value: file.name, text: file.name })));
      if (!listing.files.length) select.replaceChildren(el("option", { value: "", text: "No clips yet: upload one" }));
      help.textContent = `Clips are stored in ${listing.directory}.`;
    } catch (err) {
      select.replaceChildren(el("option", { value: "", text: "Clips unavailable" }));
      help.textContent = err.message;
    }
  }

  async function uploadClip(file, replace) {
    const form = new FormData();
    form.append("file", file, file.name);
    if (replace) form.append("replace", "true");
    const response = await fetch(`api/feeds/${encodeURIComponent(state.feedID)}/signatures`, {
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

  async function onUpload(event) {
    const file = event.target.files[0];
    event.target.value = "";
    if (!file) return;
    const box = $("sig-rule-message");
    let response = await uploadClip(file, false);
    if (response.status === 409 && /already exists/.test(errorText(response))) {
      if (!window.confirm(`A clip named "${file.name}" already exists. Replace it?`)) return;
      response = await uploadClip(file, true);
    }
    if (!response.ok) {
      notice(box, "error", "Upload failed: " + errorText(response));
      return;
    }
    await loadClips();
    $("sig-file").value = response.data.name;
    notice(box, "ok", `Uploaded ${response.data.name}.`);
  }

  // ----- Show rules (needs the configuration editor) -----

  async function loadShowRules() {
    const list = $("sig-show-rules");
    list.replaceChildren();
    $("sig-add-rule").hidden = !state.editable;
    if (!state.editable) return;
    try {
      const snapshot = await api("api/config");
      const feedDoc = ((snapshot.document || {}).feeds || {})[state.feedID] || {};
      const rules = feedDoc.signature_rules || [];
      if (!rules.length) {
        list.append(el("p", { class: "muted small", text: "This show has no signature rules yet, so new downloads are not trimmed." }));
        return;
      }
      list.append(el("p", { class: "muted small", text: "This show's rules (applied to every new download):" }));
      for (const rule of rules) {
        const use = el("button", { class: "button small-button", type: "button", text: "Use" });
        use.addEventListener("click", () => loadRuleIntoForm(rule));
        list.append(el("div", { class: "sig-rule-row" }, [el("code", { text: describeRule(rule) }), use]));
      }
    } catch (err) {
      list.append(el("p", { class: "muted small", text: "Could not load this show's rules: " + err.message }));
    }
  }

  function sameRule(a, b) {
    const keys = ["file", "action", "pre", "post", "max_matches", "min_score", "min_peak_ratio"];
    return keys.every((key) => (a[key] || 0) === (b[key] || 0));
  }

  async function addRule() {
    const box = $("sig-rule-message");
    const rule = currentRule();
    if (!rule.file) {
      notice(box, "error", "Choose or upload a clip first.");
      return;
    }
    let snapshot;
    try {
      snapshot = await api("api/config");
    } catch (err) {
      notice(box, "error", "Could not load the configuration: " + err.message);
      return;
    }
    const doc = snapshot.document;
    const feedDoc = doc.feeds && doc.feeds[state.feedID];
    if (!feedDoc) {
      notice(box, "error", "This show is not in the configuration file (it may come from an environment override).");
      return;
    }
    feedDoc.signature_rules = feedDoc.signature_rules || [];
    if (feedDoc.signature_rules.some((existing) => sameRule(existing, rule))) {
      notice(box, "ok", "This show already has that rule.");
      return;
    }
    feedDoc.signature_rules.push(rule);
    const response = await apiSend("PUT", "api/config", { document: doc, version: snapshot.version });
    if (!response.ok) {
      const issues = (response.data && response.data.validation && response.data.validation.errors) || [];
      notice(box, "error", "Could not save the rule: " + errorText(response),
        issues.map((issue) => (issue.path && issue.path.length ? issue.path.join(".") + ": " : "") + issue.message));
      return;
    }
    notice(box, "ok", "Rule saved. New downloads of this show are trimmed with it from now on.");
    loadShowRules();
  }

  // ----- Jobs -----

  async function startJob(kind, episode) {
    const box = $("sig-rule-message");
    const rule = currentRule();
    if (!rule.file) {
      notice(box, "error", "Choose or upload a clip first.");
      return;
    }
    if (kind === "apply" && !window.confirm(
      `Re-download "${episode.title}" from its source and trim it with this show's rules plus this clip?\n\n` +
      "The published episode is replaced. Podcast clients that already downloaded it keep their copy.")) {
      return;
    }
    const body = { kind, rule };
    if (episode) body.episode_id = episode.id;
    const response = await apiSend("POST", `api/feeds/${encodeURIComponent(state.feedID)}/signature-jobs`, body);
    if (!response.ok) {
      notice(box, "error", "Could not start: " + errorText(response));
      return;
    }
    box.replaceChildren();
    state.jobID = response.data.id;
    await loadJobs();
  }

  function stopPolling() {
    if (state.pollTimer) clearTimeout(state.pollTimer);
    state.pollTimer = null;
  }

  async function loadJobs() {
    stopPolling();
    const feedID = state.feedID;
    let jobs = [];
    try {
      jobs = (await api(`api/feeds/${encodeURIComponent(feedID)}/signature-jobs`)).jobs || [];
    } catch (err) {
      $("sig-jobs").replaceChildren(el("div", { class: "notice error", text: "Could not load jobs: " + err.message }));
      return;
    }
    if (feedID !== state.feedID) return;
    if (!state.jobID && jobs.length) state.jobID = jobs[0].id;
    renderJobs(jobs);
    const applied = jobs.filter((job) => job.kind === "apply" && job.state === "done" && !state.refreshedApplies.has(job.id));
    if (applied.length) {
      for (const job of applied) state.refreshedApplies.add(job.id);
      loadEpisodes();
    }
    if (jobs.some((job) => job.state === "queued" || job.state === "running")) {
      state.pollTimer = setTimeout(loadJobs, POLL_MS);
    }
  }

  const KIND_LABEL = { check: "Check", scan: "Scan", apply: "Apply" };
  const STATE_TONE = { queued: "", running: "warn", done: "ok", failed: "bad", canceled: "" };

  function jobTitle(job) {
    const results = job.results || [];
    const target = job.kind === "scan" ? "all downloaded episodes" : (results[0] && results[0].title) || job.episode_id;
    return `${KIND_LABEL[job.kind] || job.kind}: ${job.rule.file} in ${target}`;
  }

  function renderJobs(jobs) {
    const container = $("sig-jobs");
    if (!jobs.length) {
      container.replaceChildren(el("p", { class: "muted", text: "No checks yet. Check an episode, or scan the whole show, to see where the clip appears." }));
      return;
    }
    const selected = jobs.find((job) => job.id === state.jobID) || jobs[0];
    const history = el("div", { class: "chips sig-history" }, jobs.slice(0, 8).map((job) => {
      const chip = el("button", {
        class: `chip ${STATE_TONE[job.state] || ""} ${job.id === selected.id ? "selected" : ""}`.trim(),
        type: "button", text: `${KIND_LABEL[job.kind] || job.kind} · ${job.state}`, title: jobTitle(job),
      });
      chip.addEventListener("click", () => { state.jobID = job.id; renderJobs(jobs); });
      return chip;
    }));
    container.replaceChildren(history, renderJob(selected));
  }

  function renderJob(job) {
    const head = el("div", { class: "sig-job-head" }, [
      el("div", { class: "feed-title", text: jobTitle(job) }),
      el("div", { class: "muted small", text: `${job.state}${job.total ? ` · ${job.completed} of ${job.total}` : ""} · started ${relative(job.created_at)}` }),
    ]);
    if (job.state === "queued" || job.state === "running") {
      const cancel = el("button", { class: "button small-button", type: "button", text: "Cancel" });
      cancel.addEventListener("click", async () => {
        await apiSend("POST", `api/signature-jobs/${encodeURIComponent(job.id)}/cancel`);
        loadJobs();
      });
      head.append(cancel);
      if (job.total) head.append(el("progress", { max: String(job.total), value: String(job.completed) }));
    }
    const node = el("div", { class: "sig-job" }, [head]);
    if (job.error) node.append(el("div", { class: "notice error", text: job.error }));
    if ((job.results || []).length) node.append(resultsTable(job));
    return node;
  }

  function resultsTable(job) {
    const rows = job.results.map((result) => {
      let found;
      if (result.error) {
        found = el("span", { class: "error-text", text: result.error });
      } else if (job.kind === "apply") {
        found = el("span", { class: "state ok", text: result.applied ? `Applied: removed ${clock(result.remove_seconds)}` : "Not applied" });
      } else if (!result.matches.length) {
        found = el("span", { class: "state idle", text: "Not found" });
      } else {
        found = el("div", {}, result.matches.map((match) => el("div", {
          text: `${clock(match.start)}–${clock(match.end)} · ${Math.round(match.confidence * 100)}% confidence`,
        })));
      }
      const warnings = (result.warnings || []).map((warning) => el("div", { class: "warn-text small", text: warning }));
      const actions = el("td", {});
      if (job.kind !== "apply" && result.matches.length && !result.error) {
        const episode = state.episodes.find((e) => e.id === result.episode_id) || { id: result.episode_id, title: result.title };
        const apply = el("button", { class: "button small-button", type: "button", text: "Apply…", title: "Re-download this episode and trim it" });
        apply.addEventListener("click", () => startJob("apply", episode));
        actions.append(apply);
      }
      return el("tr", {}, [
        el("td", {}, [el("div", { text: result.title || result.episode_id }), el("div", { class: "muted small", text: clock(result.duration) })]),
        el("td", {}, [found, ...warnings]),
        el("td", { text: job.kind !== "apply" && result.remove_seconds ? clock(result.remove_seconds) : "" }),
        actions,
      ]);
    });
    return el("div", { class: "table-wrap" }, [el("table", { class: "feeds" }, [
      el("thead", {}, [el("tr", {}, [el("th", { text: "Episode" }), el("th", { text: job.kind === "apply" ? "Result" : "Found at" }), el("th", { text: job.kind === "apply" ? "" : "Would remove" }), el("th")])]),
      el("tbody", {}, rows),
    ])]);
  }

  // ----- Episodes -----

  async function loadEpisodes() {
    const body = $("sig-episodes").tBodies[0];
    body.replaceChildren(el("tr", {}, [el("td", { colspan: "4", class: "muted", text: "Loading…" })]));
    try {
      state.episodes = (await api(`api/feeds/${encodeURIComponent(state.feedID)}/episodes`)).episodes || [];
    } catch (err) {
      body.replaceChildren(el("tr", {}, [el("td", { colspan: "4", class: "error-text", text: err.message })]));
      return;
    }
    const downloaded = state.episodes.filter((episode) => episode.downloaded);
    if (!downloaded.length) {
      body.replaceChildren(el("tr", {}, [el("td", { colspan: "4", class: "muted", text: "No downloaded episodes yet." })]));
      return;
    }
    body.replaceChildren(...downloaded.map((episode) => {
      const check = el("button", { class: "button small-button", type: "button", text: "Check", title: "Find where the clip appears in this episode" });
      check.addEventListener("click", () => startJob("check", episode));
      const apply = el("button", { class: "button small-button", type: "button", text: "Apply…", title: "Re-download this episode and trim it with this show's rules plus this clip" });
      apply.addEventListener("click", () => startJob("apply", episode));
      return el("tr", {}, [
        el("td", {}, [el("div", { text: episode.title || episode.id }), episode.access_level === "premium" ? el("span", { class: "chip", text: "Premium" }) : null]),
        el("td", { class: "muted", text: episode.pub_date ? new Date(episode.pub_date).toLocaleDateString() : "" }),
        el("td", { class: "muted", text: clock(episode.duration) }),
        el("td", {}, [check, apply]),
      ]);
    }));
  }

  // ----- Shell -----

  async function selectFeed(feedID) {
    stopPolling();
    state.feedID = feedID;
    state.jobID = "";
    $("sig-rule-message").replaceChildren();
    if (!feedID) return;
    await Promise.all([loadClips(), loadShowRules(), loadEpisodes(), loadJobs()]);
  }

  let wired = false;
  function wire() {
    if (wired) return;
    wired = true;
    $("sig-action").replaceChildren(...ACTIONS.map(([value, label]) => el("option", { value, text: label })));
    $("sig-feed").addEventListener("change", (event) => selectFeed(event.target.value));
    $("sig-upload").addEventListener("change", onUpload);
    $("sig-scan").addEventListener("click", () => startJob("scan"));
    $("sig-add-rule").addEventListener("click", addRule);
  }

  async function show() {
    wire();
    let feeds = [];
    try {
      feeds = (await api("api/status")).feeds || [];
    } catch (err) {
      $("sig-jobs").replaceChildren(el("div", { class: "notice error", text: "Could not load feeds: " + err.message }));
      return;
    }
    const select = $("sig-feed");
    const previous = state.feedID;
    select.replaceChildren(...feeds.map((f) => el("option", { value: f.id, text: f.title ? `${f.title} (${f.id})` : f.id })));
    $("sig-empty").hidden = feeds.length > 0;
    $("sig-body").hidden = feeds.length === 0;
    if (!feeds.length) return;
    const feedID = feeds.some((f) => f.id === previous) ? previous : feeds[0].id;
    select.value = feedID;
    await selectFeed(feedID);
  }

  function hide() {
    stopPolling();
  }

  function setIdentity(me) {
    state.editable = !!me.editable;
  }

  return { show, hide, setIdentity };
})();
