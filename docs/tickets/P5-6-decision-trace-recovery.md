---
id: P5-6
title: Decision Trace timeline and single-episode recovery
phase: 5
status: closed
assignee: unassigned
depends_on: P5-2, P5-3
source: docs/wayfinder/PLAN.md, Phase 5, work package 5.6
---

## Goal

Show what happened to an episode and recover one episode safely, as decided in `0016`.

## Acceptance criteria

- The Decision Trace shows a timeline built from the history records.
- Single-episode recovery shows a preview before anything changes.
- Applying a recovery changes only that one episode.
- Bulk recovery is not built in this phase.

## Result

- Episode details shows an administrator-only timeline of retained run events, episode decisions, current metadata review records and recent finished jobs. The API keeps the newest 200 entries and reports truncation. Review records contain the current proposal and latest decision; archived job reads use the feed's latest 50 jobs.
- Recovery previews the current and expected state and the media, feed XML and optional Audiobookshelf artifacts for one failed episode. Applying requires a token covering the settings, episode and preview; the queued worker rechecks it under the feed lock.
- Integration tests compare other episodes' records, media bytes and XML items before and after recovery. They also check failed attempts, history, stale tokens and refusal to bypass provider access checks. Downloaded episodes use reprocessing; cleaned episodes and bulk recovery are not included.
- The existing browser artifacts show the trace and recovery preview at 1440 and 390 px. The completion review inspected the phone screenshot; the browser flow was not rerun. Full Go and JavaScript suites and lint passed during completion.
