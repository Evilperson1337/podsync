# Rumble Authentication Investigation

Phase 1 deliverable for `todo/podsync-rumble-authenticated-premium-support-proposal.md`. It records
how Rumble discovery and downloading work today, what has been verified so far, and the experiments
that still need an entitled Rumble account.

Status: **stopped at the design gate (section 5).** The code trace, the local yt-dlp checks and the
authenticated experiments on a Premium channel are done. The results disprove the proposal's
cookie-download assumption.

## 1. Code trace

### URL recognition and builder construction

- `builder.ParseURL` → `parseRumbleURL` ([pkg/builder/url.go](../pkg/builder/url.go)) maps
  `rumble.com/c/<name>` (and `/user/`, `/livestreams`) to `model.ProviderRumble` with a
  `model.Type` and channel ID.
- `update.defaultBuildFeed` ([services/update/updater.go](../services/update/updater.go)) runs on
  every feed update and calls `builder.New`, which calls `NewRumbleBuilder("")`. **A new
  `RumbleBuilder` is created for every update.**
- `NewRumbleBuilder` ([pkg/builder/rumble.go](../pkg/builder/rumble.go)) builds its own
  `http.Client` (15 s timeout, `ProxyFromEnvironment`, **no cookie jar**). Rumble ignores its API-key
  parameter. `cmd/podsync/reload.go` `newKeyProviders` inserts an empty static key for Rumble so
  that lookup succeeds.

### HTTP requests, retries, rate limiting

- `RumbleBuilder.fetchHTML` sends `GET` with `User-Agent: PodsyncRumble/1.0 (...)` and
  `Accept: text/html`, with up to 3 attempts.
- It treats **403 as transient**, in the same class as 429 and 5xx: it backs off, retries, and ends
  as `rumble request failed after retries: rumble status 403`. Any other non-200 status fails
  immediately.
- Rate limiting (`waitForRateLimit`) is process-wide (package-level `rumbleLimiterLock` /
  `rumbleLastRequest`, 500 ms) plus a per-request jitter of 100–500 ms.
- The scheduler also limits Rumble feeds to one at a time (`Scheduler.providerSem`,
  [services/update/scheduler.go](../services/update/scheduler.go)).
- Debug hook: `PODSYNC_RUMBLE_HTML_DIR` writes every fetched page to disk with mode **0644**. Once
  pages are authenticated, those files can contain account-specific data.

### Pagination and metadata extraction

- `fetchWithFallback` tries `https://rumble.com/c/<id>` and then `https://rumble.com/user/<id>`
  (`rumbleChannelURL`; both get `/livestreams` appended for livestream feeds).
- `scrapeListing` follows `extractNextPageURL` until `page_size` items are collected, a known GUID
  is seen, or a page repeats.
- `parseListing` tries the HTML selectors `.video-item`, `.video-item--grid`, `article`,
  `div.video-listing` and `.videostream, .thumbnail__container`. **Only when no selector yields an
  item** does it fall back to `parseRumbleGridItems`, which reads the embedded
  `<script type="application/json">{"items":[...]}` grid.
- `parseRumbleGridItem` reads `url`, `title`, `duration`, `thumb`, `upload_date`, `live`,
  `livestream_status`, `live_streamed_on` and `permalink_id`. It ignores `visibility`,
  `availability` and `has_access_to_premium` (see section 3).

### Livestreams

- `parseListing` skips `live` items on livestream feeds. `parseRumbleGridItem` decides liveness
  from `live` / `livestream_status`.
- `dedupeWithOtherFeed` is meant to drop GUIDs already returned by the channel's videos or
  livestreams feed.

### Caching

- `RumbleBuilder.cache` is an in-memory map keyed `<channel>:<linkType>` (TTL 10 min, 16 entries).
  It is used for the known-GUID early stop, for stale results when a scrape fails, and for the
  cross-feed livestream dedupe.
- **Because the builder is rebuilt on every update, the cache is always empty when used.** None of
  those three features work across runs today. No authenticated/anonymous contamination is possible
  at present. If the builder is ever made long-lived, cache keys must include the auth mode.

### Episode → downloader flow

