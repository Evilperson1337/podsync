---
id: P4-6c
title: Episode details workspace
phase: 4
status: closed
assignee: josh
depends_on: P4-6b
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Episode details workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-episode-v2.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-episode-v2.png, -diagnostics.png, -listener.png, -mobile.png)
- Old screen it replaces: the episode view (`ui/episode.js`)

## Data

`GET /api/feeds/{id}/episodes` and the media route used by the player (P4-5). Diagnostics need the episode's state and failure reason; check what the episodes endpoint returns and add only what is missing.

## Acceptance criteria

- The page shows the episode's title, description, publication date, duration, status and, for administrators, diagnostics (state, failure reason, files), from the real API.
- Play uses the shell player (P4-5) with the real title and feed title; Play is disabled with a reason when the media is not downloaded. The placeholder's Play button is replaced.
- A missing episode shows not-found; an episode whose media is gone shows the right state.
- A deep link with an ID that needs encoding resolves after a reload.
- Meets every shared check in `P4-6-phase4-workspaces.md`.

## Result

Done. Status: closed.

What was built:

- **Episode details** (`services/webui/episode.js`, at `/app/feeds/:feedId/episodes/:episodeId`): "← Back to podcast"; the header with the feed's artwork (the artwork route), the eyebrow "<feed title> / Episode", the title, and "date · length · status" (`ps-status-label`); **Listen**, with Play and a line saying what it will do or why it cannot; **About this episode**, the show notes; links to the newer and older episode; and **Release details**: published date and time, length, media (format, size, and whether it is stored on this server), access level when the source reports one, and the provider with "Visit episode source" (new tab, `rel="noopener noreferrer"`).
- **API** (`docs/admin.md`): `GET /api/v1/feeds/{id}/episodes/{episode}` (`services/admin/episode_api.go`). The list (`GET /api/feeds/{id}/episodes`) has no description, link, failure or file fields, and adding them would grow every Podcast details load by every episode's show notes for one page here. The new route returns one episode with the list's fields plus `description` (the summary when there is none), `link`, `media_available` (the media route can serve the file), `newer` and `older` (in the list's newest-first order, ties by ID), and `diagnostics`. `404` says whether the feed or the episode is missing. Failure text and diagnostic details lose URL queries, by the Library's rule. The list route is unchanged.
- **Show notes** are untrusted: drawn as text only, one paragraph per blank-line block, line breaks kept, nothing parsed as markup and nothing linkified (`paragraphs`). The source link is drawn only for an `http` or `https` address (`sourceLink`).
- **Play** uses the shell player with the episode's title and the feed's title. The button follows the player (`playback.onChange`, new in `playback.js` with `pause`, `resume` and `playing`): Play, then Pause while this episode plays, Resume while it is paused, also when the player's own button or another page changed it, and Pause when the page opens on the episode already playing. Play is disabled, with the reason linked by `aria-describedby`, for "Not downloaded yet" (with "The last attempt to download it failed." after a failure), "Removed from storage" (status `cleaned`, with the clean-up explanation), and "Media file missing" (marked downloaded, but the media route has no file). Play and Pause are announced through the shell's polite region.
- **Back link**: `back-links.js` keeps the Library's filters and each podcast's episode filters for the tab (`sessionStorage`, cleared on sign-out), so "Back to podcast" and "Go to the podcast" land on the podcast page as it was left, after a reload too. It replaces the Library-only code in `app.js`; Podcast details now keeps its filters through it.
- **States**, all through `fromOutcome` or `stateOf` and the shared renderer: `loading` (skeleton); a feed the Library does not list is `empty` with "Podcast not found" and Go to the Library; a `404` for an episode of a listed feed is `empty` with "Episode not found" and Go to the podcast; `failure` with the reference and Try again; a lost connection on the first load is a `failure`, and after loading it keeps the page, labelled stale, with the `offline` banner. `401` is left to the shell. The page reloads when an operation ends and when the tab is shown again.
- **Role**: the Diagnostics disclosure is the only administrator-only element (`diagnostics()` in `episode.js`, built only for `administrator`; the API's `diagnostics` object is the matching field for a listener route to drop). It shows the state, the failure with its time, attempts, failure category, reason code, reason, decided by, details, the media file name and whether it is in storage, the Audiobookshelf link, last processed, metadata source and the episode ID. It is a native `<details>`, open when the episode failed. No new component.
- **Placeholder removed**: `episode-play.js` and its test are gone; Podcast details never used it. Its CSS went with it.
- **Pattern**: `docs/ui/workspaces.md` now covers following the player, `back` and `library` for a page two levels down, the two not-found cases, untrusted source text, and marking administrator-only elements.

Tests:

- Go: `TestEpisodeEndpoint` (fields, description fallback, neighbours both ends, an encoded ID, redacted failure and details, `media_available`), `TestEpisodeEndpointNotFound` (feed and episode), `TestEpisodeEndpointWithoutMediaRoutes`. `TestEveryAdminRouteIsAuthorized` covers the new route (401 without sign-in, 403 for a listener or no role). `go test -race ./services/admin/` passes.
- JS: `episode_test.js` (28) covers the length and size formats, paragraphs, safe source links, the unplayable reasons, loading and the loaded page from the encoded address, the back link and neighbour links by encoded ID, no neighbours, hostile show notes drawn inertly, no show notes, diagnostics open for a failure, closed otherwise, and absent for a listener, Play with the real player (Play, Pause, Resume, the player's own button, another episode, stop), the page opening on the playing episode, Play disabled for the three reasons, both not-found cases, failure with Retry, no connection, `401`, offline and back, reloads on operation end and visibility, and unmount. `back-links_test.js` (6) covers the round trip per podcast, the Library, non-list routes, values that are not a query string, sign-out, and refused storage. `playback_test.js` has 14 tests (was 12). `node --test` runs 305 UI tests.
- **Browser run** against the built binary in headless Brave (`p46cdrive.mjs` and `p46cstart.sh` in the session scratchpad), with `news.daily` seeded with 20 episodes: "ep 1" downloaded with media and show notes holding `<script>`, `<img onerror>` and a `javascript:` link; `n002` failed with a URL holding `key=SECRETKEY123` in its error and details; `n003` removed from storage; `n004` new. 60 checks passed: signed in on `/app/feeds/news%2Edaily?q=edition&sort=oldest` and opened "ep 1" from the table at `/app/feeds/news%2Edaily/episodes/ep%201`; heading, document title and focus; artwork, eyebrow, meta, media and the source link's `target` and `rel`; the show notes as three text-only paragraphs with no script, image or `javascript:` link; diagnostics closed; 1440, 1024, 768 and 390 with no horizontal scroll; the deep link after reload; the back link to the filtered podcast page and browser Back; Play with the real title and feed title, Pause after Play, Resume after the player's own Pause, the announcement, still playing on the Library and back on the episode with Pause shown, no horizontal scroll at 390 with the player; Older episode to `n002`, still playing, diagnostics open with the URL shown as `videos?…` and `SECRETKEY123` nowhere in the document, Play disabled "Not downloaded yet"; `n003` disabled "Removed from storage" with the explanation; Episode not found with Go to the podcast back to the filtered page; Podcast not found for `no%2Esuch`; a faked 500 with `corr-p46c` and Try again; reduced motion; offline, stale and back; keyboard only (back link, Play, Older episode, source link and Diagnostics in reading order, every focused control ringed, Enter plays, Space pauses, Enter opens Diagnostics); `/api/v1/feeds/news.daily/episodes/ep%201` and `/app/feeds/news%2Edaily/episodes/ep%201` answer `401` without sign-in. No console errors and no CSP violations from the page (the only exceptions came from Brave's built-in extension).

`make test` passes. `golangci-lint run` reports 0 issues.

Differences from the approved design (`podsync-episode-v2`), and why:

1. **Shell**: the design has a top bar; the page sits in the P4-1 shell with the sidebar (a select at 850 px and below).
2. **Listening desk**: the design has a waveform, seek bar, ±15/30 s, speed and volume inside the page. Play here hands the episode to the shell player (P4-5), as the ticket asks, so it keeps playing across navigation; the page shows Play, Pause or Resume and what the player is doing. The player has no speed, volume or skip buttons, and there is no waveform (the waveform belongs to the Cutting Room, P5-5).
3. **Meta line** ends with the status label where the design has "Sample episode".
4. **Release details** shows the published time, length, size, storage and the episode's own source link. "Download demo audio" is not built: the design marks it as demo audio, and the old screen had no download. "Subscribe via RSS" is on Podcast details (Source & distribution), with the RSS address and Copy.
5. **Explore podcast** is dropped: it goes where "Back to podcast" goes.
6. **Episode navigation** has Newer and Older, each with the episode's title; the design shows only "Older episode".
7. **Production diagnostics** is "Diagnostics" with what Podsync records about the episode. The design's SponsorBlock and RSS overlay rows, the 01–04 timeline, Reprocess and Open Studio are not built (see below).
8. **Preview as listener** is not built (see below).
9. **Artwork**: the feed's artwork or the component's placeholder. Episodes' own thumbnails are remote images, and the interface loads images only from its own origin; serving them would need a new image route.
10. **Narrow widths**: at 1200 px and below Release details goes under the show notes (the design does this at about 800); at 850 px the artwork shrinks beside the title.
11. **Footer** ("Episode Details V2 concept…"): dropped, since it describes the prototype.

Old episode view features (`ui/episode.js`) that Episode details now covers: title, publication date, size and length; the way back to the feed; previous and next episode; the episode list (on Podcast details, P4-6b); when the episode was last processed (in Diagnostics). Play of the whole episode is new.

Not built:

1. **Skip segments**: the waveform timeline, detected segments with their filter and details, the skip sources (SponsorBlock, silence, signature rules with their last result), the removed and final length preview, the applied-trim record and the troubleshooting notes. Owner: P5-5 (Cutting Room).
2. **Signature checks and Reprocess** ("Check all rules on this episode", per-rule checks, Reprocess with its confirmation): P5-5 (explicit reprocessing), with job history in P5-4. No retry or re-download route exists today; single-episode recovery is P5-6.
3. **Decision timeline** (the design's 01–04 steps): P5-6 (Decision Trace).
4. **Open Studio**: P4-6g (Publishing Studio).
5. **Preview as listener** and the listener version of the page: the phase 6 listener server ("Open item: listener variants" in P4-6).
6. **Old screen**: the old episode view stays, reached from the old Feeds list, until P4-6g removes the old Overview and Feeds.

Not done:

1. **A full page load stops playback.** The player lives in the shell, so reloading or typing an address starts a new shell; in-app navigation keeps it playing. This is P4-5 behaviour.
2. **Media on S3 storage reads "Media file missing".** The media route serves only local storage, so an episode stored on S3 cannot be played from the admin server, and the reason names the file as missing here rather than stored elsewhere.

## Follow-up

### P8-1 TRACE-01: trace evidence and execution IDs

- The administrator Decision trace now renders `download` and `hook` evidence entries from `GET /api/v1/feeds/{id}/episodes/{episode}/trace` alongside runs, decisions, reviews and jobs. It shows each entry's execution ID (`Execution <id>`), the downloader binary/version and support tools, the arguments, the effective settings snapshot, and for hooks the list, name, mode, timeout and sanitized error. Decision entries show `failure_category` when present.
- Tests: `episode_test.js` adds `download and hook evidence read as words with their settings and outcome` and `the decision trace shows evidence, hook failures and the execution ID as text`. `go test ./services/admin` covers the API payload redaction.

## Security review follow-up (P8-5)

- SEC-06: credentials diagnostic redaction, log capture and the legacy status payload now share the same policy: URL queries, URL credentials, header and bearer tokens and secret-like key/value pairs are stripped from log messages and field values before capture, `/api/logs` and `/api/logs/download` return redacted entries, and `/api/status` redacts `last_failure` and source URLs. Episode diagnostics continue to redact `last_error`, `reason` and diagnostic details.
