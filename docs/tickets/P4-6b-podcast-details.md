---
id: P4-6b
title: Podcast details workspace
phase: 4
status: closed
assignee: josh
depends_on: P4-6a
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Podcast details workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-details-v2.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-details-v2.png, -listener.png, -mobile.png, -player.png)
- Old screen it replaces: per-feed rows in `ui/feeds.js` and `ui/manage.js`

## Data

`GET /api/status` (feed), `GET /api/feeds/{id}/episodes`, `POST /api/feeds/{id}/update` (already tracked as an operation by P4-4).

## Acceptance criteria

- The page shows the feed's artwork, title, source, schedule, last result and episode table (`ps-episode-table`), from the real API.
- Update now starts an operation and shows it in the operation center; a failure shows its safe message and Retry.
- An unknown feed ID shows a not-found state, never an empty page.
- Opening an episode goes to Episode details by stable episode ID.
- Meets every shared check in `P4-6-phase4-workspaces.md`.

## Result

Done. Status: closed.

What was built:

- **Podcast details** (`services/webui/podcast.js`, at `/app/feeds/:feedId`): a back link to the Library; the header with artwork (the artwork route), the eyebrow, title, author, "category · format · provider", episode counts by state, the last result ("Last update: Failed <time> · <message>", "Last update: Succeeded <time>" or "Not updated yet."), the update queued or running for this feed from `GET /api/v1/operations` (status label and `ps-progress`), and Update now and Edit settings; **Episodes**, a `ps-episode-table` with search, a Status `ps-filter-chips` group (each state with its count), Newest first or Oldest first, a count, and 50 episodes at a time with "Show N more"; and **Source & distribution**: the provider with "Visit source" (new tab, `rel="noopener noreferrer"`) and the address, the feed format, the RSS address with Copy, the schedule in words, the next scheduled update, and the Audiobookshelf folder when the feed exports there.
- **Address**: `?q=&status=&sort=oldest` (newest first is the default and is left out). Reload, Back and Forward keep them. Changing them starts again from the first 50.
- **Back to the Library**: `app.js` keeps the Library's query for the tab (`sessionStorage`, cleared on sign-out) and passes the page `back`, so the back link and "Go to the Library" land on the Library as it was left, after a reload too. Browser Back works as before.
- **States**, all through `fromOutcome` or `stateOf` and the shared renderer: `loading` (skeleton); an unknown feed (episodes `404`, or an ID the Library does not list) is `empty` with the heading "Podcast not found" in the page, a message naming the ID, and Go to the Library; a feed with no episodes is `empty` in the episode area ("No episodes yet"; an administrator is told the first update may still be running and gets Update now); no match is `search`, with the query and chips kept until Clear filters; `failure` with the reference and Try again; a lost connection on the first load is a `failure`, and after loading it keeps the page, labelled stale, with the `offline` banner. `401` is left to the shell.
- **Update now** (moved from the placeholder in `app.js`): `POST /api/feeds/{id}/update`; the `202` goes to `operations.track` with the label "Update <title>" and the request as Retry, the header shows the update at once and then as the registry reports it, and the page reloads when an operation ends (`operations.onFinish`) and when the tab is shown again. A refused request shows its message beside the button.
- **Play**: each downloaded episode's Play uses the shell player with the episode's title and the feed's title. Play is disabled for other episodes, with "Not downloaded yet" beside it.
- **Copy**: Copy puts the RSS address on the clipboard and announces "RSS address copied." If the browser refuses, it announces the failure and selects the address for copying by hand.
- **Role**: administrator-only elements are Update now, Edit settings, and the Update now action of the empty state (`admin` in `mountPodcast`). The rest is for every role.
- **Schedule in words** (`services/webui/schedule.js`): `@every` periods, cron descriptors, every N minutes or hours, and set times on every day or on some weekdays ("Every Monday to Friday at 06:00 and 18:00 server time"). Anything else reads "On a custom schedule: <spec>".
- **Episode table** (`ps-episode-table`, catalogue updated first): each title is a link to `href`, which the screen builds with `href()`, in place of the unused `ps-open-episode` button; a Listen column holds Play ("Play <title>"), which emits `ps-play-episode`, disabled with a visible reason when the episode is not playable.
- **API** (`docs/admin.md`): `GET /api/v1/library` gains `rss_url` (the feed's RSS document under `server.hostname`, from the new `feed.XMLURL`, which OPML now uses too), `audiobookshelf` and `premium_skipped`. `GET /api/feeds/{id}/episodes` already had every field the table needs, so it is unchanged. No new route.
- **Pattern**: `docs/ui/workspaces.md` now covers `playback`, `back`, the not-found state for one item, and paging long lists.

Tests:

- Go: `TestXMLURL`; `TestLibraryEndpoint` checks `rss_url`, `audiobookshelf` and `premium_skipped`; `TestAdminRuntimeFeeds` checks the RSS address with and without a hostname. The routes the page uses are already in `TestEveryAdminRouteIsAuthorized`. `go test -race` passes for `services/admin`, `pkg/feed` and `cmd/podsync`.
- JS: `podcast_test.js` (27) covers the filter round trip, search, status and sort, the chips' counts, the active update, every state, the not-found cases, links by encoded ID, Play enabled and disabled, the roles, Update now with a fake tracker (accepted, shown, reload on finish) and refused, an update already running, Copy succeeding and failing, the Audiobookshelf and Premium rows, paging with focus and announcement, refresh and unmount. `schedule_test.js` (3) covers the schedule words. `episode-table_test.js` has 6 tests (was 5). `node --test` runs 276 UI tests.
- **Browser run** against the built binary in headless Brave (`p46bdrive.mjs` in the session scratchpad), with feed `news.daily` (320 episodes: published, failed, new, downloading, removed, and the newest, "ep 1", downloaded with media), `quiet` (never synced) and `talk` (Rumble). A proxy that held connections kept an update running. 68 checks passed: 1440, 1024, 768 and 390 with no horizontal scroll and the table stacked at 768 and 390; Status chip, sort and search in the address, kept after reload; Back to the filtered Library and Forward to the filtered page; the back link after a reload; a deep link to `news%2Edaily` and to `episodes/ep%201` after reload; Show more with focus and announcement; Play, then the Library and back, still playing, and no horizontal scroll at 390 with the player; not found, empty, search, a faked 500 with `corr-p46b`, offline and stale; reduced motion; Copy succeeding and refused, both announced; keyboard only, with every focused control ringed; Update now shown as Running on the page and in the operation center, then one reload when it failed, with Retry in the operation center. `/app/feeds/news%2Edaily`, `/api/v1/library`, `/api/feeds/news.daily/episodes`, `/api/v1/operations` and the update `POST` answer `401` without sign-in. No console errors and no CSP violations from the page (the only exceptions came from Brave's built-in extension).

`make test` passes. `golangci-lint run` reports 0 issues.

Differences from the approved design (`podsync-details-v2`), and why:

1. **Shell**: the design has a top bar; the page sits in the P4-1 shell with the sidebar (a select at 850 px and below). The back link reads "← Library", the section's name.
2. **Header actions**: the design shows Subscribe via RSS, Following and Open Studio. An administrator gets Update now and Edit settings, as the ticket asks. The RSS address moved to Source & distribution as text with Copy, since it is an address to paste into a podcast app. Following is not built (see below).
3. **Header facts**: the design has no schedule, results or counts in the header. This adds the episode counts by state, the last result, and the running update, which the ticket asks for. The schedule and next update are in Source & distribution with the other settings.
4. **Description**: the design shows the podcast's description under the author. The Library payload has no description, and adding one grows every Library load for one line here. Not shown.
5. **Episodes**: the design has a "Latest release" card and an "Earlier episodes" list with descriptions and "Details ↗". This uses `ps-episode-table`, as the ticket asks: title (a link to Episode details), date, duration, status and Play for every row, with a Status filter, a count and paging. Episode descriptions are not in the episodes API; Episode details (P4-6c) shows them.
6. **Sort** has a visible "Sort" label; the design's select has none.
7. **Directory indexing** ("Excluded") and **Your collection** are not shown: `private_feed` is not in the Library payload, and it is a setting for Feed configuration (P4-6e); Your collection explains Following.
8. **Artwork**: real artwork or the component's placeholder, not the generated cover. The ring illustration behind the header is not drawn.
9. **Footer** ("Podcast Details V2 concept…"): dropped, since it describes the prototype.
10. **Narrow widths**: at 1200 px and below Source & distribution goes under the episodes (the design does this at 800). At 850 px and below the table stacks, one labelled block per episode, where the design's rows keep Play to the left of the title.

Old per-feed features (`ui/feeds.js` feed view and feed list, `ui/manage.js` rows, `ui/app.js` dashboard rows) that Podcast details now covers: title, provider, source address, schedule in words, format, episode total and counts by state, next run, the last result with its time and message, Update now, Edit settings (a link to Feed configuration), the episode list with title, date, length and status opening the episode, the Audiobookshelf folder and linked count, and the Premium-skipped count. The feed ID is in the address and the RSS address.

Not built:

1. **Following, Preview as listener, and the listener's personal RSS address**: these need listener accounts on the listener server. Owner: the phase 6 listener server ("Open item: listener variants" in P4-6).
2. **Feed configuration**: Edit settings links to `/app/feeds/:feedId/settings`, which shows its placeholder until P4-6e builds it.
3. **Episode size** (the old feed view's Size column): P4-6c (Episode details, with the episode's files).
4. **Removing a feed** (the old Feeds tab's Remove): P7-5 (Feed deletion), through P4-6e.
5. **Old screens**: the old Overview and Feeds tabs stay until Library, Details, Studio and Configuration pass (P4-6g removes them).

Not done:

1. **Only updates started from the interface show as running.** Scheduled updates are not operations in the registry (P4-8), so a scheduled run does not show in the header.
2. **The RSS address is the configured `server.hostname`**, which defaults to `http://localhost:<port>`. A server left on the default shows that address.
3. **The operation center labels an update by feed ID** ("Update talk") once it reads the server's record, which names it so; the page's own label uses the title. This is P4-4 behaviour and is unchanged here.

