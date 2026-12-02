---
id: P2-4
title: Support an empty installation and reconcile schedules on reload
phase: 2
status: closed
assignee: josh
depends_on: P2-1
source: docs/wayfinder/PLAN.md, Phase 2, work package 2.4
---

## Goal

Make an installation with no feeds a supported state, and keep schedules in step with configuration.

## Acceptance criteria

- Startup with no feeds succeeds, logs the existing warning that points to the admin UI, and serves the admin interface.
- Schedules are reconciled on configuration reload.
- No per-feed timezone is added. Current behaviour is kept, as recorded in `0010`.

## Result

Done. Status: closed. Most of this already worked; the gap was tests.

Already in the code, with existing tests:

- A configuration with no feeds loads (`TestStarterConfigLoads`).
- Reload reconciles schedules, including down to zero feeds (`TestFeedScheduleApply`, `TestConfigReloaderRemovesAllFeeds`).

Added:

- **The warning is now testable.** It moved from inline code in `main()` into `noFeedsWarning` (`cmd/podsync/empty_install.go`). Its wording is unchanged. `TestNoFeedsWarning` checks both messages: one points to the admin interface when it is on, and the other points to the file and to `docs/admin.md` when it is off.
- `TestEmptyInstallStarts`: with no feeds, nothing is scheduled or queued, and the admin runtime reports no feeds.
- `TestEmptyInstallSchedulesFeedAddedLater`: an installation that starts empty picks up a feed added later and puts it on the schedule. This is the reverse of the existing test that reloads down to zero.
- No per-feed timezone was added.

`make test` passes with 19 packages. `golangci-lint run` reports 0 issues.

Limit of the evidence: "serves the admin interface" is checked through the admin runtime, not by starting the HTTP server. Startup builds the admin server the same way whether or not feeds exist, so no feed count can block it, but no test starts the server end to end.
