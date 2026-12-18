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

  // ----- Audio preview -----

  // CONTEXT is how many seconds of the episode are played either side of a detected section, so the
  // section can be heard in place and its edges judged.
  const CONTEXT = 3;

  function play(src, title, note) {
    if (window.PodsyncClipEditor) window.PodsyncClipEditor.pause();
    const audio = $("sig-player");
    $("sig-player-panel").hidden = false;
    $("sig-player-title").textContent = title;
    $("sig-player-note").textContent = note || "";
    $("sig-player-error").textContent = "";
    audio.src = src;
    audio.play().catch(() => { /* Autoplay can be blocked; the controls still work. */ });
  }

  function stopPlayer() {
    const audio = $("sig-player");
    audio.pause();
    audio.removeAttribute("src");
    audio.load();
    $("sig-player-panel").hidden = true;
  }

  // playRange plays a section of an episode with context seconds either side.
  function playRange(episodeID, title, start, end, context) {
    const from = Math.max(0, start - context);
    const duration = end - from + context;
    const query = `start=${from.toFixed(3)}&duration=${duration.toFixed(3)}`;
    const lead = start - from;
    play(`api/feeds/${encodeURIComponent(state.feedID)}/episodes/${encodeURIComponent(episodeID)}/audio?${query}`,
      title || episodeID,
      context ? `${clock(start)}–${clock(end)} with ${context}s of context either side; the section starts ${lead.toFixed(1)}s in.`
        : `${clock(start)}–${clock(end)}, exactly as selected.`);
  }

  // playSection plays a detected section of an episode with CONTEXT seconds either side.
  function playSection(episodeID, title, start, end) {
    playRange(episodeID, title, start, end, CONTEXT);
  }

  // clipCreated selects a clip just made from an episode in the rule form below.
  async function clipCreated(name) {
    await loadClips();
    $("sig-file").value = name;
  }

  function playClip(file) {
    if (!file) return;
    play(`api/feeds/${encodeURIComponent(state.feedID)}/signatures/${encodeURIComponent(file)}/audio`, file, "The clip as stored.");
  }

  function playButton(label, onClick, title) {
    const button = el("button", { class: "button small-button", type: "button", text: label || "▶ Play", title: title || "Listen to this section" });
    button.addEventListener("click", onClick);
    return button;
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
    const body = { kind, rule };
    if (episode) body.episode_id = episode.id;
    if (kind === "apply") {
      let preview;
      try {
        preview = await api(`api/feeds/${encodeURIComponent(state.feedID)}/reprocess-preview?episode_id=${encodeURIComponent(episode.id)}`);
      } catch (err) {
        notice(box, "error", "Could not load reprocess preview: " + err.message);
        return;
      }
      const names = preview.episodes.map((item) => item.title || item.id).join("\n");
      if (!window.confirm(`Re-download and trim these ${preview.episodes.length} downloaded episode(s) with this show's rules plus this clip?\n\n${names}\n\n${preview.warning}\n\nThe published episode is replaced. Podcast clients that already downloaded it keep their copy.`)) return;
      body.preview_token = preview.token;
    }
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
        found = el("div", {}, result.matches.map((match) => el("div", { class: "sig-match" }, [
          el("span", { text: `${clock(match.start)}–${clock(match.end)} · ${Math.round(match.confidence * 100)}% confidence` }),
          playButton("▶ Play", () => playSection(result.episode_id, result.title, match.start, match.end), "Listen to this match in the episode"),
        ])));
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

  // ----- Repeated intro/outro finder -----

  async function learnClip(kind) {
    const box = $("sig-learn-result");
    const buttons = [$("sig-learn-intro"), $("sig-learn-outro")];
    buttons.forEach((button) => { button.disabled = true; });
    notice(box, "", `Comparing the ${kind === "intro" ? "start" : "end"} of recent episodes… this can take a little while.`);
    const feedID = state.feedID;
    const response = await apiSend("POST", `api/feeds/${encodeURIComponent(feedID)}/learn-clip`, { kind });
    buttons.forEach((button) => { button.disabled = false; });
    if (feedID !== state.feedID) return;
    if (!response.ok) {
      notice(box, response.status === 422 ? "warn" : "error", response.status === 422 && /repeats/.test(errorText(response))
        ? `No repeated ${kind} found. Episodes only match when the audio is the same in each, such as a jingle; spoken openings that differ every time will not.`
        : errorText(response));
      return;
    }
    renderLearned(response.data);
  }

  function renderLearned(clip) {
    const box = $("sig-learn-result");
    const found = clip.episodes.filter((episode) => episode.found).length;
    const length = clip.end - clip.start;
    const rows = clip.episodes.map((episode) => el("tr", {}, [
      el("td", { text: episode.title || episode.episode_id }),
      el("td", {}, [el("span", { class: "chip " + (episode.found ? "ok" : ""), text: episode.found ? "Found" : "Not found" })]),
      el("td", { text: episode.found ? clock(episode.start) : "" }),
      el("td", { text: episode.found ? episode.score.toFixed(2) : "" }),
      el("td", {}, [episode.found ? playButton("▶ Play", () => playSection(episode.episode_id, episode.title, episode.start, episode.start + length), "Listen to where the clip was found in this episode") : null]),
    ]));
    const use = el("button", { class: "button primary", type: "button", text: "Use this clip" });
    use.addEventListener("click", () => useLearned(clip));
    const listen = el("button", { class: "button", type: "button", text: "▶ Play the clip" });
    listen.addEventListener("click", () => playClip(clip.file));
    box.replaceChildren(el("div", { class: "notice ok" }, [
      el("div", { class: "notice-title", text: `Found a ${(clip.end - clip.start).toFixed(1)}s ${clip.kind} clip, in ${found} of ${clip.compared} episodes` }),
      el("p", { class: "muted small", text: `Taken from ${clock(clip.start)}–${clock(clip.end)} of the newest matching episode and saved as ${clip.file}. Suggested action: ${ACTIONS.find(([value]) => value === clip.rule.action)[1]}.` }),
      el("div", { class: "table-wrap" }, [el("table", { class: "feeds" }, [
        el("thead", {}, [el("tr", {}, ["Episode", "Match", "Starts at", "Score", ""].map((text) => el("th", { text })))]),
        el("tbody", {}, rows),
      ])]),
      el("p", { class: "muted small", text: "Listen to the clip and to where it sits in each episode (with a few seconds of context) to check the edges, then use it. Check it on an episode or Scan every episode before saving it as a rule." }),
      el("div", { class: "sig-actions" }, [listen, use]),
    ]));
  }

  // useLearned selects a learned clip and its suggested action in the rule form below.
  async function useLearned(clip) {
    await loadClips();
    loadRuleIntoForm(clip.rule);
    $("sig-file").scrollIntoView({ block: "center", behavior: "smooth" });
    notice($("sig-rule-message"), "ok", `${clip.file} is selected. Check or scan to confirm it, then add it as a rule.`);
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
    if (window.PodsyncClipEditor) window.PodsyncClipEditor.setFeed(state.feedID, downloaded);
    if (!downloaded.length) {
      body.replaceChildren(el("tr", {}, [el("td", { colspan: "4", class: "muted", text: "No downloaded episodes yet." })]));
      return;
    }
    body.replaceChildren(...downloaded.map((episode) => {
      const check = el("button", { class: "button small-button", type: "button", text: "Check", title: "Find where the clip appears in this episode" });
      check.addEventListener("click", () => startJob("check", episode));
      const apply = el("button", { class: "button small-button", type: "button", text: "Apply…", title: "Re-download this episode and trim it with this show's rules plus this clip" });
      apply.addEventListener("click", () => startJob("apply", episode));
      const pick = el("button", { class: "button small-button", type: "button", text: "Pick range…", title: "Select a section of this episode to save as a clip" });
      pick.addEventListener("click", () => window.PodsyncClipEditor && window.PodsyncClipEditor.open(episode.id));
      return el("tr", {}, [
        el("td", {}, [el("div", { text: episode.title || episode.id }), episode.access_level === "premium" ? el("span", { class: "chip", text: "Premium" }) : null]),
        el("td", { class: "muted", text: episode.pub_date ? new Date(episode.pub_date).toLocaleDateString() : "" }),
        el("td", { class: "muted", text: clock(episode.duration) }),
        el("td", {}, [check, apply, pick]),
      ]);
    }));
  }

  // ----- Shell -----

  async function selectFeed(feedID) {
    stopPolling();
    state.feedID = feedID;
    state.jobID = "";
    $("sig-rule-message").replaceChildren();
    $("sig-learn-result").replaceChildren();
    if (window.PodsyncClipEditor) window.PodsyncClipEditor.setFeed(feedID, []);
    stopPlayer();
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
    if (window.PodsyncClipEditor) window.PodsyncClipEditor.wire({ playRange, clipCreated, pauseOthers: () => $("sig-player").pause() });
    $("sig-play-clip").addEventListener("click", () => playClip($("sig-file").value));
    $("sig-player").addEventListener("error", () => {
      $("sig-player-error").textContent = "This preview could not be loaded. Episode previews need the episode's media on local storage.";
    });
    $("sig-learn-intro").addEventListener("click", () => learnClip("intro"));
    $("sig-learn-outro").addEventListener("click", () => learnClip("outro"));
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
    stopPlayer();
  }

  function setIdentity(me) {
    state.editable = !!me.editable;
  }

  return { show, hide, setIdentity };
})();