- `Manager.downloadEpisodes` calls `Downloader.Download(ctx, feedConfig, episode)` with
  `episode.VideoURL` (a `https://rumble.com/v...html` page URL).
- There is a single shared `ytdl.YoutubeDl` for all providers. `buildArgs`
  ([pkg/ytdl/ytdl.go](../pkg/ytdl/ytdl.go)) builds format arguments, then appends the feed's
  `youtube_dl_args` verbatim, then `--output <tmp> <VideoURL>`. **Nothing in it knows the
  provider.**
- On a non-zero exit, `Download` logs yt-dlp's full combined output at error level and returns it as
  the error text. That text is stored as `Episode.LastError`. Only `HTTP Error 429` is recognized
  (`ErrTooManyRequests`).

### Provider configuration and secrets

- API keys live under `[tokens]` (`Config.Tokens`, tagged `secret:"true"`, so the admin editor
  never sends the value back). `PODSYNC_<PROVIDER>_API_KEY` environment variables override them.
- There is no `[providers]` section.
- `restartOnlyChanges` ([cmd/podsync/reload.go](../cmd/podsync/reload.go)) marks `[downloader]`
  as restart-only. Tokens and feeds hot-reload through `Manager.SetKeys` / `SetFeeds`.

### Failure classification, health, debug

- `update.classifyFailure` maps errors to `FailureCategory*` by substring match (429 → provider;
  "timeout"/"connection"/"network" → network; ffmpeg/ffprobe/signature → processing; otherwise
  unknown).
- Per-episode reason codes are open-ended strings (`model.Reason*`).
- A Rumble discovery failure is a feed-level failure (`recordFeedRunFailure`), not a per-episode
  one.
- `/health` ([services/web/server.go](../services/web/server.go)) returns 503 whenever any episode
  has an error in the last 24 h. An authentication problem that makes downloads fail would
  therefore mark the whole service unhealthy.

## 2. yt-dlp cookie behavior (verified locally, yt-dlp 2026.08.19)

Tested against a local HTTP server with a Netscape cookie file:

| Case | Result |
|---|---|
| `--cookies file`, writable | yt-dlp **rewrites the file** on exit (adds its own header). Cookies for unrelated domains are kept. |
| `--cookies file`, read-only file or read-only directory | The media **is downloaded**, but yt-dlp then raises `PermissionError` while saving the jar and **exits 1**. |

Consequences:

- Podsync treats exit 1 as a failed download. Mounting the cookie file read-only (as the proposal's
  Docker example does) and passing it straight to yt-dlp would fail **every** Rumble download.
- Several scheduler workers can download at once, so a shared cookie file would be rewritten
  concurrently.
- **Design requirement:** each yt-dlp run gets its own 0600 temporary copy containing only Rumble
  cookies, deleted afterwards. The same applies to users who already put `--cookies` in
  `youtube_dl_args` today.

## 3. Findings from the public probe (anonymous, 2026-09-29)

`TestRumbleAuthProbe` was run against `https://rumble.com/c/StevenCrowder`, page 1. A dummy cookie
was used, so both runs were effectively anonymous.

- **Discovery of the newest episodes is broken.** On page 1 the grid JSON holds 25 videos but
  `parseListing` returns **1**: the `.videostream` selector matches only the "featured" card, so the
  grid-JSON fallback never runs. Page 2 renders its items in HTML and parses correctly (25/25). The
  ~24 newest episodes are therefore missed until they move onto page 2. The committed fixtures in
  `pkg/builder/testdata/rumble` reflect older markup, and `cmd/fixturefetch` strips every
  `<script>` (including the grid JSON), which is why the tests still pass.
- **Premium items are visible anonymously on this channel.** 22 of 25 grid items have
  `"availability": "premium"`. All 25 have `"visibility": "public"` and
  `"has_access_to_premium": false`. For Rumble Premium, at least here, discovery does not hide
  content; entitlement matters at download time.
- **Access metadata exists** (section 13 of the proposal):
  - `availability` (`"premium"` / `null`) marks the content tier.
  - `has_access_to_premium` looks like a per-viewer entitlement flag. This must be confirmed
    authenticated (section 4). If confirmed, it is a positive signal that a session is still valid
    and entitled, which a silently expired session would otherwise not produce.
