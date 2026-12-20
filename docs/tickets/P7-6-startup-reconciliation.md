---
id: P7-6
title: Startup reconciliation of feed state and schedule
phase: 7
status: closed
assignee: unassigned
depends_on: P7-4
source: docs/wayfinder/PLAN.md, Phase 7, work package 7.6
---

## Goal

Recover cleanly from a crash in the middle of retirement, as decided in `0018`.

## Acceptance criteria

- At startup, each feed's state is compared with its schedule. A mismatch is fixed.
- Each correction is logged as an event.
- After a crash mid-retirement, startup restores agreement between the feed's state and its schedule.
- Retiring the last feed leaves an installation that starts, warns, and serves the admin interface.

## Result

Startup calls `retirementController.Reconcile` where it used to apply the schedule. Under the retirement lock it reads every feed's stored lifecycle and compares it with the scheduler gate and the cron schedule. The mismatches it repairs are:

- A retired feed whose gate is open: the gate is closed with `Retire`, and its cron entry is removed after any active run finishes.
- A retired feed that still has a cron entry: `Apply` removes it.
- An active feed whose gate is closed: the gate is opened with `Restore`.
- An active, configured feed that the schedule still withholds as retired: `Apply` schedules it again, without an initial update.

Each repaired feed gets one warning log line and one `feed_state_corrected` event through `EmitSignal`, the P7-1 writer. The event is a warning in the catalogue and opens no incident. When every configured feed is retired, startup logs a warning; the admin interface keeps serving.

The gate and schedule live in memory, and startup builds both from the store before `Reconcile` runs. So a crash between the store commit and the cron change leaves only the stored state, and the restart applies it without a correction. The reverse cannot happen, because the store commits before the runtime changes. `Reconcile` repairs drift inside a running process and is the startup check that the derivation is right.

`TestStartupReconcileRepairsInterruptedLifecycleChange` builds the runtime state a process holds when it stops between the commit and the runtime change. It covers a retire with the cron entry and open gate kept, a retire with only the gate open, and a restore with the gate closed and the schedule withholding the feed. Each case is repaired, records exactly one correction, adds no `feed_retired` or `feed_restored` event, and starts no update. A second run changes nothing and records nothing. `TestStartupReconcileAfterCleanStartRecordsNothing` and `TestStartupReconcileWarnsWhenEveryFeedIsRetired` cover a clean start and the last-feed warning.

A built binary with two feeds was checked. One feed was retired through the API, the process was killed with SIGKILL, and the second feed was marked retired directly in the management database. On restart both feeds had no schedule, Update now returned 409 for both, the all-retired warning was logged, and `/api/status` and `/app/sunset` answered 200. No correction event was recorded, because the runtime had been built from the store. After restoring one feed and restarting, its schedule returned with no initial update and no event.

## Limits

A restart cannot produce a correction event, so the binary check could not show one; the unit tests show it. A Recovery Vault restore in a running process used to reload the schedule but not the scheduler gate, and the reload is skipped when the configuration hash is unchanged, so a feed whose retired state differed in the restored database kept a stale gate until restart. Fixed in P7-5: the restore now calls `Reconcile` after the reload, before the admin API leaves maintenance mode, and each repaired feed records a `feed_state_corrected` event (`TestRunningVaultRestoreReconcilesTheSchedulerGate`). The schedule's cached retired set starts empty, so a restore through the API in the moment between the admin interface starting and the first schedule apply can queue an initial update. Headless runs skip retired feeds and do not log the all-retired warning.

## Follow-up for P8-1 RET-01

Startup reconciliation now compares the scheduler gate and cron schedule with the full stored lifecycle: paused, archived, retired and deleting feeds must be blocked and unscheduled, while unpublished-only feeds keep scheduling because publication is independent. The schedule reads `FeedLifecycles` so resume, pause, archive and restore all flow through the same apply path and suppress an initial backlog run after resume. P7-6 expectations changed deliberately with the P7-4 restore change: restoring a retired feed now commits paused and unpublished, so reconciliation keeps it stopped until an explicit resume. `TestStartupReconcileRepairsInterruptedLifecycleChange` simulates a committed resume against a stale stopped runtime, `TestStartupReconcileRepairsPausedArchivedAndRestoredFeeds` covers pause, archive and restore drift, and `TestStartupReconcileLeavesUnpublishedFeedScheduled` covers publication independence. `TestRunningVaultRestoreReconcilesTheSchedulerGate` resumes the live feed before restoring a retired backup, so the vault restore still proves the gate closes.
