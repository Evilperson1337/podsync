---
id: P4-5
title: Shell-level player that persists across navigation
phase: 4
status: closed
assignee: josh
depends_on: P4-1
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.5
---

## Goal

Keep playback going while a user moves around the app, as decided in `0015`.

## Acceptance criteria

- The player is part of the shell and persists across every screen for any signed-in user.
- It pauses and clears protected presentation when the session expires.

## Result

Done. Status: closed.

What was built:

- **Player** (`ps-player`, `services/webui/components/player.js`): one native `<audio>`, built once and never re-rendered, with a Play/Pause button named for the action it takes, a Seek slider named "Seek" whose `aria-valuetext` reads "1:05 of 42:10", elapsed and total time, and Close ("Close player"). The arrow keys on the slider skip 5 seconds from the playback position; the slider's own 1-second steps barely moved a long episode. `load({title, subtitle, src, at})` starts at `at` once the length is known, and loading the same address again starts over (Retry). `clear()` pauses, removes `src` and calls `load()` to stop the download, and leaves no title, subtitle, address or position in the page. The player hides itself with nothing loaded, and the shell's player region and its landmark go with it. Its catalogue entry came first (`docs/ui/components.md`): the handoff lists no player, but phase 4's persistent player needs one.
- **Controller** (`services/webui/playback.js`): `createPlayback({player, api, view})` exposes `play({feedId, episodeId, title, subtitle})`, `stop()` and `current`. Media comes only from `GET /api/feeds/{id}/episodes/{episode}/media`, both IDs encoded. Another episode replaces the current one. The Media Session gets the title, the subtitle as artist, and play, pause and 10-second skip handlers, all withdrawn on stop. On `ps-session-expired` it stops, forgets everything, and announces "Playback stopped because your session expired." once, only when something was loaded. A media error asks `/api/me`: a `401` ends the session through the usual path, and any other answer draws a failure in the player through the shared renderer, with Try again from the same position.
- **Shell**: `app.js` creates the player once in the shell's player region. Close returns focus to the stage. Sign out calls `stop()` before deleting the session. Signing in again resumes nothing. The player is a row of the shell's column, so the stage shrinks instead of being covered. At 850px and below it is two rows: Play/Pause, the truncated title and Close, then the seek bar and the time. A toast rises above the player while it shows.
- **Trigger** (`services/webui/episode-play.js`): the Episode details placeholder looks the episode up with `GET /api/feeds/{id}/episodes` and shows its real title and Play. Play is disabled, with the reason linked by `aria-describedby`, when the media is not downloaded. An unknown episode, a failed lookup (with Retry) and a lost connection are drawn by the shared renderer. The subtitle is the feed ID, because the new interface has no feed-title lookup yet.
- **Server fix** (`services/admin/auth.go`): a media element cannot send `X-Podsync-Admin`, so when the session ended mid-episode the next range got a Basic challenge, and the browser raised its own password prompt over the page (seen in the browser run as an auth challenge). `wantsChallenge` now withholds the challenge for a request with `Range` or with `Sec-Fetch-Dest` of `audio`, `video` or `track`. `Range` covers plain-HTTP origins, where browsers send no fetch metadata. Range seeking (`206`), `HEAD` and the `401` itself needed no change.
- **Docs**: `docs/ui/components.md` (player), `docs/ui/states.md` (what the player does on expiry and on a media error), `docs/admin.md` (Play and the player; ranged requests get no Basic challenge).

Tests:

- JS: `player_test.js` (9), `playback_test.js` (12), `episode-play_test.js` (6), and an `<audio>` stand-in in the fake DOM with its own test. `node --test` runs 215 UI tests, all passing. Mutating the controller (no Media Session cleanup, announce always, no ID encoding, Retry from 0, pause instead of clear) fails the tests.
- Go: `TestPasswordAuthNoChallengeForMedia` (ranged, audio and video requests get no challenge; a navigation and a bare request still do). It failed before the fix.
- **Browser run** against the built binary in headless Brave (Chromium), with one feed seeded by a throwaway tool: a downloaded two-hour, 170 MB MP3 episode whose ID needs encoding (`ep 1`), and one episode not downloaded. 45 checks, all passed. A real click on Play started the audio (`206` to `bytes=0-`), with the title, Pause and the Media Session set. Real clicks on Library, Account and Add feed kept the same `<audio>` playing, its `currentTime` rising about 1.2 s across each 1.2 s wait. A seek to 1:30:00 fetched `bytes=129597440-`, answered `206`, and playback went on from there. Space on the focused toggle paused and played, with a visible focus ring. Two ArrowRight presses skipped 10 s. After `DELETE /api/v1/session` and a nav click, the stage showed Session expired, the audio was paused with no `src`, the title, `ep%201` and `/media` were gone from the DOM, the player was hidden, the Media Session was cleared, the announcement was made, and no further media request went out. Signing in again and Continue resumed nothing. With the session deleted mid-episode, a seek far ahead got a `401` on the media range, with no auth prompt after the fix (one before it), and led to the expired state with everything cleared. Sign out, with its DELETE held back, had already stopped playback. With the media file removed mid-episode, the failure showed in the player after one `/api/me`. After the file was put back, Try again resumed at the same position (6600.0 s, then 6601.2 s). At 390 there was no horizontal scroll, the title truncated, Close was on screen, the seek bar spanned the row, the stage ended where the 75 px player began, and a toast sat above the player. At 1440 the stage ended at the 54 px player. There were no console errors or CSP violations; the only errors logged were the missing `favicon.ico`, which the base has too, and the media `404` the failure check caused. Screenshots were checked at 1440 and 390.

`make test` passes. `golangci-lint run` reports 0 issues.

Not done:

1. **Listeners cannot play yet.** The player is in the shell for every role, but the new interface and the media route are only on the admin server, which needs an administrator. The listener server mounts the interface in a later phase, and it needs a listener media route then.
2. **The subtitle is the feed ID.** The new interface has no feed-title lookup; P4-6's workspaces load feeds and can pass the title.
3. **A full page load stops playback.** Navigation inside the app keeps playing; a reload is a new page.
