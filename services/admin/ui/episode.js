"use strict";

// Episode skip-segments view: a timeline of what SponsorBlock and signature checks report for one
// episode, which of it the feed's settings would remove, and the resulting duration. Built with DOM
// APIs and textContent only, like app.js, whose el/api/apiSend helpers it uses.
window.PodsyncEpisode = (() => {
  const SVG = "http://www.w3.org/2000/svg";
  const COLORS = {
    sponsor: "#3b82f6", intro: "#f43f5e", outro: "#22c55e", selfpromo: "#8b5cf6", interaction: "#f97316",
    music_offtopic: "#facc15", preview: "#94a3b8", filler: "#64748b", poi_highlight: "#ec4899",
    exclusive_access: "#14b8a6", chapter: "#a3a3a3", signature: "#22d3ee", silence: "#a8b3c4",
  };
  const LABELS = {
    sponsor: "Sponsor", intro: "Intro", outro: "Outro", selfpromo: "Self promo", interaction: "Interaction reminder",
    music_offtopic: "Non-music section", preview: "Preview / recap", filler: "Filler tangent",
    poi_highlight: "Highlight", exclusive_access: "Exclusive access", chapter: "Chapter", silence: "Silence",
  };
  const POLL_MS = 1500;

  const state = { feedId: "", episodeId: "", preview: null, waveform: null, episodes: [], filter: "all", selected: -1, token: 0 };

  function svg(tag, attrs, children) {
    const node = document.createElementNS(SVG, tag);
    for (const [key, value] of Object.entries(attrs || {})) node.setAttribute(key, String(value));
    for (const child of [].concat(children || [])) if (child) node.append(child);
    return node;
  }

  function colorOf(segment) {
    return segment.source === "signature" ? COLORS.signature : COLORS[segment.category] || "#9aa7b8";
  }

  function labelOf(segment) {
    if (segment.source === "signature") return segment.category;
    return LABELS[segment.category] || segment.category;
  }

  function sourceLabel(segment) {
    return { signature: "Signature clip", silence: "Silence detection" }[segment.source] || "SponsorBlock";
  }

  function clock(seconds) {
    const total = Math.max(0, Math.round(seconds));
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const s = total % 60;
    const pad = (n) => String(n).padStart(2, "0");
    return h ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`;
  }

  function visible(segment) {
    if (state.filter === "removed") return segment.action === "remove";
    if (state.filter === "kept") return segment.action === "keep";
    return true;
  }

  function actionChip(segment) {
    return el("span", { class: "chip " + (segment.action === "remove" ? "bad" : "ok"), text: segment.action === "remove" ? "Removed" : "Kept" });
  }

  function segmentedControl(options, current, onChange) {
    const group = el("div", { class: "segmented", role: "group" });
    for (const [value, label] of options) {
      const button = el("button", { type: "button", class: value === current ? "active" : "", text: label });
      button.addEventListener("click", () => onChange(value));
      group.append(button);
    }
    return group;
  }

  // ----- Timeline -----

  function niceStep(duration) {
    for (const step of [10, 30, 60, 120, 300, 600, 900, 1800, 3600]) if (duration / step <= 12) return step;
    return 3600;
  }

  function timeline(preview) {
    const duration = preview.duration || 1;
    const width = 1000;
    const height = 150;
    const root = svg("svg", { viewBox: `0 0 ${width} ${height}`, class: "timeline-svg", role: "img", "aria-label": "Episode timeline" });
    root.append(svg("rect", { x: 0, y: 0, width, height: 128, class: "timeline-bg" }));

    const wave = state.waveform;
    if (wave && wave.peaks && wave.peaks.length) {
      const bar = width / wave.peaks.length;
      const path = wave.peaks.map((p, i) => {
        const h = Math.max(1, p * 54);
        return `M${(i * bar + bar / 2).toFixed(1)} ${(64 - h).toFixed(1)}V${(64 + h).toFixed(1)}`;
      }).join("");
      root.append(svg("path", { d: path, class: "timeline-wave", "stroke-width": Math.max(1, bar * 0.8).toFixed(2) }));
    }

    const step = niceStep(duration);
    for (let t = 0; t <= duration; t += step) {
      const x = (t / duration) * width;
      root.append(svg("line", { x1: x, x2: x, y1: 128, y2: 134, class: "timeline-tick" }));
      const label = svg("text", { x: Math.min(Math.max(x, 14), width - 14), y: 146, class: "timeline-label", "text-anchor": "middle" });
      label.textContent = clock(t);
      root.append(label);
    }

    preview.segments.forEach((segment, index) => {
      if (!visible(segment)) return;
      const x = (segment.start / duration) * width;
      const w = Math.max(3, ((segment.end - segment.start) / duration) * width);
      const rect = svg("rect", {
        x, y: 4, width: w, height: 120, rx: 2, fill: colorOf(segment),
        class: `timeline-seg ${segment.action} ${index === state.selected ? "selected" : ""}`, tabindex: 0, role: "button",
        "aria-label": `${labelOf(segment)} ${clock(segment.start)} to ${clock(segment.end)}, ${segment.action === "remove" ? "removed" : "kept"}`,
      }, [svg("title", {}, [document.createTextNode(`${labelOf(segment)}: ${clock(segment.start)}–${clock(segment.end)} (${segment.action === "remove" ? "removed" : "kept"})`)])]);
      rect.addEventListener("click", () => select(index));
      rect.addEventListener("keydown", (event) => { if (event.key === "Enter" || event.key === " ") { event.preventDefault(); select(index); } });
      root.append(rect);
    });
    return root;
  }

  function legend(preview) {
    const groups = new Map();
    for (const segment of preview.segments) {
      const key = segment.source + ":" + segment.category;
      const group = groups.get(key) || { segment, count: 0, seconds: 0 };
      group.count++;
      group.seconds += segment.end - segment.start;
      groups.set(key, group);
    }
    const box = el("div", { class: "legend" });
    for (const group of groups.values()) {
      box.append(el("div", { class: "legend-item" }, [
        el("span", { class: "legend-dot", style: `background:${colorOf(group.segment)}` }),
        el("div", {}, [
          el("div", { text: `${labelOf(group.segment)} (${sourceLabel(group.segment)})` }),
          el("div", { class: "muted small", text: `${group.count} segment${group.count === 1 ? "" : "s"} · ${clock(group.seconds)}` }),
        ]),
      ]));
    }
    if (!groups.size) box.append(el("p", { class: "muted", text: "No segments to show yet." }));
    return box;
  }

  // ----- Panels -----

  function sourcesPanel(preview) {
    const sb = preview.sponsorblock;
    const configure = (label) => {
      const button = el("button", { type: "button", class: "button small-button", text: label });
      button.addEventListener("click", () => { showView("config"); if (window.PodsyncEditor) window.PodsyncEditor.focusFeed(state.feedId); });
      return button;
    };
    const stateText = { disabled: "Off", ok: "On", no_video_id: "No video ID", unavailable: "Unreachable" }[sb.state] || sb.state;
    const rows = [
      el("div", { class: "source-row" }, [
        el("span", { class: "chip " + (sb.state === "ok" ? "ok" : sb.state === "disabled" ? "" : "warn"), text: stateText }),
        el("div", { class: "source-main" }, [
          el("strong", { text: "SponsorBlock" }),
          el("div", { class: "muted small", text: sb.message || (sb.categories.length ? "Removes: " + sb.categories.map((c) => LABELS[c] || c).join(", ") + (sb.min_votes ? ` · min ${sb.min_votes} votes` : "") : "No categories are selected for removal.") }),
        ]),
        configure("Configure"),
      ]),
    ];
    const silence = preview.silence;
    rows.push(el("div", { class: "source-row" }, [
      el("span", { class: "chip " + (silence.enabled ? "ok" : ""), text: silence.enabled ? "On" : "Off" }),
      el("div", { class: "source-main" }, [
        el("strong", { text: "Silence shortening" }),
        el("div", { class: "muted small", text: silence.enabled ? `Silences over ${silence.min_seconds}s below ${silence.threshold_db} dB, keeping ${silence.keep_seconds}s each side. Applied while processing.` : "Off for this feed. Shortens long silences while processing." }),
      ]),
      configure("Configure"),
    ]));
    for (const entry of preview.rules) {
      const rule = entry.rule;
      const check = el("button", { type: "button", class: "button small-button", text: entry.checked ? "Re-check" : "Check" });
      check.addEventListener("click", () => runChecks([rule], check));
      const status = entry.error ? "Failed" : entry.checked ? (entry.matches ? `${entry.matches} found` : "Not found") : "Not checked";
      rows.push(el("div", { class: "source-row" }, [
        el("span", { class: "chip " + (entry.error ? "bad" : entry.matches ? "ok" : ""), text: status }),
        el("div", { class: "source-main" }, [
          el("strong", { text: "Signature: " + rule.file }),
          el("div", { class: "muted small", text: rule.action.replace("_", " ") + (entry.checked_at ? " · checked " + relative(entry.checked_at) : "") }),
        ]),
        check,
      ]));
    }
    if (!preview.rules.length) {
      rows.push(el("div", { class: "source-row" }, [
        el("span", { class: "chip", text: "None" }),
        el("div", { class: "source-main" }, [el("strong", { text: "Signature clips" }), el("div", { class: "muted small", text: "No signature rules are configured for this feed." })]),
        configure("Add rule"),
      ]));
    }
    const all = preview.rules.length > 1 ? el("button", { type: "button", class: "button", text: "Check all rules on this episode" }) : null;
    if (all) all.addEventListener("click", () => runChecks(preview.rules.map((r) => r.rule), all));
    return el("section", { class: "section" }, [
      el("h2", { text: "Skip sources" }),
      el("p", { class: "muted small", text: "Where this feed's skip segments come from. Change what is removed in the feed's settings." }),
      ...rows, all,
    ]);
  }

  function segmentsPanel(preview) {
    const filtered = preview.segments.map((segment, index) => ({ segment, index })).filter(({ segment }) => visible(segment));
    const body = el("tbody", {}, filtered.map(({ segment, index }, row) => {
      const tr = el("tr", { class: index === state.selected ? "selected" : "" }, [
        el("td", { text: String(row + 1) }),
        el("td", {}, [el("span", { class: "legend-dot", style: `background:${colorOf(segment)}` }), " " + labelOf(segment)]),
        el("td", { text: clock(segment.start) }),
        el("td", { text: clock(segment.end) }),
        el("td", { text: clock(segment.end - segment.start) }),
        el("td", { text: sourceLabel(segment) }),
        el("td", {}, [actionChip(segment)]),
      ]);
      tr.addEventListener("click", () => select(index));
      return tr;
    }));
    if (!filtered.length) body.append(el("tr", {}, [el("td", { colspan: "7", class: "muted", text: "No segments match this view." })]));
    const removed = preview.segments.filter((s) => s.action === "remove").length;
    return el("section", { class: "section" }, [
      el("div", { class: "panel-head" }, [
        el("h2", { text: `Detected segments (${preview.segments.length})` }),
        segmentedControl([["all", `All (${preview.segments.length})`], ["removed", `Removed (${removed})`], ["kept", `Kept (${preview.segments.length - removed})`]], state.filter, (value) => { state.filter = value; renderAll(); }),
      ]),
      el("div", { class: "table-wrap" }, [el("table", { class: "feeds segment-table" }, [
        el("thead", {}, [el("tr", {}, ["#", "Type", "Start", "End", "Length", "Source", "Action"].map((h) => el("th", { text: h })))]),
        body,
      ])]),
    ]);
  }

  function previewPanel(preview) {
    const removed = preview.segments.filter((s) => s.action === "remove").length;
    const percent = preview.duration ? (preview.remove_seconds / preview.duration) * 100 : 0;
    const row = (label, value, tone) => el("div", { class: "kv" }, [el("span", { text: label }), el("strong", { class: tone || "", text: value })]);
    return el("section", { class: "section" }, [
      el("h2", { text: "Processing preview" }),
      row("Original duration", preview.duration ? clock(preview.duration) : "Unknown"),
      row("Segments to remove", `${removed} (${clock(preview.remove_seconds)})`),
      row("Final duration", preview.duration ? clock(preview.final_seconds) : "Unknown"),
      row("Change", preview.duration ? `${percent ? "−" : ""}${percent.toFixed(1)}%` : "", percent ? "ok-text" : ""),
      recordedRows(preview, row),
    ]);
  }

  // recordedRows shows what happened when the media was last processed, which can differ from what
  // the current settings would do.
  function recordedRows(preview, row) {
    const recorded = preview.recorded;
    const box = el("div", { class: "recorded" });
    if (!recorded) {
      box.append(el("p", { class: "muted small", text: "No processing record yet. It is saved the next time this episode is downloaded or reprocessed." }));
      return box;
    }
    const removedSeconds = Math.max(0, recorded.original_seconds - recorded.final_seconds);
    box.append(
      el("h3", { text: "When last processed" }),
      row("Processed", relative(recorded.at)),
      row("Result", recorded.applied ? `Cut ${clock(removedSeconds)}` : "Nothing cut"),
      row("Duration", `${clock(recorded.original_seconds)} → ${clock(recorded.final_seconds)}`),
    );
    return box;
  }

  function detailsPanel(preview) {
    const segment = preview.segments[state.selected];
    const children = [el("h2", { text: "Segment details" })];
    if (!segment) {
      children.push(el("p", { class: "muted", text: "Select a segment on the timeline or in the table." }));
    } else {
      const row = (label, value) => el("div", { class: "kv" }, [el("span", { text: label }), el("strong", { text: value })]);
      children.push(
        el("div", { class: "detail-title" }, [el("span", { class: "legend-dot", style: `background:${colorOf(segment)}` }), " " + labelOf(segment)]),
        row("Start", clock(segment.start)), row("End", clock(segment.end)), row("Length", clock(segment.end - segment.start)),
        row("Source", sourceLabel(segment)),
        row("Confidence", segment.confidence != null ? segment.confidence.toFixed(2) : "Community submitted"),
        row("Action", segment.action === "remove" ? "Removed" : "Kept"),
        el("p", { class: "muted small", text: segment.reason }),
      );
    }
    return el("section", { class: "section" }, children);
  }

  function episodeListPanel() {
    const list = el("div", { class: "episode-list" });
    for (const episode of state.episodes.slice(0, 30)) {
      const open = el("button", { type: "button", class: "episode-item" + (episode.id === state.episodeId ? " active" : "") }, [
        el("span", { class: "episode-title", text: episode.title || episode.id }),
        el("span", { class: "muted small", text: (episode.pub_date ? new Date(episode.pub_date).toLocaleDateString() : "") + (episode.duration ? " · " + clock(episode.duration) : "") }),
      ]);
      open.addEventListener("click", () => show({ feedId: state.feedId, episodeId: episode.id }));
      list.append(open);
    }
    return el("section", { class: "section" }, [el("h2", { text: "Episodes" }), list]);
  }

  function notesPanel(preview) {
    return el("section", { class: "section" }, [
      el("h2", { text: "Troubleshooting" }),
      el("ul", { class: "notes" }, preview.notes.map((note) => el("li", { text: note }))),
    ]);
  }

  // ----- Rendering and actions -----

  function select(index) {
    state.selected = state.selected === index ? -1 : index;
    renderAll();
  }

  function renderAll() {
    const root = document.getElementById("episode-detail");
    const preview = state.preview;
    if (!preview) return;
    const index = state.episodes.findIndex((e) => e.id === state.episodeId);
    const nav = (label, target) => {
      const button = el("button", { type: "button", class: "button", text: label });
      button.disabled = !target;
      if (target) button.addEventListener("click", () => show({ feedId: state.feedId, episodeId: target.id }));
      return button;
    };
    const back = el("button", { type: "button", class: "text-link", text: "← " + state.feedId });
    back.addEventListener("click", () => showView("feed", "activity", state.feedId));
    const wave = state.waveform;
    const mismatch = wave && preview.duration && Math.abs(wave.duration - preview.duration) / preview.duration > 0.03;
    root.replaceChildren(
      el("div", { class: "crumbs" }, [back, el("span", { class: "muted", text: " / " + (preview.title || preview.episode_id) })]),
      el("div", { class: "feed-hero" }, [
        el("div", {}, [
          el("h1", { text: preview.title || preview.episode_id }),
          el("div", { class: "feed-card-meta" }, [
            preview.pub_date ? el("span", {}, [new Date(preview.pub_date).toLocaleDateString()]) : null,
            preview.duration ? el("span", {}, ["◷ ", clock(preview.duration)]) : null,
            preview.size ? el("span", {}, [formatBytes(preview.size)]) : null,
            el("span", { class: "chip " + (preview.media_available ? "ok" : ""), text: preview.media_available ? "Media stored" : "No stored media" }),
          ]),
        ]),
        el("div", { class: "feed-hero-actions" }, [reprocessButton(preview), nav("← Previous", state.episodes[index + 1]), nav("Next →", state.episodes[index - 1])]),
      ]),
      el("div", { class: "episode-layout" }, [
        el("div", { class: "episode-main" }, [
          el("section", { class: "section" }, [
            el("div", { class: "panel-head" }, [
              el("div", {}, [el("h2", { text: "Episode timeline" }), el("p", { class: "muted small", text: "Segments reported for this episode. Solid bars are removed when downloading; outlined bars are only reported." })]),
              segmentedControl([["all", "All"], ["removed", "Removed only"], ["kept", "Keep only"]], state.filter, (value) => { state.filter = value; renderAll(); }),
            ]),
            timeline(preview),
            mismatch ? el("p", { class: "muted small", text: "The waveform comes from the stored file, which is shorter than the original recording (it was already trimmed), so it is stretched to fit and is not time-aligned." }) : null,
            state.waveformError ? el("p", { class: "muted small", text: "Waveform unavailable: " + state.waveformError }) : null,
            legend(preview),
          ]),
          el("div", { class: "episode-split" }, [sourcesPanel(preview), segmentsPanel(preview)]),
          notesPanel(preview),
        ]),
        el("aside", { class: "episode-rail" }, [previewPanel(preview), detailsPanel(preview), episodeListPanel()]),
      ]),
    );
  }

  // reprocessButton re-downloads the episode and processes it with the feed's current settings.
  function reprocessButton(preview) {
    const button = el("button", { type: "button", class: "button primary", text: "Reprocess episode" });
    button.disabled = !preview.media_available;
    button.title = preview.media_available ? "" : "Only episodes with stored media can be reprocessed.";
    button.addEventListener("click", async () => {
      const token = state.token;
      button.disabled = true;
      button.textContent = "Preparing preview…";
      try {
        const plan = await api(`api/feeds/${encodeURIComponent(state.feedId)}/reprocess-preview?episode_id=${encodeURIComponent(state.episodeId)}`);
        if (token !== state.token) return;
        const names = plan.episodes.map((episode) => episode.title || episode.id).join("\n");
        if (!confirm(`Reprocess these ${plan.episodes.length} downloaded episode(s) with the current settings?\n\n${names}\n\n${plan.warning}\n\nThe stored file is replaced only if processing succeeds.`)) {
          button.textContent = "Reprocess episode";
          button.disabled = false;
          return;
        }
        button.textContent = "Reprocessing…";
        const response = await apiSend("POST", `api/feeds/${encodeURIComponent(state.feedId)}/signature-jobs`, { kind: "reprocess", episode_id: state.episodeId, preview_token: plan.token });
        if (!response.ok) throw new Error((response.data && response.data.error) || `HTTP ${response.status}`);
        let job = response.data;
        while (!["done", "failed", "canceled"].includes(job.state)) {
          await new Promise((resolve) => setTimeout(resolve, POLL_MS));
          if (token !== state.token) return;
          job = await api(`api/signature-jobs/${encodeURIComponent(job.id)}`);
        }
        if (job.state !== "done") throw new Error(job.error || (job.results[0] && job.results[0].error) || "the job did not finish");
        show({ feedId: state.feedId, episodeId: state.episodeId });
      } catch (err) {
        button.textContent = "Failed";
        button.title = err.message;
        setTimeout(() => { button.textContent = "Reprocess episode"; button.disabled = false; }, 5000);
      }
    });
    return button;
  }

  async function runChecks(rules, button) {
    const original = button.textContent;
    button.disabled = true;
    button.textContent = "Checking…";
    const token = state.token;
    try {
      const jobs = [];
      for (const rule of rules) {
        const response = await apiSend("POST", `api/feeds/${encodeURIComponent(state.feedId)}/signature-jobs`, { kind: "check", episode_id: state.episodeId, rule });
        if (!response.ok) throw new Error((response.data && response.data.error) || `HTTP ${response.status}`);
        jobs.push(response.data.id);
      }
      for (const id of jobs) {
        for (;;) {
          if (token !== state.token) return;
          const job = await api(`api/signature-jobs/${encodeURIComponent(id)}`);
          if (["done", "failed", "canceled"].includes(job.state)) break;
          await new Promise((resolve) => setTimeout(resolve, POLL_MS));
        }
      }
      state.preview = await api(`api/feeds/${encodeURIComponent(state.feedId)}/episodes/${encodeURIComponent(state.episodeId)}/skip`);
      renderAll();
    } catch (err) {
      button.textContent = "Failed";
      button.title = err.message;
      setTimeout(() => { button.textContent = original; button.disabled = false; }, 4000);
      return;
    }
  }

  async function show(arg) {
    const root = document.getElementById("episode-detail");
    state.feedId = arg.feedId;
    state.episodeId = arg.episodeId;
    state.preview = null;
    state.waveform = null;
    state.waveformError = "";
    state.selected = -1;
    const token = ++state.token;
    root.replaceChildren(el("p", { class: "muted", text: "Loading…" }));
    const base = `api/feeds/${encodeURIComponent(arg.feedId)}/episodes`;
    try {
      const [preview, list] = await Promise.all([
        api(`${base}/${encodeURIComponent(arg.episodeId)}/skip`),
        state.episodes.length && state.episodes[0].feed === arg.feedId ? Promise.resolve(null) : api(base),
      ]);
      if (token !== state.token) return;
      state.preview = preview;
      if (list) state.episodes = (list.episodes || []).map((e) => Object.assign({ feed: arg.feedId }, e));
    } catch (err) {
      if (token === state.token) root.replaceChildren(el("div", { class: "notice error", text: "Could not load the episode: " + err.message }));
      return;
    }
    renderAll();
    if (!state.preview.media_available) return;
    try {
      const wave = await api(`${base}/${encodeURIComponent(arg.episodeId)}/waveform`);
      if (token !== state.token) return;
      state.waveform = wave;
    } catch (err) {
      if (token !== state.token) return;
      state.waveformError = err.message;
    }
    renderAll();
  }

  return { show };
})();
