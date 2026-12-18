---
id: P7-4
title: Feed retirement and restore without backfill
phase: 7
status: closed
assignee: Codex
depends_on: P7-1
source: docs/wayfinder/PLAN.md, Phase 7, work package 7.4
---

## Goal

Stop a feed's updates without breaking its subscribers, as decided in `0018`.

## Acceptance criteria

- Retiring a feed cancels its queued runs, lets its active run finish, and then removes its schedule.
- The feed URL keeps serving its last published state.
- Restoring a retired feed resumes its schedule with normal page-size limits. It does not download a backlog in one run.

## Result

Migration 0020 adds `retired_at` to the stored feed. A retire or restore changes the feed revision and records the typed event and outbox pointer in one transaction. The feed configuration and published files remain in place. The admin API supplies a sealed, server-computed plan; the action requires its token and a confirmation. Sunset Desk shows and applies that plan. A retired feed stays visible with no next scheduled run, and Update now returns a typed conflict.

The scheduler blocks new runs and invalidates queued items using sequence tokens. This includes an enqueue that was blocked on a full queue when retirement happened. An active run finishes, then its cron entry is removed. Restore before that completion keeps the schedule. The schedule reads retired state on every apply, including editor reloads, so editing a retired feed cannot restart it. Restoring uses the edited schedule without an initial run; ordinary page-size limits still govern its next update. Headless runs skip retired feeds. Retiring the last feed leaves the runtime configuration and admin interface available for restore.

Tests cover revision and outbox rollback, state persistence across restart, queued and active runs, the commit-to-gate race, restore before completion, editor reload, no initial update after restore, public RSS and media bytes, the last-feed state, API authorization and confirmation, and Sunset Desk behavior.

Initial enqueues are sent outside the schedule lock so a full queue cannot deadlock a worker completion callback. A lifecycle sequence check rejects an initial enqueue prepared before a retire and restore cycle. If a store commit reports an uncertain outcome, a fresh read resolves the state while the scheduler gate is held. If the read fails too, the feed stays blocked and the API reports an explicit 503 until restart reconciliation.

## Limits

Startup reconciliation of a crash between the store commit and cron adjustment belongs to P7-6. If an in-process schedule update fails after the state commits, the API returns `202` with an explicit restart warning. Permanent deletion remains P7-5. Existing re-import removal also needs P7-5's retire-before-delete and backup guard so it cannot bypass the deletion policy.

## Follow-up for P8-1 RET-01

Migration `0024_feed_lifecycle.sql` adds independent `paused_at`, `archived_at`, `unpublished_at` and nullable `saved_opml` columns beside `retired_at` and `deleting_at`. Feed identity, settings and media are never removed by these transitions. Pause and archive stop scheduling and cancel queued updates like retirement; archive also freezes automatic retention cleanup in `Manager.cleanup`. Unpublish disables public RSS and enclosure access (`404`), excludes the feed from generated OPML and from OPML served by the public web server, and saves the OPML preference; republish restores the existing addresses and saved preference. Retiring alone keeps the P7-4 published bytes. All transitions are revision-checked, sealed with a plain confirmation plan, audited with typed events (`feed_paused`, `feed_resumed`, `feed_archived`, `feed_unpublished`, `feed_republished`, alongside `feed_retired` and `feed_restored`) and outbox pointers, and exposed at `POST /api/v1/feeds/{id}/<action>` plus `actions` in `GET /api/v1/retirement`. Sunset Desk exposes the available actions and shows each independent state.

Deliberate P7-4 change: restore now lands the feed paused and unpublished with its saved OPML preference, so restore alone does not reopen its schedule or publication. `TestRestoreAddsEditedScheduleWithoutInitialUpdate` now asserts restore stays unscheduled until resume, and `TestRestoreLandsPausedUnpublishedAndRepublishRestoresSavedOPML` covers the full restore, resume and republish flow. `TestRetireWaitsForActiveRunBeforeRemovingSchedule` resumes after restore to exercise the restore-before-finish schedule path.
