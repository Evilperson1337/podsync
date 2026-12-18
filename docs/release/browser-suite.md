# Browser suite

Ticket P8-2 adds a committed Playwright suite that runs the built Podsync admin interface at
**390, 768, 1024 and 1440 px** for every route in `services/webui/routes.js`.

## Commands

One-time setup:

```sh
npm install
npx playwright install chromium
```

Run the suite from the repository root:

```sh
npm test
# or: npx playwright test
```

The repository keeps the Playwright browser download in the user's cache, outside the working
tree (`node_modules/` and `test-results/` are ignored). If Playwright's Chromium download is not
available, the bare Chromium on the machine can be used without changing the committed suite:

```sh
PODSYNC_E2E_BROWSER_PATH=/usr/bin/brave npm test
```

`PODSYNC_E2E_DIR` changes the temporary fixture directory and `PODSYNC_E2E_KEEP=1` keeps it after
a run for inspection. Global setup and teardown delete the temporary directory and stop the
fixture server on a normal run.

Prerequisites: the Go toolchain (to build the current `cmd/podsync` binary and the fixture tool),
Node.js 20 or newer, `yt-dlp`, and `ffmpeg`/`ffprobe`. No provider calls are made.

## Fixture

`e2e/fixture/main.go` builds a synthetic installation in a temporary directory; nothing outside
that directory is read or changed:

- A TOML configuration with four synthetic feeds (`news.daily`, `talk`, `quiet` and
  `retired-show`), explicit cron schedules so no initial update runs, a known synthetic admin
  password, a local storage directory and a Recovery Vault with a generated age key.
- The real built binary runs once with that configuration to import it and create the recovery
  administrator, then stops.
- The fixture tool seeds the management SQLite store and Badger episode database with published,
  failed, cleaned, premium-waiting and downloaded episodes, media files, an unpublish/protect
  policy pair, publication snapshots (RSS, OPML and one failed revision), metadata reviews,
  decision trace history, a finished signature job, an audio profile, Engine Room history, signal
  rules, emitted events and incidents, webhook destination data, a retired feed and a recovery
  backup/rehearsal created with `--backup` and `--rehearse-backup`.
- The server then starts normally on free loopback ports and the suite signs in through the real
  `/login.html` form, saving the session in the temporary directory for the remaining tests.

## Coverage

`e2e/workspaces.spec.mjs` imports `ROUTES` and `href` from `services/webui/routes.js`. Its
completeness test asserts that the workspace map has exactly the same names as `ROUTES` and that
every built path matches its route, so adding a route fails the suite until it is covered.

Each of the 23 routes is tested at all four widths (92 workspace tests) with the real fixture
data:

- Library, Podcast details, Episode details (`news.daily`, `ep 1`), Add feed, Feed configuration,
  First-run setup (complete state), Publishing Studio and a feed's studio, Metadata Review (list,
  feed and episode), Episode Ledger (list and feed), Media Archive.
- Publication Inspector (list, feed RSS and OPML), Signal Desk, Sunset Desk, Engine Room, Recovery
  Vault, Account and Shared states.

Each test asserts that the workspace rendered the expected fixture content and no failure panel,
then checks layout:

- **No horizontal scroll:** `document.documentElement`, `document.body`, `ps-app-shell`,
  `.ps-workspace`, `main.ps-stage` and `main .ps-page` all have `scrollWidth <= clientWidth + 1`,
  and the body width does not exceed the viewport (checked at every width, including 390).
- **No duplicated header:** exactly one visible shell `header.ps-top`, exactly one visible `h1`,
  at most one visible direct page header (`main .ps-page > header`), and at most two visible
  `<header>` elements in total.
- **No stale loading skeleton:** no visible `ps-skeleton` remains once the workspace is ready.
- **Palette link colours:** every visible `a` uses one of the design-system colours, not the
  browser default blue. Both checks were added with the P8-4 follow-up and pass on every route and
  width.
- No uncaught page errors are recorded during the navigation.

## Result

Recorded 2026-12-17 on `p8-2-browser-suite` (based on `admin-ui` at `687860b`):

| Field | Value |
|---|---|
| Command | `npm test` |
| Playwright | `@playwright/test` 1.66.1 |
| Browser | Playwright Chromium 1.66.1 / Chrome for Testing 161.0.8219.4 (downloaded with `npx playwright install chromium`) |
| Result | 94 passed (1 real sign-in setup, 1 route completeness test, 92 workspace × width tests) |
| Fallback check | `PODSYNC_E2E_BROWSER_PATH=/usr/bin/brave npx playwright test --project=auth` passed |
| App fixes | None required; no workspace needed a layout or CSS change to pass. |

Other gates at this head: `go fmt ./...` changes nothing, `golangci-lint run` reports 0 issues,
`make test` passes, `node --test services/webui/` passes 514 tests, `node --test services/admin/ui/`
passes 7 tests, `go test -race ./e2e/... ./cmd/podsync ./services/admin/...` passes, and
`go mod tidy` leaves no diff.

## Limits

- The fixture is an existing installation, so `/app/setup` is checked in its "Setup is complete"
  state; the first-run setup form itself still has the manual browser evidence in P4-6f.
- The admin server does not sign listeners in; listener variants of workspaces remain the phase 6
  open item. This suite signs in as an administrator.
- No live provider is contacted and no developer configuration, database or media directory is
  used.
- Accessibility checks (axe-core and manual keyboard/screen-reader/contrast/zoom evidence) belong
  to P8-3 and are not part of this suite.