- Once the parser reads the grid, **anonymous feeds will discover Premium items they cannot
  download.** Each would fail yt-dlp on every run and mark `/health` unhealthy. Those items need a
  classified skip (for example `rumble_entitlement_required`) rather than a download attempt. This
  is needed even without any authentication support.
- Rumble set `__cf_bm` (Cloudflare bot management), `a_s` and `e_s` during the run. Cookie
  rotation by Rumble must be considered when a session is replayed from a static file.

## 4. Remaining experiments (need an entitled account)

Export cookies for rumble.com from a signed-in browser in Netscape format. Keep the file outside the
repository with mode 0600.

### 4.1 Discovery

```sh
PODSYNC_RUMBLE_PROBE_URL=https://rumble.com/c/<CHANNEL> \
PODSYNC_RUMBLE_PROBE_COOKIES=$HOME/secrets/rumble.cookies.txt \
PODSYNC_RUMBLE_PROBE_PAGES=2 \
PODSYNC_RUMBLE_PROBE_OUT=$HOME/rumble-probe \
go test ./pkg/builder -run TestRumbleAuthProbe -v -count=1
```

The probe logs cookie names (never values), per-page parser and grid counts, episodes that appear
only when authenticated, marker-count differences, and cookies Rumble set during the run.

Run it for:

1. a Premium channel the account is entitled to;
2. a creator subscriber-only (or Locals-linked) channel, if available;
3. a fully public channel, as a control.

