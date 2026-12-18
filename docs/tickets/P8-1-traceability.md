---
id: P8-1
title: Map the 29 acceptance scenarios to tests and results
phase: 8
status: closed
assignee: josh
depends_on: P7-6, P6-7, P5-6, P4-6, P3-6, P2-5
source: docs/wayfinder/PLAN.md, Phase 8, work package 8.1
---

## Goal

Account for every scenario in the handoff's acceptance test specification, as decided in `0019`.

## Acceptance criteria

- A table maps each of the 29 scenario IDs (CFG-01 to CFG-04, SCH-01, AUTH-01 to AUTH-03, FEED-01, EP-01, EP-02, META-01, AUDIO-01, TRACE-01, PUB-01, STORE-01, STORE-02, BACK-01, BACK-02, HOOK-01, NOTIF-01, NOTIF-02, RET-01, RET-02, OPS-01, NET-01, UI-01, UI-02, A11Y-01) to a test name, a fixture, and a result.
- Each scenario is marked passed, failed, or deferred. A deferral has a written reason and the repo owner's approval.
- No critical scenario is deferred.

## Result

`docs/release/traceability.md` maps all 29 scenarios to tests, fixtures and results. Of the 29, 19 passed, 8 failed, and 2 are deferred. The two deferred scenarios, `UI-01` (four-width browser checks, owned by P8-2) and `A11Y-01` (axe-core and manual accessibility checks, owned by P8-3), are non-critical and were approved by the repo owner (`josh`) on 2026-12-17. No critical scenario is deferred.

The passed set covers configuration import, aliases and presence, empty and last-retired installs, concurrent config saves, schedule changes with an in-flight run, access control across admin and public routes including S3 expiry, session expiry and drafts, feed creation, episode unpublish, metadata overrides across sync, SponsorBlock outcomes, RSS validation, storage migration with rollback, backup failure handling, webhook retry and incident recovery, operations, disconnected-write reconciliation, and playback across navigation.

Small tests added where the behaviour already existed but had no assertion: `TestFixtureImportKeepsFifteenFeedsAndNoSecrets` (CFG-01), `TestCronScheduleWinsOverUpdatePeriodAcrossAChange` and `TestScheduleChangeDuringARunStartsNoOverlappingRun` (SCH-01), `TestEnclosureRangeRequestsAreServedPartially` (AUTH-02), `TestEpisodeOverrideSurvivesSyncAndKeepsItsGUID` (META-01), `TestSponsorBlockOutageAndExpectedSkipAreRecordedApart` (AUDIO-01), `TestPublishedRSSRevisionIsValid` and a publication-inspector assertion (PUB-01), `TestStorageMigrationRollbackRestoresLocalConfiguration` (STORE-02), `TestNotifyingUpdaterKeepsUpdateResultWhenSignalWriteFails` (NOTIF-02), and a playback continuity assertion in `playback_test.js` (UI-02).

The failed scenarios are `EP-02` (cleaned-episode recovery is refused), `TRACE-01` (no historical downloader arguments, dependency versions or configuration snapshot), `STORE-01` (no shared/staged findings model), `BACK-02` (restore does not disable scheduled updates, downloads, hooks or webhooks), `HOOK-01` (hooks inherit the process environment including secret variables, with no policy), `NOTIF-01` (no conflict rejection, critical fallback, cooldown, quiet hours or digest), `RET-01` (no feed pause/resume/archive states) and `RET-02` (shared, protected and unknown objects do not block deletion). Their reasons are recorded in `docs/release/traceability.md`. Seven of these are critical: `EP-02`, `TRACE-01`, `STORE-01`, `BACK-02`, `HOOK-01`, `RET-01` and `RET-02`; they block the release gate and need their owning tickets or follow-ups before release.

Verification: `go test ./...`, both `node --test` suites, the opt-in real S3 tests against RustFS, `go fmt ./...`, `golangci-lint run` and `make test` passed. The migration and recovery rehearsal is recorded in `docs/release/rehearsal.md`.

## Limits

- The two deferred scenarios were approved by the repo owner (`josh`) on 2026-12-17; both remain owned by P8-2 and P8-3.
- Failed scenarios are reported honestly rather than deferred because they are missing implementation or critical gates, and P8-1 does not change product behaviour.
- The opt-in S3 tests were run against a disposable RustFS container and removed afterwards; no real provider calls are used for provider-facing scenarios.
