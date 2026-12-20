---
id: P4-6a
title: Library workspace
phase: 4
status: closed
assignee: josh
depends_on: P4-3, P4-4, P4-5
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Library workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-library-v3.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-library-v3.png, -listener.png, -mobile.png)
- Old screen it replaces: Overview and Feeds tabs (`ui/feeds.js`)

## Data

`GET /api/status` has each feed's id, title, schedule, last success and failure, and episode counts. Artwork and descriptions are gaps: check what `/api/status` and the feed config carry, add the smallest read endpoint that is missing, and record it in `docs/admin.md`.

## Acceptance criteria

- Library lists every feed as an artwork card (`ps-artwork-card`) with title, status (`ps-status-label`), episode counts and last update, from the real API.
- Search and filter chips (`ps-filter-chips`) narrow the list; no results shows the `search` state, an empty installation shows `empty`, a failed request shows `failure`.
- A card opens Podcast details by feed ID (`/app/feeds/:feedId`).
- Feed titles are available to the shell, so the player's subtitle (P4-5) shows the feed title instead of the feed ID.
- Meets every shared check in `P4-6-phase4-workspaces.md`.

## Result

Done. Status: closed.

What was built:

- **Library** (`services/webui/library.js`, at `/app/`): the header "On the air." with live counts (feeds in the collection, and feed updates running from `GET /api/v1/operations`); **Needs attention**, each feed whose newest result is a failure, with its message and time and a link to the feed; **In production**, each queued or running feed update with its status and progress; and **The collection**, every feed as an artwork card (`ps-artwork-card`) linking to `/app/feeds/:feedId` through `href()`, with category, format and source, a status (`ps-status-label`: Running or Queued while updating, else Failed, Succeeded or New), the episode count with failures, and the last update. Search (title, author, ID or source address), source and category chips (`ps-filter-chips`, shown when there are at least two choices) and sort (Title A–Z, Title Z–A, Author) live in the address as `?q=&source=&category=&sort=`, so reload, Back and Forward keep them. The result count is announced in the shell's polite live region after typing pauses, and focus stays where it was.
- **States**, all through `fromOutcome` or `stateOf` and the shared renderer: `loading` (skeleton); `empty` ("No feeds yet", with Add feed for an administrator only); `search` (query and filters kept until Clear filters, which puts focus in the search box); `failure` with the correlation ID and Try again; a lost connection on the first load is a `failure`; after loading it keeps the library, labels it stale ("Showing the library as of 1:24 PM. It may be out of date.") and shows the `offline` banner with Retry; a `401` is left to the shell. If the operations cannot be read, the In production section shows the failure and the rest still renders.
- **Refresh**: the Library reloads when an operation that `operations.js` follows ends (new `operations.onFinish`), and when the tab is shown again. It does not poll.
- **API** (`docs/admin.md`): `GET /api/v1/library` lists each feed with its display title (configured, else the source's, else the ID), author, category, source address, provider, format, schedule, results, episode counts and `artwork_url`. URLs in `last_failure` lose their query, since a failed request can quote an API key. A new endpoint, not more fields on `/api/status`: the new interface's contract lives under `/api/v1`, the server decides the display title once, and `/api/status` stays unchanged for the old screens. `GET /api/v1/feeds/{id}/artwork` serves the artwork from the same origin, as the CSP requires. Podsync never stored artwork: `cover_art` and the channel image are remote addresses. The admin server fetches the image itself (JPEG, PNG, GIF or WebP, read from the bytes and never SVG, at most 5 MB, never from a link-local, multicast or unspecified address), shares one fetch between concurrent requests, and keeps copies in memory for a day, 64 MB in all. A failed source is asked again after 10 minutes. `artwork_url` carries a version of the source, so a new `cover_art` is not hidden by the browser cache. A feed with no artwork, or whose artwork cannot be fetched, shows the card's placeholder. Operations now carry `feed_id` (feed updates and signature jobs), so an update is matched to its feed.
- **Feed titles for the shell** (`services/webui/feeds.js`): `load()` reads the library, and `title(feedId)` answers from a cache kept for a minute and replaced by every Library load. Concurrent lookups share one request, and a failed lookup gives the ID. Episode details uses it, so the player's subtitle and the Media Session artist are the feed's title.
- **Router**: a view may return `unmount()`, which the router calls when leaving it or stopping. `router.replace(search)` puts a view's own state in the address without a history entry or a redraw.
- **Pattern for the next workspaces**: `docs/ui/workspaces.md`. It covers the mount contract, `ctx`, loading and reporting outcomes, components, adding a route, and the shared-checks checklist. No new component: the Library composes catalogue components and native controls.

Tests:

- Go: `TestLibraryEndpoint` and `TestLibraryArtworkVersionFollowsCoverArt` cover titles, author, category, provider, URL, redaction, artwork addresses and ID encoding. The `TestArtwork*` tests (6) cover serving and caching, the stored channel image, a missing feed or artwork, path traversal, HTML, SVG, oversized and `file:` sources, forgetting a failure, 16 concurrent requests sharing one fetch, the cache budget, and refused addresses. `TestUpdateNowEndpoint` checks `feed_id`. `TestEveryAdminRouteIsAuthorized` covers both new routes: `401` without sign-in, `403` for a listener or no role. `go test -race` passes for `services/admin` and `pkg/operation`.
- JS: `library_test.js` (23) covers the filter round trip, search, sort, attention and in-production selection, every state, `href()` links, the announcement, focus, refresh and unmount. `feeds_test.js` (3) covers the title lookup. Episode details has one more test, the router two, and operations one. `node --test` runs 245 UI tests, all passing. Mutating the card link, the stale label, the announcement, the unmount guard and the empty state each fails a test.
- **Browser run** against the built binary in headless Brave, with five seeded feeds: YouTube, SoundCloud, Rumble, a YouTube playlist and Vimeo, in the News, Music and Arts categories. One feed has configured cover art and one a stored channel image, both served by a local image server. One feed has cover art that 404s, and one has none. One has a recorded failure that quotes a key, and one has a downloaded episode. A proxy that holds connections kept an update running. 51 checks, all passed. Artwork came from `/api/v1/feeds/{id}/artwork` at 600 px. The 404ing source and the feed without artwork showed placeholders. The key never reached the page. There is no horizontal scroll at 1440, 1024, 768 or 390 (6, 3, 4 and 2 grid columns). Typing "night" left one card, put `?q=night` in the address, and announced "1 of 5 feeds shown." with focus still in the search box. A category chip kept focus. The sort applied. Reload kept the search, filters and sort. A card opened `/app/feeds/news`. Back returned with the filters, and Forward and a reload of the deep link worked. "zzz" showed the search state, announced it and kept the filters. Clear filters kept the sort and focused the search box. A faked `500` showed the message and the reference `corr-p46a`, and Try again loaded. A faked empty list showed No feeds yet, and Add feed went to `/app/feeds/new`. With reduced motion emulated, the held loading skeleton had no animation. With the connection cut after loading, the library stayed and was labelled stale, the banner showed, and Retry connection cleared both. Update now on Talk Daily showed it in In production as Running and counted it in the header. When the update failed, the Library reloaded once, 13 s later, with no other library request. Keyboard only: the tab order runs from the skip link and the navigation through the attention link, search, sort, chips and cards. Every stop shows a focus ring, focus leaves the grid, Shift+Tab goes back, and Enter on a card opens it. Playing "ep 1" showed "Night Shift" as the player subtitle and the Media Session artist. Playback continued on the Library, with no horizontal scroll at 390 with the player. Without sign-in, `/api/v1/library` and the artwork route answer `401`. A listener cannot sign in to the admin server, so their requests also get `401`, and the Go test checks `403` for a listener session. There were no console errors or CSP violations. The only exceptions came from a Brave built-in extension. The expected network errors were the 404ing artwork (served as `503`), the first `/api/me` before sign-in, and the faked failures.

`make test` passes. `golangci-lint run` reports 0 issues.

Differences from the approved design (`podsync-library-v3`), and why:

1. **Shell**: the design has a top bar with Overview, Library, Studio, Activity and Settings, plus "+ Add feed". The page sits in the P4-1 shell, with the sidebar navigation (a select at 850 px and below) and Add feed as a section.
2. **Header**: the design's Library page says "THE COLLECTION / 02 · Podcast library." with a listener's lead. This header merges in the design's Overview ("On the air.", "Your sources, translated into podcasts.", the live counts), as the brief asked. The ring illustration behind it is not drawn, since it is decoration only.
3. **Needs attention**: the design has one notice card beside the header for one failed feed. Here it is a section that lists every failing feed with its message, and it is hidden when nothing fails.
4. **In production**: the design's job cards show illustrative stages ("Downloading audio · 64%") and "Open studio →". Here each row shows the operation's real state and progress (indeterminate when the server reports none) and links to the feed. It is hidden when nothing runs.
5. **Filters**: the design uses a source select and a single-choice category rail with "All categories". The ticket asks for `ps-filter-chips`, so both are multi-select chip groups with visible captions. None pressed means all. A Clear filters button shows while any filter is on.
6. **Sort**: the design's "Creator" is "Author", and the select has a visible "Sort" label.
7. **Cards**: the design shows generated illustrative covers with the title printed on them. Here a card shows real artwork or the component's plain placeholder with an initial. Below the title and author, the design shows "Category · Audio". This adds the source, a status, episode counts and the last update, as the acceptance criteria require. The design's "RSS ↗" and "Studio ↗" links are not on the cards (see Not built).
8. **Count line**: "15 of 15 podcasts" reads "5 of 5 feeds". "Feed" is the word the rest of the interface uses.
9. **Grid or list toggle** ("☷ List"): not built. The catalogue has no list layout for feeds, and the grid carries the same data.
10. **Footer** ("Library V3 concept · illustrative artwork…"): dropped, since it describes the prototype.
11. **Mobile** matches the design's two columns at 390. The sort sits under the search, and the chips wrap.

Old Overview and Feeds features (`ui/app.js`, `ui/feeds.js`, `ui/manage.js`) that the Library now covers: the feed list with title or ID, source, format, total and failed episode counts, the last result with its time and failure message, the Needs attention marker, the feed count, the failing-feed list, search (title, ID and source address, and now author), the empty installation with a way to add a feed, and opening a feed. The old screens stay until P4-6g removes them.

Not built:

1. **Following, "Following (3)", "Preview as listener" and "Export following · OPML"**: these need listener accounts on the listener server. Owner: the phase 6 listener server (see "Open item: listener variants" in P4-6).
2. **OPML of all feeds**: the public server serves it, and the admin server has no equivalent to link, so nothing links to it.
3. **Per-card Update now, schedule and next run, episode counts by every state, Audiobookshelf folder and linked count, Premium-skipped count, and the RSS address**: P4-6b (Podcast details). The feed route already has Update now.
4. **Edit settings**: P4-6e (Feed configuration). **Adding and deleting feeds** (Feeds tab): P4-6d (Add feed), and P7-5 for deletion.
5. **Overview totals (published episodes, episodes with errors), the Rumble session panel, the config path, "Updated HH:MM" and the health line, and the cards' "Studio ↗"**: P4-6g (Publishing Studio, which replaces the Overview as a whole).
6. **Search by schedule** (the old Overview matched schedule text): dropped. The schedule is not shown in the Library, and P4-6b shows it.

Not done:

1. **In production shows only updates started from the interface.** Scheduled updates are not operations in the registry, so the Library cannot see them, and the header counts only interface-started updates. No ticket owns registering scheduled runs as operations yet.
2. **Artwork is fetched by the admin server.** A `cover_art` on a LAN host works, but one that only the browser can reach, such as a host behind the browser's own VPN, shows the placeholder.
