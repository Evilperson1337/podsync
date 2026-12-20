---
id: P8-2
title: Playwright suite across all workspaces and widths
phase: 8
status: closed
assignee: josh
depends_on: P8-1
source: docs/wayfinder/PLAN.md, Phase 8, work package 8.2
---

## Goal

Test every workspace in a real browser at every width, as decided in `0019`.

## Acceptance criteria

- Playwright tests run for every workspace at 390, 768, 1024, and 1440 px.
- At 390 px there is no horizontal scroll, and no header is duplicated.

## Result

Done. Status: closed.

What was added:

- **Playwright dependency and configuration:** `package.json`, `package-lock.json`,
  `playwright.config.mjs`, and `.gitignore` entries for `node_modules/`, `test-results/`,
  `playwright-report/` and `blob-report/`. Playwright browsers stay in the user cache, outside the
  repository. `npm test` (or `npx playwright test`) runs the suite.
- **Deterministic fixture:** `e2e/fixture/main.go` and `e2e/global-setup.mjs` build the current
  `cmd/podsync` binary and a synthetic fixture in a temporary directory, then import a
  four-feed configuration with explicit cron schedules (no initial update and no provider
  calls), seed the management store and Badger with published, failed, cleaned,
  premium-waiting and downloaded episodes plus media files, episode policies, publication
  snapshots (RSS, OPML and one failed revision), metadata reviews, decision-trace history, a
  finished signature job, an audio profile, Engine Room state, signal rules/events/incidents,
  a webhook destination, a retired feed, and create and rehearse a Recovery Vault backup. The
  real built server starts on free loopback ports without `--no-banner`; global teardown stops it
  and removes the temporary directory (unless `PODSYNC_E2E_KEEP=1`). No developer config, db or
  data is touched.
- **Real sign-in:** `e2e/auth.setup.mjs` signs in through the real `/login.html` form with the
  synthetic administrator password and saves the session for the workspace tests.
- **Workspace tests:** `e2e/workspaces.spec.mjs` imports `ROUTES` and `href` from
  `services/webui/routes.js`. A completeness test asserts the tested workspace map matches
  `ROUTES` exactly and every built path matches its route, so a new route fails the suite until
  covered. All 23 routes in `ROUTES` run at 390, 768, 1024 and 1440 px: Library, Podcast details,
  Episode details, Add feed, Feed configuration, First-run setup, Publishing Studio (list and
  feed), Metadata Review (list, feed and episode), Episode Ledger (list and feed), Media Archive,
  Publication Inspector (list, feed RSS and OPML), Signal Desk, Sunset Desk, Engine Room, Recovery
  Vault, Account and Shared states. Parameterized routes use `news.daily` and `ep 1` so ID
  encoding is exercised. Each test waits for workspace data validated against the real fixture
  content and asserts no failure panel.

Assertions for layout, at every width:

- **Horizontal scroll:** `document.documentElement`, `document.body`, `ps-app-shell`,
  `.ps-workspace`, `main.ps-stage` and `main .ps-page` satisfy `scrollWidth <= clientWidth + 1`,
  and body scroll width does not exceed the viewport; checked at 390 as well as wider widths.
- **Duplicated header:** exactly one visible shell `header.ps-top`, exactly one visible `h1`, at
  most one visible `main .ps-page > header` and at most two visible `<header>` elements overall.
- No uncaught page errors are collected during the navigation.

No application CSS or layout bugs were found in this run, so no application fix was needed.

Verification:

- Browser setup: `npm install` and `npx playwright install chromium` downloaded Chrome for
  Testing 161.0.8219.4 (Playwright Chromium v1260) into the user cache. `npm test` passed **94
  tests** (1 auth setup, 1 route completeness test, 92 workspace × width tests).
- Documented fallback: `PODSYNC_E2E_BROWSER_PATH=/usr/bin/brave npx playwright test --project=auth`
  passed.
- Gates: `go fmt ./...` (no diff), `golangci-lint run` (0 issues), `make test` (pass),
  `node --test services/webui/` (514 pass), `node --test services/admin/ui/` (7 pass),
  `go test -race ./e2e/... ./cmd/podsync ./services/admin/...` (pass), and `go mod tidy` (no
  diff). Details of the fixture, commands and results are in `docs/release/browser-suite.md`.

Not covered by this ticket:

- `/app/setup` is tested in its existing-installation "Setup is complete" state; the first-run
  setup form keeps its P4-6f manual browser evidence because the fixture is an existing
  installation.
- Listener variants are still owned by the phase 6 listener server (the admin server does not
  sign listeners in).
- axe-core and manual accessibility checks belong to P8-3.
