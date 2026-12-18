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

## Follow-up for P8-1 EP-02

P8-1 recorded EP-02 as failed because recovery refused cleaned episodes and cleanup cleared their title and description. This follow-up closes that gap without a database migration:

- Cleanup now marks an episode `cleaned` without clearing its title, description or other discovery metadata, so its stable ID, GUID and history remain intact for a later restore. The Episode Ledger keeps showing the episode's title.
- Single-episode recovery accepts `cleaned` episodes that still have a media URL, through the existing preview, token and `POST .../signature-jobs` `kind: "recover"` flow. The preview shows the cleaned current state and published recovered state, media write or reuse, feed XML rebuild, and warns that the cleaned episode is downloaded again from source with the feed's current settings. Publishable episodes are still refused with "reprocess"; cleaned episodes without a media URL, episodes excluded by filters, and episodes needing entitlement are refused.
- Applying recovery downloads only that episode, restores it to published/stored storage with its original ID/GUID and preserved metadata, and rebuilds RSS for it while leaving other episodes' rows, media and XML items unchanged. A failed recovery keeps a failed episode failed and a cleaned episode cleaned, records the attempt in its history, and leaves the feed record alone.
- Regression tests cover cleanup preserving metadata, cleaned preview states and media reuse, preview/job recovery preserving metadata/history/GUID and other episodes, refusal cases, failed recovery of a cleaned episode, the admin recovery API, and the Episode details recovery UI including Play before and after recovery. `docs/release/traceability.md` is updated by the release session after merge.
