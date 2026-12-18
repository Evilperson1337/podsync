---
id: P5-3
title: Append-only execution and decision history with 90-day retention
phase: 5
status: closed
assignee: unassigned
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 5, work package 5.3
---

## Goal

Answer "why was this episode skipped last month" with durable records, as decided in `0016`.

## Acceptance criteria

- Every run and every episode decision writes an append-only record with its execution ID.
- A record survives a restart.
- A retention job removes history older than 90 days, and removes nothing newer.
- The 90-day period is a management setting with that default.

## Result

- Migration 0010 adds append-only feed execution events and episode decisions, each keyed by the execution ID. History has no feed foreign key, so it remains readable after a feed is removed.
- The scheduler's execution ID flows into the update pipeline. Direct runs create one too. Starts and outcomes are appended for every run, and explicit episode decisions are appended when made. Administrative reprocessing decisions receive their own execution ID.
- The history retention setting defaults to 90 days in the management database. Administrators can read or change it through `GET` and `PUT /api/v1/history/settings`; retention runs at startup and every day. It deletes records strictly older than the cutoff, leaving the boundary and every newer record.
- Tests reopen the database to prove durability and check the exact retention boundary. An updater integration test checks that a run and its episode decision have the same execution ID.

## Follow-up

### P8-1 TRACE-01: durable download and hook evidence

- Migration `0022_execution_evidence.sql` adds `execution_evidence`, keyed by execution ID, feed and episode, with `kind` (`download` or `hook`), `outcome`, a redacted JSON payload and `recorded_at`. It also adds `failure_category` to `episode_decision_history`. `PruneHistory` removes evidence on the same 90-day boundary as the other history tables, and permanent feed deletion removes that feed's evidence.
- The updater records a download evidence payload before each download attempt and a hook evidence payload for each hook run, both best-effort when history is enabled and skipped when the manager has no history store. Download evidence captures the downloader binary, version, support tools and timeout, the actual argument list, and an effective feed settings snapshot (provider, source and media URLs, format, quality, max height, custom format, `youtube_dl_args`, filters, page size and playlist sort). Hook evidence captures list, index, name, direct or shell mode, shell, timeout, outcome and sanitized error. Failed hook runs also append a `hook_failed` decision with failure category `hook` without changing episode status or failure category.
- `pkg/redact` strips URL credentials and queries, header and bearer values, secret-like key/value pairs and secret flags from text and command arguments before storage. Stored episode errors and decision text use the same redaction. The trace API redacts evidence again when reading it.
- `GET /api/v1/feeds/{id}/episodes/{episode}/trace` returns `download` and `hook` entries with their `execution_id` and structured `evidence`, plus `failure_category` on hook decisions. The Episode details Decision trace renders the execution ID, downloader dependency, arguments, settings snapshot, hook mode/timeout and sanitized error as text.
- Tests: `TestExecutionEvidenceSurvivesRestartAndPrunesAtBoundary`, `TestDownloadEvidenceIsHistoricalRedactedAndCorrelated`, `TestPostDownloadHookFailureIsTraceableAndRedacted`, `TestErrorHookFailureIsTraceableWithoutChangingEpisodeFailure`, `TestEpisodeTraceExposesRedactedDownloadAndHookEvidence`, and the Episode trace UI evidence tests. All pass; see the branch report for gate results.
