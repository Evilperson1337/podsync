---
id: P4-6g
title: Publishing Studio workspace
phase: 4
status: closed
assignee: josh
depends_on: P4-6b, P4-6c, P4-6e
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Publishing Studio workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-publishing-v3.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-publishing-v3-overview.png, -workspace.png)
- Old screen it replaces: the Overview tab as a whole, together with Library and Podcast details

## Data

Everything the three workspaces it ties together already use. Add endpoints only for what the handoff shows and no API serves.

## Acceptance criteria

- The studio gathers one feed's overview: publication status, recent episodes, operations in flight, and entry points to configuration, episodes and processing.
- It reuses the components and states of the earlier workspaces; no state is drawn by the studio itself.
- It is administrator-only; a listener gets the `permission` state in the page and 403 from the server.
- When this and Library, Podcast details and Feed configuration have passed the shared checks, the old Overview and Feeds tabs are removed.
- Meets every shared check in `P4-6-phase4-workspaces.md`.

## Result

- **Studio** (`services/webui/studio.js`). `/app/publishing/<feed ID>` is one feed's studio, administrator only: publication status (last update with its time and failure, episode counts by state, Premium-waiting count, schedule in words, next run), In production (the feed's queued and running updates and signature jobs, from `GET /api/v1/operations`, with progress), the five newest episodes in `ps-episode-table` with Play, and "Work on this feed" links to Feed configuration, Podcast details (episodes) and audio processing. Update now is built only for administrators and follows the update through `operations.track`. `/app/publishing` (the sidebar entry) lists every feed with its status and links to its studio. Podcast details gained an "Open studio" link. An unknown feed is the shared `empty` state with a way back. Failures, offline, loading and empty all go through `fromOutcome`, `stateOf` and the shared renderer. No endpoint is new: it reads the Library, `GET /api/feeds/{id}/episodes` and the operations list. No new component.
- **Old tabs removed** (`services/admin/ui`). The Overview and Feeds tabs, `manage.js`, the global search (it only filtered the Overview's cards) and the Ctrl K shortcut are gone. The current interface opens on Activity, and the feed and episode detail views, reached from Activity, Storage and Logs, still work. The Rumble session panel and its cookie upload moved to the top of Activity, so no feature is lost. `/#signatures` opens audio processing (when signatures are enabled), for the studio's Processing link. `docs/admin.md` and `docs/rumble.md` are updated.
- **Defect fixed.** A failure message with no final full stop ran into the sentence after it ("try again later Your password was not changed."). `state-view.js` now ends the reason with a full stop; `account_test.js` checks it.
- **Tests.** JS: 442 pass (`studio_test.js` 14, `routes_test.js` 2 new, `account_test.js` changed). Go: `TestShellOnlyForAppPaths` and `TestAppPathsGetTheShell` gain the studio's addresses; the listener `403` is `TestAppNeedsAnAdministrator`. `go fmt` changes nothing, `golangci-lint run` reports 0 issues, `make test` and `go test -race ./services/admin/... ./services/webui/...` pass.

**Browser run** against the built binary in headless Brave, driven over CDP (scratch scripts, outside the repository), with a seeded feed of 20 episodes. 37 checks pass and the console shows no errors or CSP violations. `/app/publishing`, a feed's studio and its episodes API answered `401` without sign-in. The deep link opened the studio after sign-in, the sidebar kept Publishing Studio current, and Configuration, Back, Episodes and "Open studio" navigated by encoded IDs. Update now put "Update Morning News" in the operation center. The player stayed in place across the studio. An unknown feed showed "Feed not found". There was no horizontal scroll at 1440, 1024, 768 and 390. With reduced motion emulated, Tab went through the back link, Update now, RSS, the episode titles and Play in reading order. The address, page text, local and session storage held no secret. In the current interface the sidebar no longer has Overview or Feeds, and Activity shows the feeds with the Rumble panel. Screenshots: `p46g-studio-1440.png`, `-1024`, `-768`, `-390`, `p46g-studio-updating-1440.png`, `p46g-rack-1440.png`, `p46g-notfound-1440.png`, `p46g-old-activity.png`.

Differences from the design (`podsync-publishing-v3-*.png`):

- The studio sits in the P4-1 shell, not the prototype's top bar, "Overview / Library / Studio / Activity / Settings" navigation, "+ Add feed" button and footer.
- The design's feed rack beside the studio is its own page (`/app/publishing`), so the studio has the full width; the rack shows each feed's status instead of the prototype's job text.
- "Current production / Signal path" (Discovery, Download, Process, Metadata, Publish with a percentage) is illustrative: the server reports an operation's state and progress, not its stages. The studio shows the real operation with `ps-progress`.
- The feed inspector's retention, audio quality, SponsorBlock and RSS overlay values are not shown; they live in Feed configuration, one link away. The inspector shows schedule and next run instead.
- The tabs Overview, Episodes, Configuration, Processing, Access and History are links in "Work on this feed", since each target is its own page. Access and History have no workspace yet.
- Recent episodes are real episodes with date, length, status and Play, not "Latest / Previous / Earlier episode".

Old screen coverage. The Overview's feed list, cards, counts, last result, search by title, Update now and opening a feed are covered by the Library, Podcast details and this studio (P4-6a, P4-6b). Adding and editing feeds are P4-6d and P4-6e. Not built:

- Overview totals (published and errored episode counts across feeds), the config path, "Updated HH:MM" and the Overview's own health line: dropped. The top bar's health indicator stays in the current interface.
- Searching feeds by schedule or address from a global box: the Library searches title, ID, source and author.
- Removing a feed (the Feeds tab's Remove): P7-5, through P4-6e. It remains possible in the settings editor.
- The Rumble session panel and cookie upload in the new interface: not built. It works in the current interface's Activity tab; a new-interface home for it has no ticket yet.
- Removing the old First-run setup view: left in place, since the new setup runs beside it and the scope was the two tabs.

Not done:

- The sign-in redirect leaves focus on the page rather than the heading on a full page load, as on Podcast details; the router moves focus on in-app navigation only.
- `/#signatures` needs signatures to be enabled; otherwise the current interface opens on Activity.
- A listener's `403` on the studio was not checked in a browser, because the admin server refuses listener sign-in; `TestAppNeedsAnAdministrator` covers it.
