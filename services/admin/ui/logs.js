"use strict";

// Logs page: processing reports (what each skip source found and what was cut for every processed
// episode) and the raw log with search, filters and live following. Built with DOM APIs and
// textContent only, like app.js, whose el/api helpers it uses.
window.PodsyncLogs = (() => {
  const FOLLOW_MS = 2000;
  const REPORT_REFRESH_MS = 10000;
  const MAX_ROWS = 3000;
  const PAGE = 500;
  const LEVEL_ORDER = { panic: 0, fatal: 1, error: 2, warning: 3, info: 4, debug: 5, trace: 6 };
  const HEADLINE_FIELDS = ["feed_id", "episode_id", "error"];

  const state = {
    tab: "reports", feeds: [], timer: null, reportTimer: null, loadedFeeds: false,
    newest: 0, oldest: 0, more: false, rows: 0, busy: false, token: 0,
  };

  const $ = (id) => document.getElementById(id);

  // ----- Shared -----

  function stopTimers() {
    clearTimeout(state.timer);
    clearTimeout(state.reportTimer);
    state.timer = state.reportTimer = null;
  }

  async function loadFeeds() {
    if (state.loadedFeeds) return;
    try {
      state.feeds = ((await api("api/status")).feeds || []).map((f) => f.id);
      state.loadedFeeds = true;
    } catch (err) { /* The filters just stay unpopulated. */ }
    for (const id of ["reports-feed", "log-feed"]) {
      const select = $(id);
      const current = select.value;
      select.replaceChildren(el("option", { value: "", text: "All feeds" }), ...state.feeds.map((feed) => el("option", { value: feed, text: feed })));
      select.value = current;
    }
  }

  // highlight splits text around case-insensitive matches of needle so they can be marked.
  function highlight(text, needle) {
    if (!needle) return [text];
    const nodes = [];
    const lower = text.toLowerCase();
    const wanted = needle.toLowerCase();
    let from = 0;
    for (let at = lower.indexOf(wanted); at >= 0; at = lower.indexOf(wanted, from)) {
      if (at > from) nodes.push(text.slice(from, at));
      nodes.push(el("mark", { text: text.slice(at, at + wanted.length) }));
      from = at + wanted.length;
    }
    if (from < text.length) nodes.push(text.slice(from));
    return nodes;
  }

  function debounce(fn, ms) {
    let timer = null;
    return (...args) => { clearTimeout(timer); timer = setTimeout(() => fn(...args), ms); };
  }

  // ----- Reports -----

  function clock(seconds) {
    const total = Math.round(seconds);
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const s = String(total % 60).padStart(2, "0");
    return h ? `${h}:${String(m).padStart(2, "0")}:${s}` : `${m}:${s}`;
  }

  const OUTCOME = {
    cut: ["chip ok", (r) => `Cut ${clock(Math.max(0, r.original_seconds - r.final_seconds))}`],
    none: ["chip", () => "Nothing cut"],
    problem: ["chip bad", () => "Problem"],
  };
  const MARK = { ok: "✓", info: "•", warn: "!" };

  function reportCard(report, needle) {
    const [chipClass, label] = OUTCOME[report.outcome] || ["chip", () => report.outcome];
    const open = el("button", { class: "text-link", type: "button" }, highlight(report.title || report.episode_id, needle));
    open.addEventListener("click", () => showView("episode", "logs", { feedId: report.feed_id, episodeId: report.episode_id }));
    return el("article", { class: "report" }, [
      el("div", { class: "report-head" }, [
        el("span", { class: chipClass, text: label(report) }),
        open,
        el("code", { class: "muted small" }, highlight(report.file, needle)),
        el("span", { class: "chip" }, [report.feed_id]),
        el("span", { class: "muted small report-time", title: exact(report.at), text: relative(report.at) }),
      ]),
      el("ul", { class: "report-lines" }, report.lines.map((line) => el("li", { class: `tone-${line.tone}` }, [
        el("span", { class: "mark", text: MARK[line.tone] || "•" }),
        el("span", {}, highlight(line.text, needle)),
      ]))),
    ]);
  }

  async function loadReports() {
    const list = $("reports-list");
    const params = new URLSearchParams({ limit: "200" });
    if ($("reports-feed").value) params.set("feed", $("reports-feed").value);
    if ($("reports-outcome").value) params.set("outcome", $("reports-outcome").value);
    const needle = $("reports-q").value.trim();
    if (needle) params.set("q", needle);
    const token = ++state.token;
    try {
      const data = await api(`api/reports?${params}`);
      if (token !== state.token) return;
      $("reports-count").textContent = data.total ? `Showing ${data.reports.length} of ${data.total}` : "";
      if (!data.reports.length) {
        list.replaceChildren(el("p", { class: "muted", text: needle || $("reports-feed").value || $("reports-outcome").value
          ? "No reports match these filters."
          : "No processing reports yet. A report is written each time an episode is downloaded or reprocessed with SponsorBlock, signature rules or silence shortening on." }));
        return;
      }
      list.replaceChildren(...data.reports.map((report) => reportCard(report, needle)));
    } catch (err) {
      if (token === state.token) list.replaceChildren(el("div", { class: "notice error", text: "Could not load reports: " + err.message }));
    }
  }

  function scheduleReports() {
    clearTimeout(state.reportTimer);
    state.reportTimer = null;
    if (state.tab === "reports" && $("reports-auto").checked) {
      state.reportTimer = setTimeout(async () => { if (!document.hidden) await loadReports(); scheduleReports(); }, REPORT_REFRESH_MS);
    }
  }

  // ----- Raw log -----

  function logParams(extra) {
    const params = new URLSearchParams();
    const level = $("log-level").value;
    if (level) params.set("level", level);
    if ($("log-q").value.trim()) params.set("q", $("log-q").value.trim());
    if ($("log-feed").value) params.set("feed", $("log-feed").value);
    for (const [key, value] of Object.entries(extra || {})) params.set(key, value);
    return params;
  }

  function stamp(iso) {
    const d = new Date(iso);
    const pad = (n, w = 2) => String(n).padStart(w, "0");
    return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}`;
  }

  function logRow(entry, needle) {
    const headline = HEADLINE_FIELDS.filter((key) => entry.fields && entry.fields[key]);
    const rest = Object.keys(entry.fields || {}).filter((key) => !HEADLINE_FIELDS.includes(key)).sort();
    const details = rest.length ? el("div", { class: "log-details", hidden: "" }, rest.map((key) => el("div", {}, [el("span", { class: "muted", text: key + " " }), el("span", {}, highlight(entry.fields[key], needle))]))) : null;
    const row = el("div", { class: `log-row level-${entry.level}`, "data-seq": String(entry.seq) }, [
      el("span", { class: "log-time", title: exact(entry.time), text: stamp(entry.time) }),
      el("span", { class: "log-level", text: entry.level === "warning" ? "WARN" : entry.level.toUpperCase() }),
      el("div", { class: "log-body" }, [
        el("span", { class: "log-message" }, highlight(entry.message, needle)),
        ...headline.map((key) => el("span", { class: "log-field", title: key }, [el("span", { class: "muted", text: key + "=" }), ...highlight(entry.fields[key], needle)])),
        rest.length ? el("span", { class: "log-more muted", text: ` +${rest.length}` }) : null,
        details,
      ]),
    ]);
    if (details) row.addEventListener("click", (event) => {
      if (window.getSelection().toString()) return; // Selecting text must not toggle the row.
      details.hidden = !details.hidden;
      row.classList.toggle("expanded", !details.hidden);
      event.stopPropagation();
    });
    return row;
  }

  function nearBottom(box) {
    return box.scrollHeight - box.scrollTop - box.clientHeight < 40;
  }

  function trimRows(box) {
    while (box.children.length > MAX_ROWS) box.removeChild(box.firstChild);
    state.rows = box.children.length;
  }

  function setStatus() {
    const parts = [`${state.rows} shown`];
    if (state.more) parts.push("older entries available");
    $("log-status").textContent = parts.join(" · ");
    $("log-older").hidden = !state.more;
  }

  // loadLog replaces the view with the newest matching entries.
  async function loadLog() {
    const box = $("log-rows");
    const token = ++state.token;
    try {
      const data = await api(`api/logs?${logParams({ limit: PAGE })}`);
      if (token !== state.token) return;
      const needle = $("log-q").value.trim();
      box.replaceChildren(...data.entries.map((entry) => logRow(entry, needle)));
      state.newest = data.newest;
      state.oldest = data.entries.length ? data.entries[0].seq : 0;
      state.more = data.more;
      state.rows = data.entries.length;
      if (!data.entries.length) box.append(el("p", { class: "muted log-empty", text: "No log entries match." }));
      box.scrollTop = box.scrollHeight;
      setStatus();
    } catch (err) {
      if (token === state.token) box.replaceChildren(el("div", { class: "notice error", text: "Could not load the log: " + err.message }));
    }
    scheduleFollow();
  }

  async function loadOlder() {
    const box = $("log-rows");
    if (!state.oldest || state.busy) return;
    state.busy = true;
    try {
      const data = await api(`api/logs?${logParams({ limit: PAGE, before: state.oldest })}`);
      const needle = $("log-q").value.trim();
      const before = box.scrollHeight - box.scrollTop;
      const fragment = data.entries.map((entry) => logRow(entry, needle));
      box.prepend(...fragment);
      box.scrollTop = box.scrollHeight - before; // Keep what was being read where it was.
      if (data.entries.length) state.oldest = data.entries[0].seq;
      state.more = data.more;
      state.rows = box.children.length;
      setStatus();
    } finally {
      state.busy = false;
    }
  }

  async function poll() {
    if (state.tab !== "log" || !$("log-follow").checked || document.hidden || state.busy) return;
    const box = $("log-rows");
    state.busy = true;
    try {
      const data = await api(`api/logs?${logParams({ since: state.newest, limit: 1000 })}`);
      state.newest = Math.max(state.newest, data.newest);
      if (data.entries.length) {
        const stick = nearBottom(box);
        const needle = $("log-q").value.trim();
        box.querySelector(".log-empty")?.remove();
        box.append(...data.entries.map((entry) => logRow(entry, needle)));
        trimRows(box);
        if (stick) box.scrollTop = box.scrollHeight;
        setStatus();
      }
    } catch (err) { /* A missed poll is retried on the next tick. */ } finally {
      state.busy = false;
    }
  }

  function scheduleFollow() {
    clearTimeout(state.timer);
    state.timer = null;
    if (state.tab === "log" && $("log-follow").checked) {
      state.timer = setTimeout(async () => { await poll(); scheduleFollow(); }, FOLLOW_MS);
    }
  }

  function download() {
    const params = logParams();
    window.location.href = `api/logs/download?${params}`;
  }

  // ----- Shell -----

  function setTab(tab) {
    state.tab = tab;
    $("logs-tab-reports").classList.toggle("active", tab === "reports");
    $("logs-tab-log").classList.toggle("active", tab === "log");
    $("logs-reports").hidden = tab !== "reports";
    $("logs-log").hidden = tab !== "log";
    stopTimers();
    if (tab === "reports") { loadReports(); scheduleReports(); } else { loadLog(); }
  }

  async function show() {
    await loadFeeds();
    setTab(state.tab);
  }

  function hide() {
    stopTimers();
  }

  document.addEventListener("DOMContentLoaded", () => {
    $("logs-tab-reports").addEventListener("click", () => setTab("reports"));
    $("logs-tab-log").addEventListener("click", () => setTab("log"));
    const reload = debounce(loadReports, 250);
    $("reports-q").addEventListener("input", reload);
    $("reports-feed").addEventListener("change", loadReports);
    $("reports-outcome").addEventListener("change", loadReports);
    $("reports-refresh").addEventListener("click", loadReports);
    $("reports-auto").addEventListener("change", scheduleReports);
    const reloadLog = debounce(loadLog, 250);
    $("log-q").addEventListener("input", reloadLog);
    $("log-level").addEventListener("change", loadLog);
    $("log-feed").addEventListener("change", loadLog);
    $("log-follow").addEventListener("change", () => { scheduleFollow(); if ($("log-follow").checked) poll(); });
    $("log-wrap").addEventListener("change", () => $("log-rows").classList.toggle("nowrap", !$("log-wrap").checked));
    $("log-older").addEventListener("click", loadOlder);
    $("log-download").addEventListener("click", download);
    $("log-clear").addEventListener("click", () => { $("log-rows").replaceChildren(); state.rows = 0; setStatus(); });
    document.addEventListener("visibilitychange", () => { if (!document.hidden && state.tab === "log") poll(); });
  });

  return { show, hide };
})();
