"use strict";

// Feed detail, Activity and Storage views. They are built from the status and episode APIs the
// dashboard already uses, with DOM APIs and textContent only, like app.js, whose helpers they share.
window.PodsyncViews = (() => {
  function duration(seconds) {
    if (!seconds) return "";
    const h = Math.floor(seconds / 3600);
    const m = Math.floor((seconds % 3600) / 60);
    const s = Math.floor(seconds % 60);
    const pad = (n) => String(n).padStart(2, "0");
    return h ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`;
  }

  function sizeLabel(bytes) {
    if (!bytes) return "0 B";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let value = bytes;
    let unit = 0;
    while (value >= 1024 && unit < units.length - 1) { value /= 1024; unit++; }
    return `${unit === 0 ? value : value.toFixed(1)} ${units[unit]}`;
  }

  function statusTone(status) {
    if (status === "error") return "bad";
    if (["downloading", "processing"].includes(status)) return "warn";
    if (["published", "downloaded", "stored"].includes(status)) return "ok";
    return "";
  }

  async function currentFeeds() {
    if (!lastStatus) await loadStatus();
    return (lastStatus && lastStatus.feeds) || [];
  }

  function table(headers, rows) {
    const body = el("tbody", {}, rows);
    return el("div", { class: "table-wrap" }, [
      el("table", { class: "feeds" }, [el("thead", {}, [el("tr", {}, headers.map((h) => el("th", { text: h })))]), body]),
    ]);
  }

  function emptyRow(columns, text) {
    return el("tr", {}, [el("td", { colspan: String(columns), class: "muted", text })]);
  }

  // ----- Feed detail -----

  async function showFeed(id) {
    const root = document.getElementById("feed-detail");
    root.replaceChildren(el("p", { class: "muted", text: "Loading…" }));
    const feeds = await currentFeeds();
    const feed = feeds.find((f) => f.id === id);
    if (!feed) {
      root.replaceChildren(el("div", { class: "notice error", text: `Feed ${id} is not configured.` }));
      return;
    }
    const provider = providerOf(feed.url);
    const edit = el("button", { class: "button primary", type: "button", text: "Edit settings" });
    edit.addEventListener("click", () => { showView("config"); if (window.PodsyncEditor) window.PodsyncEditor.focusFeed(feed.id); });
    const back = el("button", { class: "text-link", type: "button", text: "← All feeds" });
    back.addEventListener("click", () => showView("activity"));

    const total = Object.values(feed.episodes || {}).reduce((n, v) => n + v, 0);
    const episodesBox = el("div", {}, [el("p", { class: "muted", text: "Loading episodes…" })]);
    root.replaceChildren(
      el("div", { class: "crumbs" }, [back, el("span", { class: "muted", text: " / " + (feed.title || feed.id) })]),
      el("div", { class: "feed-hero" }, [
        el("div", {}, [
          el("h1", { text: feed.title || feed.id }),
          el("div", { class: "feed-card-provider" }, [el("span", { class: "provider-dot provider-" + provider.key }), provider.name, " · ", el("code", { text: feed.id })]),
          el("div", { class: "feed-url", text: feed.url }),
          el("div", { class: "feed-card-meta" }, [
            el("span", {}, ["◷ ", humanSchedule(feed.schedule)]),
            el("span", {}, ["▤ ", String(total), " episodes"]),
            feed.format ? el("span", {}, ["♪ ", feed.format]) : null,
            feed.next_run ? el("span", { title: exact(feed.next_run) }, ["Next run ", relative(feed.next_run)]) : null,
          ]),
        ]),
        el("div", { class: "feed-hero-actions" }, [updateNowButton(feed.id), edit]),
      ]),
      el("div", { class: "section" }, [el("h2", { text: "Last run" }), lastRun(feed), el("div", { style: "margin-top:10px" }, [episodeChips(feed.episodes || {})])]),
      el("div", { class: "section" }, [el("h2", { text: "Recent episodes" }), episodesBox]),
    );

    let data;
    try {
      data = await api(`api/feeds/${encodeURIComponent(id)}/episodes`);
    } catch (err) {
      episodesBox.replaceChildren(el("div", { class: "notice error", text: "Could not load episodes: " + err.message }));
      return;
    }
    const episodes = data.episodes || [];
    const rows = episodes.slice(0, 25).map((e) => el("tr", {}, [
      el("td", {}, [(() => { const open = el("button", { class: "text-link", type: "button", text: e.title || e.id }); open.addEventListener("click", () => showView("episode", "activity", { feedId: id, episodeId: e.id })); return open; })()]),
      el("td", { text: e.pub_date ? new Date(e.pub_date).toLocaleDateString() : "" }),
      el("td", { text: duration(e.duration) }),
      el("td", { text: e.downloaded ? sizeLabel(e.size) : "" }),
      el("td", {}, [el("span", { class: "chip " + statusTone(e.status), text: e.status })]),
    ]));
    episodesBox.replaceChildren(table(["Episode", "Published", "Length", "Size", "Status"], rows.length ? rows : [emptyRow(5, "No episodes yet.")]));
    if (episodes.length > 25) episodesBox.append(el("p", { class: "muted small", text: `Showing the newest 25 of ${episodes.length} episodes.` }));
  }

  // ----- Activity -----

  async function showActivity() {
    const root = document.getElementById("activity-body");
    const feeds = await currentFeeds();
    const stamp = (f) => Math.max(f.last_success_at ? Date.parse(f.last_success_at) : 0, f.last_failure_at ? Date.parse(f.last_failure_at) : 0);
    const rows = [...feeds].sort((a, b) => stamp(b) - stamp(a)).map((f) => {
      const open = el("button", { class: "text-link", type: "button", text: f.title || f.id });
      open.addEventListener("click", () => showView("feed", "activity", f.id));
      return el("tr", {}, [
        el("td", {}, [open, el("div", { class: "feed-id", text: providerOf(f.url).name })]),
        el("td", {}, [lastRun(f)]),
        el("td", { title: exact(f.next_run), text: f.next_run ? relative(f.next_run) : "Not scheduled" }),
        el("td", {}, [episodeChips(f.episodes || {})]),
      ]);
    });
    root.replaceChildren(table(["Feed", "Last run", "Next run", "Episodes"], rows.length ? rows : [emptyRow(4, "No feeds are configured yet.")]));
  }

  // ----- Storage -----

  async function showStorage() {
    const root = document.getElementById("storage-body");
    root.replaceChildren(el("p", { class: "muted", text: "Measuring…" }));
    const feeds = await currentFeeds();
    const usage = await Promise.all(feeds.map(async (f) => {
      try {
        const data = await api(`api/feeds/${encodeURIComponent(f.id)}/episodes`);
        const kept = (data.episodes || []).filter((e) => e.downloaded);
        return { feed: f, count: kept.length, bytes: kept.reduce((n, e) => n + (e.size || 0), 0) };
      } catch (err) {
        return { feed: f, count: 0, bytes: 0, error: err.message };
      }
    }));
    const total = usage.reduce((n, u) => n + u.bytes, 0);
    const files = usage.reduce((n, u) => n + u.count, 0);
    usage.sort((a, b) => b.bytes - a.bytes);
    const rows = usage.map((u) => el("tr", {}, [
      el("td", {}, [el("div", { class: "feed-title", text: u.feed.title || u.feed.id }), el("div", { class: "feed-id", text: providerOf(u.feed.url).name })]),
      el("td", { text: String(u.count) }),
      el("td", { text: u.error ? "Unavailable" : sizeLabel(u.bytes) }),
      el("td", {}, [el("div", { class: "meter", title: total ? `${((u.bytes / total) * 100).toFixed(1)}% of stored episodes` : "" }, [el("span", { style: `width:${total && u.bytes ? Math.max(2, (u.bytes / total) * 100) : 0}%` })])]),
    ]));
    root.replaceChildren(
      el("div", { class: "stats" }, [stat(sizeLabel(total), "Stored episodes"), stat(files, "Episode files"), stat(feeds.length, "Feeds")]),
      el("p", { class: "muted small", text: "Sizes are the episode files Podsync recorded when it downloaded them; they exclude feed artwork and the database." }),
      table(["Feed", "Files", "Size", "Share"], rows.length ? rows : [emptyRow(4, "No feeds are configured yet.")]),
    );
  }

  return { showFeed, showActivity, showStorage };
})();