Then compare the saved HTML (`diff`, or search for `has_access_to_premium`, `availability` and the
account's display name) to find:

- whether `has_access_to_premium` becomes `true`;
- whether any items appear only when authenticated;
- which element reliably shows the page was rendered for a signed-in user.

### 4.2 Downloads

Always hand yt-dlp a **copy** of the cookie file (see section 2):

```sh
cp ~/secrets/rumble.cookies.txt /tmp/rc.txt && chmod 600 /tmp/rc.txt
yt-dlp --simulate -v https://rumble.com/<PREMIUM_VIDEO>.html            2>&1 | tail -20
yt-dlp --simulate -v --cookies /tmp/rc.txt https://rumble.com/<PREMIUM_VIDEO>.html 2>&1 | tail -20
yt-dlp --flat-playlist --dump-json --cookies /tmp/rc.txt https://rumble.com/c/<CHANNEL> | head -5
rm /tmp/rc.txt
```

Record the exact anonymous error text for a Premium video. That text is what download
classification will match.

### 4.3 Expiry

Repeat 4.1 with a signed-out or deliberately corrupted session cookie. Confirm whether Rumble
returns a normal 200 anonymous page (a silent failure) and whether `has_access_to_premium` drops
back to `false`.

### Results (2026-09-29, Premium account, `rumble.com/c/StevenCrowder`, yt-dlp 2026.08.19)

The session was exported from a signed-in browser as JSON and converted to Netscape format. It
contained 6 rumble.com cookies: `u_s`, `a_s`, `e_s`, `ui_t`, `g_state` (auth.rumble.com) and
`__cf_bm`.

**Discovery** (probe, 2 pages):

| | Anonymous | Authenticated |
|---|---|---|
| Episodes discovered | 26 | 26 (**no extra items**) |
| Grid `availability` | 45 `"premium"`, 5 `null` | same |
| Grid `has_access_to_premium` | `false` on all 50 | **`true` on all 50** |
| Page shows signed-in state | "sign in" ×2 | "sign in" ×0, "sign out" ×1; `"subscribed"` flags appear |

**Downloads** (`yt-dlp --simulate`, metadata and format list only; nothing was downloaded):

| Video | No cookies | Full cookie file | Session cookies **without** `__cf_bm` | **Only** `__cf_bm` |
|---|---|---|---|---|
| Premium | `HTTP Error 403: Forbidden` | OK, 8 formats, full 3326 s duration | `403` | **OK, full 3326 s duration** |
| Public (`availability: null`), ×2 | `403` | OK | — | — |

Error text for all 403s:
`ERROR: [RumbleEmbed] <id>: Unable to download JSON metadata: HTTP Error 403: Forbidden`.

Subscriber-only channels and the expiry experiment (4.3) were not tested.

## 5. Gate conclusion — the cookie-download design must be reconsidered

1. **Discovery auth adds nothing for Premium.** Premium items are listed anonymously. Signing in
   changes only the per-viewer `has_access_to_premium` flag, which is a reliable positive signal
   that a session is valid and entitled.
2. **Anonymous yt-dlp downloads of Rumble are failing for all videos, public included.** Rumble's
   embed JSON endpoint returns 403 unless a Cloudflare `__cf_bm` bot-management cookie is present.
   This breaks existing Podsync Rumble feeds today, independent of authentication.
3. **The account session is not what unlocks downloads; `__cf_bm` is.** With `__cf_bm` alone and no
   account session, yt-dlp retrieves the full-length Premium video's metadata and format list. With
   the session but no `__cf_bm`, it gets 403. It was not verified whether the media itself would
   download without entitlement; doing so would be exactly the bypass the proposal forbids.
4. `__cf_bm` lasts about 30 minutes and is issued by Cloudflare, not by the account. A static cookie
   file stops working within the hour. Minting or replaying `__cf_bm` for yt-dlp would be working
   around Cloudflare's bot management, which the proposal excludes ("defeat CAPTCHA/anti-bot
   systems").

Consequences for the design:

- "Pass the cookie file to yt-dlp" does **not** deliver authenticated downloads that last. It
  appears to work only until `__cf_bm` expires, and it is not account entitlement that makes it
  work.
- Podsync cannot rely on Rumble's download path to enforce entitlement. If Premium downloads are
  ever enabled, Podsync must itself only download `availability: "premium"` items when a valid
  session shows `has_access_to_premium: true`.
- The general 403 needs its own investigation before any auth work: a newer yt-dlp extractor, an
  upstream issue, or a fundamentally different download path.

## 6. Follow-up: the general 403 (G1) — resolved

`yt-dlp -v` shows the video page loads, and the refused request is Rumble's metadata endpoint
`https://rumble.com/embedJS/u3/?request=video&ver=2&v=<id>`. Requesting it directly:

| Client | Result |
|---|---|
| curl, default UA | 200 |
| curl, `PodsyncRumble/1.0 (...)` | 200 |
| curl, Firefox UA | **403, `cf-mitigated: challenge`** ("Just a moment...") |

Cloudflare challenges clients that **claim** a browser User-Agent without being a browser. yt-dlp's
default UA is browser-like, so it is challenged. A client that identifies itself honestly is served
normally. This is identification, not evasion: it is what Podsync's own scraper already sends.

With `--user-agent "PodsyncRumble/1.0 (...)"` and no cookies, yt-dlp gets metadata and formats for
public videos. The media CDN (`hugh.cdn.rumble.cloud`) serves byte ranges to any UA, and a real
5-second download of a public video completed.

The same honest client also gets the **full format list for Premium videos with no session**, so
Rumble does not enforce entitlement on this path. Premium gating therefore has to live in Podsync.

## 7. Implemented (Phase 0 + G1)

- Discovery reads the embedded grid JSON first (`parseListing`). A live run found 50 episodes over 2
  pages, previously 26.
- Episodes carry `AccessLevel` (`public` / `premium` / unknown), synced from the source on every run.
  `model.Feed.ViewerPremiumAccess` records the per-run `has_access_to_premium` flag.
- The updater skips Rumble episodes it must not download (`accessDecision`):
  - Premium without a run showing entitlement → `entitlement_required`;
  - unknown tier → `access_level_unknown`.
  Skips are decisions, not failures: they do not affect `/health` and are re-evaluated on every
  run.
- yt-dlp gets `--user-agent` with Podsync's Rumble UA (`ytdl.RumbleUserAgent`) for rumble.com URLs,
  unless the feed's `youtube_dl_args` already set a User-Agent.
- `cmd/fixturefetch` keeps `application/json` script blocks.

Without a configured session, Premium episodes are now skipped instead of failing, and public
episodes download again. Entitled users need Phase 3: the session in discovery, so the run reports
`has_access_to_premium: true`.
