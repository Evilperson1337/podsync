"use strict";

// Clip editor: pick a downloaded episode, play it, scrub through it, drag across its waveform (or
// type exact times) to select a section, and save that as a signature clip the audio-detect tools can
// use. Built with DOM APIs and textContent only, like app.js, whose el/api/apiSend helpers it uses,
// and driven by signatures.js, which provides the clip list and the shared preview player.
window.PodsyncClipEditor = (() => {
  const SVG = "http://www.w3.org/2000/svg";
  const WIDTH = 1000;
  const HEIGHT = 150;
  const AXIS = 22;
  const HANDLE_GRAB = 9; // viewBox units within which an edge can be grabbed
  const MIN_CLIP = 0.5;
  const MAX_CLIP = 120;
  const MIN_SPAN = 0.2; // the closest zoom, in seconds across the view
  const DETAIL_POINTS_PER_VIEW = 1200;
  const DETAIL_MAX_SPAN = 1500;
  const PAN_DEBOUNCE_MS = 120;
  const TICK_STEPS = [0.01, 0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 15, 30, 60, 120, 300, 600, 900, 1800, 3600];

  const state = {
    feedID: "", episodes: [], episodeID: "", total: 0,
    view: { start: 0, end: 0 }, overview: null, detail: null,
    selection: null, drag: null, hover: null, nameTouched: false,
    token: 0, detailToken: 0, detailTimer: null,
    playhead: 0, stopAt: null, raf: 0, thumbDrag: null,
  };
  let host = null; // hooks supplied by signatures.js
  let playheadNodes = null; // SVG nodes moved every frame while playing

  const $ = (id) => document.getElementById(id);

  function svg(tag, attrs, children) {
    const node = document.createElementNS(SVG, tag);
    for (const [key, value] of Object.entries(attrs || {})) node.setAttribute(key, String(value));
    for (const child of [].concat(children || [])) if (child) node.append(child);
    return node;
  }

  // ----- Time formatting and parsing -----

  // formatTime shows m:ss.mmm (h:mm:ss.mmm from an hour), the precision clips are cut at.
  function formatTime(seconds, decimals = 3) {
    const safe = Math.max(0, seconds);
    const scale = 10 ** decimals;
    const rounded = Math.round(safe * scale) / scale;
    const h = Math.floor(rounded / 3600);
    const m = Math.floor((rounded % 3600) / 60);
    const s = rounded - h * 3600 - m * 60;
    const sec = decimals ? s.toFixed(decimals).padStart(decimals + 3, "0") : String(Math.floor(s)).padStart(2, "0");
    return h ? `${h}:${String(m).padStart(2, "0")}:${sec}` : `${m}:${sec}`;
  }

  // parseTime reads "83.5", "1:23.5" or "1:02:03.25" as seconds; it returns NaN for anything else.
  function parseTime(text) {
    const parts = String(text).trim().split(":");
    if (parts.length < 1 || parts.length > 3 || parts.some((part) => !/^\d+(\.\d+)?$/.test(part.trim()))) return Number.NaN;
    return parts.reduce((total, part) => total * 60 + Number(part), 0);
  }

  function tickLabel(seconds, step) {
    return formatTime(seconds, step < 1 ? (step < 0.1 ? 2 : 1) : 0);
  }

  // ----- Geometry -----

  function span() { return Math.max(0.001, state.view.end - state.view.start); }
  function toX(time) { return ((time - state.view.start) / span()) * WIDTH; }
  function toTime(x) { return state.view.start + (x / WIDTH) * span(); }
  function clampTime(time) { return Math.min(Math.max(time, 0), state.total); }

  function pointerX(event) {
    const box = $("clip-wave").getBoundingClientRect();
    return ((event.clientX - box.left) / box.width) * WIDTH;
  }

  // ----- View: zoom, pan and the data behind it -----

  function overviewDensity() {
    return state.overview && state.overview.duration ? state.overview.peaks.length / state.overview.duration : 0;
  }

  // needsDetail reports whether the whole-episode outline is too coarse for the current view.
  function needsDetail() {
    return state.total > 0 && span() <= DETAIL_MAX_SPAN && overviewDensity() * span() < DETAIL_POINTS_PER_VIEW * 0.7;
  }

  function detailCovers() {
    const detail = state.detail;
    if (!detail) return false;
    const density = detail.peaks.length / detail.duration;
    return detail.start <= state.view.start + 1e-6 && detail.start + detail.duration >= state.view.end - 1e-6 && density * span() >= DETAIL_POINTS_PER_VIEW * 0.7;
  }

  // setView moves and resizes the visible window, keeping it inside the episode.
  function setView(start, end) {
    const wanted = Math.min(Math.max(end - start, MIN_SPAN), state.total);
    let from = Math.min(Math.max(start, 0), Math.max(0, state.total - wanted));
    state.view = { start: from, end: from + wanted };
    updateScrollbar();
    draw();
    scheduleDetail();
  }

  function zoomAround(factor, centre) {
    const newSpan = Math.min(Math.max(span() * factor, MIN_SPAN), state.total);
    const ratio = (centre - state.view.start) / span();
    const from = centre - ratio * newSpan;
    setView(from, from + newSpan);
  }

  function panBy(seconds) {
    setView(state.view.start + seconds, state.view.end + seconds);
  }

  function scheduleDetail() {
    clearTimeout(state.detailTimer);
    state.detailTimer = setTimeout(ensureDetail, PAN_DEBOUNCE_MS);
  }

  // ensureDetail fetches a detailed outline around the view, three views wide, so panning a little
  // does not need another request.
  async function ensureDetail() {
    if (!state.total || !state.episodeID) return;
    if (!needsDetail()) {
      if (state.detail) { state.detail = null; draw(); }
      return;
    }
    if (detailCovers()) return;
    const token = ++state.detailToken;
    const episodeToken = state.token;
    const width = Math.min(span() * 3, 1800, state.total);
    const centre = (state.view.start + state.view.end) / 2;
    const from = Math.min(Math.max(centre - width / 2, 0), Math.max(0, state.total - width));
    const points = Math.min(6000, Math.round((width / span()) * DETAIL_POINTS_PER_VIEW));
    try {
      const wave = await api(`api/feeds/${encodeURIComponent(state.feedID)}/episodes/${encodeURIComponent(state.episodeID)}/waveform?start=${from.toFixed(3)}&duration=${width.toFixed(3)}&points=${points}`);
      if (token !== state.detailToken || episodeToken !== state.token) return;
      state.detail = wave;
    } catch (err) {
      if (token !== state.detailToken || episodeToken !== state.token) return;
      message("error", "Could not load the zoomed waveform: " + err.message);
    }
    draw();
  }

  // ----- Drawing -----

  function barsPath(data, plotHeight, skipFrom, skipTo) {
    const mid = plotHeight / 2;
    const barWidth = (data.duration / span() / data.peaks.length) * WIDTH;
    const offset = toX(data.start);
    let path = "";
    for (let i = 0; i < data.peaks.length; i++) {
      const x = offset + i * barWidth + barWidth / 2;
      if (x < -barWidth || x > WIDTH + barWidth) continue;
      if (skipTo > skipFrom && x >= skipFrom && x <= skipTo) continue;
      const h = Math.max(0.5, data.peaks[i] * (plotHeight / 2 - 4));
      path += `M${x.toFixed(2)} ${(mid - h).toFixed(2)}V${(mid + h).toFixed(2)}`;
    }
    return { d: path, width: Math.max(0.6, barWidth * 0.85).toFixed(2) };
  }

  function draw() {
    const root = $("clip-wave");
    playheadNodes = null;
    if (!state.total) {
      root.replaceChildren();
      return;
    }
    const plotHeight = HEIGHT - AXIS;
    const nodes = [svg("rect", { x: 0, y: 0, width: WIDTH, height: plotHeight, class: "timeline-bg" })];

    const detail = state.detail;
    let skipFrom = 0;
    let skipTo = 0;
    if (detail && needsDetail()) {
      skipFrom = toX(detail.start);
      skipTo = toX(detail.start + detail.duration);
    }
    if (state.overview) {
      const base = barsPath(state.overview, plotHeight, skipFrom, skipTo);
      if (base.d) nodes.push(svg("path", { d: base.d, class: "timeline-wave", "stroke-width": base.width }));
    }
    if (detail && needsDetail()) {
      const fine = barsPath(detail, plotHeight, 0, 0);
      if (fine.d) nodes.push(svg("path", { d: fine.d, class: "timeline-wave", "stroke-width": fine.width }));
    }
    if (!state.overview) {
      nodes.push(svg("text", { x: WIDTH / 2, y: plotHeight / 2, class: "timeline-label", "text-anchor": "middle" }, [document.createTextNode("Loading waveform…")]));
    }

    const step = TICK_STEPS.find((candidate) => span() / candidate <= 10) || 3600;
    for (let t = Math.ceil(state.view.start / step) * step; t <= state.view.end + 1e-9; t += step) {
      const x = toX(t);
      nodes.push(svg("line", { x1: x, x2: x, y1: plotHeight, y2: plotHeight + 5, class: "timeline-tick" }));
      const label = svg("text", { x: Math.min(Math.max(x, 24), WIDTH - 24), y: HEIGHT - 5, class: "timeline-label", "text-anchor": "middle" });
      label.textContent = tickLabel(t, step);
      nodes.push(label);
    }

    const selection = state.selection;
    if (selection) {
      const x1 = toX(selection.start);
      const x2 = toX(selection.end);
      nodes.push(svg("rect", { x: Math.min(x1, x2), y: 0, width: Math.max(1, Math.abs(x2 - x1)), height: plotHeight, class: "clip-selection" }));
      for (const [edge, x] of [["start", x1], ["end", x2]]) {
        nodes.push(svg("line", { x1: x, x2: x, y1: 0, y2: plotHeight, class: "clip-edge" }));
        nodes.push(svg("rect", { x: x - 4, y: plotHeight / 2 - 12, width: 8, height: 24, rx: 2, class: "clip-grip", "data-edge": edge }));
      }
    }

    if (state.hover != null && !state.drag) {
      const x = toX(state.hover);
      nodes.push(svg("line", { x1: x, x2: x, y1: 0, y2: plotHeight, class: "clip-hover" }));
      const label = svg("text", { x: Math.min(Math.max(x, 36), WIDTH - 36), y: 14, class: "clip-hover-label", "text-anchor": "middle" });
      label.textContent = formatTime(state.hover);
      nodes.push(label);
    }

    const line = svg("line", { y1: 0, y2: plotHeight, class: "clip-playhead" });
    const flag = svg("path", { d: "M-6 0H6L0 9Z", class: "clip-playhead-flag" });
    nodes.push(line, flag);
    playheadNodes = { line, flag, plotHeight };
    root.replaceChildren(...nodes);
    movePlayhead();
  }

  // movePlayhead positions the playhead without redrawing the waveform.
  function movePlayhead() {
    if (!playheadNodes) return;
    const x = toX(state.playhead);
    const visible = x >= -1 && x <= WIDTH + 1;
    playheadNodes.line.setAttribute("x1", x);
    playheadNodes.line.setAttribute("x2", x);
    playheadNodes.line.style.display = visible ? "" : "none";
    playheadNodes.flag.setAttribute("transform", `translate(${x} 0)`);
    playheadNodes.flag.style.display = visible ? "" : "none";
  }

  // ----- Scroll bar -----

  function updateScrollbar() {
    const track = $("clip-track");
    const thumb = $("clip-thumb");
    const scrollable = state.total > 0 && span() < state.total - 0.001;
    track.classList.toggle("disabled", !scrollable);
    $("clip-pan-left").disabled = !scrollable;
    $("clip-pan-right").disabled = !scrollable;
    if (!state.total) {
      thumb.style.left = "0%";
      thumb.style.width = "100%";
      return;
    }
    const width = Math.max(2, (span() / state.total) * 100);
    const left = Math.min((state.view.start / state.total) * 100, 100 - width);
    thumb.style.left = `${left}%`;
    thumb.style.width = `${width}%`;
    thumb.setAttribute("aria-valuemin", "0");
    thumb.setAttribute("aria-valuemax", String(Math.round(state.total)));
    thumb.setAttribute("aria-valuenow", String(Math.round(state.view.start)));
    thumb.setAttribute("aria-valuetext", `${formatTime(state.view.start, 0)} to ${formatTime(state.view.end, 0)} of ${formatTime(state.total, 0)}`);
  }

  function trackWidth() {
    return $("clip-track").getBoundingClientRect().width || 1;
  }

  function onThumbDown(event) {
    if (!state.total || event.button !== 0) return;
    state.thumbDrag = { x: event.clientX, start: state.view.start };
    try { $("clip-thumb").setPointerCapture(event.pointerId); } catch (err) { /* Dragging still works without capture. */ }
    event.preventDefault();
    event.stopPropagation();
  }

  function onThumbMove(event) {
    const drag = state.thumbDrag;
    if (!drag) return;
    const delta = ((event.clientX - drag.x) / trackWidth()) * state.total;
    setView(drag.start + delta, drag.start + delta + span());
  }

  function onThumbUp(event) {
    state.thumbDrag = null;
    try { $("clip-thumb").releasePointerCapture(event.pointerId); } catch (err) { /* The capture may already be gone. */ }
  }

  // A click on the track outside the thumb centres the view there.
  function onTrackDown(event) {
    if (!state.total || event.target !== $("clip-track")) return;
    const box = $("clip-track").getBoundingClientRect();
    const centre = ((event.clientX - box.left) / box.width) * state.total;
    setView(centre - span() / 2, centre + span() / 2);
  }

  function onThumbKey(event) {
    const page = span();
    const moves = { ArrowLeft: -page * 0.1, ArrowRight: page * 0.1, PageUp: -page, PageDown: page };
    if (event.key in moves) {
      panBy(moves[event.key]);
    } else if (event.key === "Home") {
      setView(0, span());
    } else if (event.key === "End") {
      setView(state.total - span(), state.total);
    } else {
      return;
    }
    event.preventDefault();
    event.stopPropagation();
  }

  function onWheel(event) {
    if (!state.total) return;
    if (event.ctrlKey || event.metaKey) {
      event.preventDefault();
      zoomAround(event.deltaY > 0 ? 1.25 : 0.8, clampTime(toTime(pointerX(event))));
    } else if (event.shiftKey || Math.abs(event.deltaX) > Math.abs(event.deltaY)) {
      event.preventDefault();
      const amount = event.deltaX || event.deltaY;
      panBy((amount / 100) * span() * 0.15);
    }
  }

  // ----- Loading -----

  async function loadOverview() {
    const token = ++state.token;
    state.detailToken++;
    clearTimeout(state.detailTimer);
    resetPlayer();
    state.overview = null;
    state.detail = null;
    state.total = 0;
    state.selection = null;
    state.playhead = 0;
    $("clip-wave").replaceChildren();
    updateScrollbar();
    message("", "");
    if (!state.episodeID) {
      sync();
      return;
    }
    message("", "Loading the episode…");
    try {
      const wave = await api(`api/feeds/${encodeURIComponent(state.feedID)}/episodes/${encodeURIComponent(state.episodeID)}/waveform`);
      if (token !== state.token) return;
      state.overview = wave;
      state.total = wave.duration;
      state.view = { start: 0, end: wave.duration };
      message("", "");
    } catch (err) {
      if (token !== state.token) return;
      message("error", "Could not load the waveform: " + err.message);
      return;
    }
    const audio = $("clip-audio");
    audio.src = `api/feeds/${encodeURIComponent(state.feedID)}/episodes/${encodeURIComponent(state.episodeID)}/media`;
    audio.load();
    updateScrollbar();
    sync();
  }

  // ----- Selection -----

  function setSelection(start, end) {
    if (Number.isNaN(start) || Number.isNaN(end)) return;
    start = clampTime(start);
    end = clampTime(end);
    state.selection = { start: Math.min(start, end), end: Math.max(start, end) };
    sync();
  }

  function sync() {
    const selection = state.selection;
    const startInput = $("clip-start");
    const endInput = $("clip-end");
    if (document.activeElement !== startInput) startInput.value = selection ? formatTime(selection.start) : "";
    if (document.activeElement !== endInput) endInput.value = selection ? formatTime(selection.end) : "";
    const length = selection ? selection.end - selection.start : 0;
    const note = $("clip-length");
    note.textContent = selection ? `Length ${length.toFixed(3)} s` : "Drag across the waveform to select a section.";
    note.className = "muted small" + (selection && (length < MIN_CLIP || length > MAX_CLIP) ? " error-text" : "");
    const loaded = state.total > 0;
    for (const id of ["clip-toggle", "clip-back", "clip-fwd", "clip-set-start", "clip-set-end"]) $(id).disabled = !loaded;
    const valid = Boolean(selection) && length >= MIN_CLIP && length <= MAX_CLIP;
    $("clip-play").disabled = !selection || length <= 0;
    $("clip-zoom-sel").disabled = !selection || length <= 0;
    if (!state.nameTouched && selection) $("clip-name").value = suggestName(selection);
    $("clip-create").disabled = !valid || !$("clip-name").value.trim();
    updateClock();
    draw();
  }

  function suggestName(selection) {
    const part = (seconds) => `${Math.floor(seconds / 60)}m${(seconds % 60).toFixed(2).padStart(5, "0")}s`;
    return `clip-${part(selection.start)}-${part(selection.end)}`;
  }

  function message(tone, text) {
    const box = $("clip-message");
    if (!text) {
      box.replaceChildren();
      return;
    }
    box.replaceChildren(el("div", { class: `notice ${tone}` }, [el("div", { text })]));
  }

  // ----- Pointer interaction on the waveform -----

  function onPointerDown(event) {
    if (!state.total || event.button !== 0) return;
    const x = pointerX(event);
    const time = clampTime(toTime(x));
    const selection = state.selection;
    let mode = "new";
    if (selection) {
      if (Math.abs(x - toX(selection.start)) <= HANDLE_GRAB) mode = "start";
      else if (Math.abs(x - toX(selection.end)) <= HANDLE_GRAB) mode = "end";
    }
    state.drag = { mode, anchor: time, moved: false, x };
    try { $("clip-wave").setPointerCapture(event.pointerId); } catch (err) { /* Dragging still works without capture. */ }
    event.preventDefault();
  }

  function onPointerMove(event) {
    if (!state.total) return;
    const x = pointerX(event);
    const time = clampTime(toTime(x));
    if (!state.drag) {
      state.hover = time;
      draw();
      return;
    }
    // A few pixels of wobble is still a click, not a drag.
    if (!state.drag.moved && Math.abs(x - state.drag.x) < 3) return;
    state.drag.moved = true;
    const { mode, anchor } = state.drag;
    const selection = state.selection;
    if (mode === "new") setSelection(anchor, time);
    else if (mode === "start" && selection) setSelection(time, selection.end);
    else if (mode === "end" && selection) setSelection(selection.start, time);
    // Dragging an edge past the other flips which one is being moved.
    if (state.selection && selection && mode !== "new") {
      const flipped = mode === "start" ? time > selection.end : time < selection.start;
      if (flipped) state.drag.mode = mode === "start" ? "end" : "start";
    }
  }

  function onPointerUp(event) {
    if (!state.drag) return;
    const { moved, anchor, mode } = state.drag;
    state.drag = null;
    try { $("clip-wave").releasePointerCapture(event.pointerId); } catch (err) { /* The capture may already be gone. */ }
    // A plain click moves the playhead; it leaves the selection alone.
    if (!moved && mode === "new") seek(anchor);
    draw();
  }

  // ----- Zoom buttons -----

  function zoomToSelection() {
    const selection = state.selection;
    if (!selection) return;
    const pad = Math.max(0.5, (selection.end - selection.start) * 0.15);
    setView(selection.start - pad, selection.end + pad);
  }

  function zoomOut() {
    zoomAround(2, (state.view.start + state.view.end) / 2);
  }

  function showWhole() {
    setView(0, state.total);
  }

  // ----- Playback -----

  function audio() { return $("clip-audio"); }

  function resetPlayer() {
    const player = audio();
    player.pause();
    player.removeAttribute("src");
    player.load();
    state.stopAt = null;
    stopFrames();
    $("clip-toggle").textContent = "▶ Play";
  }

  function pause() {
    audio().pause();
  }

  function stepSeconds() {
    return Number($("clip-step").value) || 10;
  }

  function updateStepLabels() {
    const label = $("clip-step").selectedOptions[0].textContent.replace(" s", " s");
    $("clip-back").textContent = `⏪ −${label}`;
    $("clip-fwd").textContent = `+${label} ⏩`;
  }

  function updateClock() {
    $("clip-clock").textContent = `${formatTime(state.playhead)} / ${formatTime(state.total)}`;
  }

  // seek moves the playhead (and the audio) to a time.
  function seek(time) {
    state.stopAt = null;
    state.playhead = clampTime(time);
    const player = audio();
    if (player.readyState > 0 || player.src) {
      try { player.currentTime = state.playhead; } catch (err) { /* Not loaded yet; the playhead still moves. */ }
    }
    updateClock();
    movePlayhead();
  }

  function toggle() {
    const player = audio();
    state.stopAt = null;
    if (player.paused) player.play().catch(reportPlayError);
    else player.pause();
  }

  function jump(direction) {
    seek(state.playhead + direction * stepSeconds());
  }

  function playSelection() {
    const selection = state.selection;
    if (!selection) return;
    const context = Number($("clip-context").value) || 0;
    const from = Math.max(0, selection.start - context);
    state.stopAt = Math.min(state.total, selection.end + context);
    state.playhead = from;
    const player = audio();
    try { player.currentTime = from; } catch (err) { /* Playback starts from wherever it is. */ }
    player.play().catch(reportPlayError);
  }

  function reportPlayError() {
    message("error", "The episode could not be played in this browser. Its stored format may not be supported; the waveform and clip tools still work.");
  }

  // frame runs while playing: it moves the playhead, follows it, and honours a section's end.
  function frame() {
    const player = audio();
    state.playhead = player.currentTime;
    if (state.stopAt != null && state.playhead >= state.stopAt) {
      if ($("clip-loop").checked && state.selection) {
        const context = Number($("clip-context").value) || 0;
        player.currentTime = Math.max(0, state.selection.start - context);
        state.playhead = player.currentTime;
      } else {
        player.pause();
        state.playhead = state.stopAt;
        state.stopAt = null;
      }
    }
    // Keep the playhead on screen while it plays, unless the user is dragging something.
    if (!player.paused && !state.drag && !state.thumbDrag && (state.playhead < state.view.start || state.playhead > state.view.end)) {
      setView(state.playhead - span() * 0.1, state.playhead + span() * 0.9);
    }
    updateClock();
    movePlayhead();
    state.raf = player.paused ? 0 : requestAnimationFrame(frame);
  }

  function startFrames() {
    if (!state.raf) state.raf = requestAnimationFrame(frame);
  }

  function stopFrames() {
    if (state.raf) cancelAnimationFrame(state.raf);
    state.raf = 0;
  }

  function markFromPlayhead(edge) {
    const selection = state.selection;
    const time = state.playhead;
    if (edge === "start") setSelection(time, selection && selection.end > time ? selection.end : Math.min(state.total, time + 1));
    else setSelection(selection && selection.start < time ? selection.start : Math.max(0, time - 1), time);
  }

  function onKey(event) {
    if (!state.total || event.ctrlKey || event.metaKey || event.altKey) return;
    const tag = event.target.tagName;
    if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || tag === "BUTTON" || event.target.isContentEditable) return;
    if (event.key === " ") toggle();
    else if (event.key === "ArrowLeft") jump(-1);
    else if (event.key === "ArrowRight") jump(1);
    else if (event.key === "[") markFromPlayhead("start");
    else if (event.key === "]") markFromPlayhead("end");
    else return;
    event.preventDefault();
  }

  // ----- Actions -----

  function nudge(edge, delta) {
    const selection = state.selection || { start: 0, end: Math.min(1, state.total) };
    if (edge === "start") setSelection(selection.start + delta, selection.end);
    else setSelection(selection.start, selection.end + delta);
  }

  function onTimeInput(edge) {
    const input = $(edge === "start" ? "clip-start" : "clip-end");
    const value = parseTime(input.value);
    if (Number.isNaN(value)) {
      message("error", `"${input.value}" is not a time. Use seconds (83.5) or minutes and seconds (1:23.5).`);
      return;
    }
    message("", "");
    const selection = state.selection || { start: 0, end: Math.min(1, state.total) };
    if (edge === "start") setSelection(value, Math.max(selection.end, value));
    else setSelection(Math.min(selection.start, value), value);
    // Bring an edge that was typed outside the visible range into view.
    const { start, end } = state.selection;
    if (start < state.view.start || end > state.view.end) {
      setView(Math.min(state.view.start, start), Math.max(state.view.end, end));
    }
  }

  function episodeTitle() {
    const episode = state.episodes.find((e) => e.id === state.episodeID);
    return (episode && (episode.title || episode.id)) || state.episodeID;
  }

  async function createClip() {
    const selection = state.selection;
    if (!selection || !host) return;
    const button = $("clip-create");
    button.disabled = true;
    const body = { episode_id: state.episodeID, start: selection.start, end: selection.end, name: $("clip-name").value.trim(), replace: false };
    const send = () => apiSend("POST", `api/feeds/${encodeURIComponent(state.feedID)}/clips`, body);
    let response = await send();
    if (response.status === 409 && /already exists/.test((response.data && response.data.error) || "")) {
      if (window.confirm(`A clip named "${body.name}" already exists. Replace it?`)) {
        body.replace = true;
        response = await send();
      }
    }
    sync();
    if (!response.ok) {
      message("error", (response.data && response.data.error) || `HTTP ${response.status}`);
      return;
    }
    message("ok", `Saved ${response.data.name} (${formatTime(response.data.start)}–${formatTime(response.data.end)} of ${episodeTitle()}). It is selected in the rule form below: Check or scan to confirm it, then add it as a rule.`);
    await host.clipCreated(response.data.name);
  }

  // ----- Shell -----

  function fillEpisodes() {
    const select = $("clip-episode");
    select.replaceChildren(el("option", { value: "", text: state.episodes.length ? "Choose an episode…" : "No downloaded episodes" }),
      ...state.episodes.map((episode) => el("option", { value: episode.id, text: `${episode.title || episode.id}${episode.pub_date ? " · " + new Date(episode.pub_date).toLocaleDateString() : ""}` })));
    select.value = state.episodeID;
  }

  // setFeed resets the editor for a show and lists its downloaded episodes.
  function setFeed(feedID, episodes) {
    if (feedID !== state.feedID) {
      state.episodeID = "";
      state.nameTouched = false;
      $("clip-name").value = "";
      state.selection = null;
      state.total = 0;
      state.token++;
      state.detailToken++;
      resetPlayer();
      $("clip-wave").replaceChildren();
      updateScrollbar();
      message("", "");
    }
    state.feedID = feedID;
    state.episodes = episodes;
    if (!episodes.some((e) => e.id === state.episodeID)) state.episodeID = "";
    fillEpisodes();
    sync();
  }

  // open selects an episode and brings the editor into view.
  function open(episodeID) {
    state.episodeID = episodeID;
    $("clip-episode").value = episodeID;
    $("clip-editor").scrollIntoView({ block: "start", behavior: "smooth" });
    loadOverview();
  }

  let wired = false;
  function wire(hooks) {
    host = hooks;
    if (wired) return;
    wired = true;
    const wave = $("clip-wave");
    wave.setAttribute("viewBox", `0 0 ${WIDTH} ${HEIGHT}`);
    wave.addEventListener("pointerdown", onPointerDown);
    wave.addEventListener("pointermove", onPointerMove);
    wave.addEventListener("pointerup", onPointerUp);
    wave.addEventListener("pointercancel", onPointerUp);
    wave.addEventListener("pointerleave", () => { if (!state.drag) { state.hover = null; draw(); } });
    wave.addEventListener("wheel", onWheel, { passive: false });

    const thumb = $("clip-thumb");
    thumb.addEventListener("pointerdown", onThumbDown);
    thumb.addEventListener("pointermove", onThumbMove);
    thumb.addEventListener("pointerup", onThumbUp);
    thumb.addEventListener("pointercancel", onThumbUp);
    thumb.addEventListener("keydown", onThumbKey);
    $("clip-track").addEventListener("pointerdown", onTrackDown);
    $("clip-pan-left").addEventListener("click", () => panBy(-span() * 0.5));
    $("clip-pan-right").addEventListener("click", () => panBy(span() * 0.5));

    const player = audio();
    player.addEventListener("play", () => {
      $("clip-toggle").textContent = "⏸ Pause";
      if (host && host.pauseOthers) host.pauseOthers();
      startFrames();
    });
    player.addEventListener("pause", () => {
      $("clip-toggle").textContent = "▶ Play";
      state.playhead = player.currentTime;
      stopFrames();
      updateClock();
      movePlayhead();
    });
    player.addEventListener("ended", () => { state.stopAt = null; });
    player.addEventListener("seeked", () => { if (player.paused) { state.playhead = player.currentTime; updateClock(); movePlayhead(); } });
    player.addEventListener("error", () => { if (player.getAttribute("src")) reportPlayError(); });
    $("clip-toggle").addEventListener("click", toggle);
    $("clip-back").addEventListener("click", () => jump(-1));
    $("clip-fwd").addEventListener("click", () => jump(1));
    $("clip-step").addEventListener("change", updateStepLabels);
    $("clip-set-start").addEventListener("click", () => markFromPlayhead("start"));
    $("clip-set-end").addEventListener("click", () => markFromPlayhead("end"));
    $("clip-editor").addEventListener("keydown", onKey);
    updateStepLabels();

    $("clip-episode").addEventListener("change", (event) => { state.episodeID = event.target.value; loadOverview(); });
    $("clip-start").addEventListener("change", () => onTimeInput("start"));
    $("clip-end").addEventListener("change", () => onTimeInput("end"));
    for (const input of [$("clip-start"), $("clip-end")]) {
      input.addEventListener("keydown", (event) => { if (event.key === "Enter") input.blur(); });
    }
    for (const button of document.querySelectorAll("[data-nudge]")) {
      button.addEventListener("click", () => nudge(button.dataset.edge, Number(button.dataset.nudge)));
    }
    $("clip-name").addEventListener("input", () => { state.nameTouched = true; sync(); });
    $("clip-play").addEventListener("click", playSelection);
    $("clip-create").addEventListener("click", createClip);
    $("clip-zoom-sel").addEventListener("click", zoomToSelection);
    $("clip-zoom-out").addEventListener("click", zoomOut);
    $("clip-whole").addEventListener("click", showWhole);
  }

  return { wire, setFeed, open, pause, formatTime, parseTime };
})();
