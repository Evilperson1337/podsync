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

The eight scenarios initially recorded as failed were all remediated on `admin-ui` on 2026-12-18: `EP-02`, `TRACE-01`, `STORE-01`, `BACK-02`, `HOOK-01`, `NOTIF-01`, `RET-01` and `RET-02`. Their fixes and tests are described in `docs/release/traceability.md` under "Remediated scenarios (follow-up to P8-1)" and in the follow-up sections of the owning tickets. The table now records 29 passed, 0 failed and 0 deferred; no critical scenario is failed or deferred.

Verification: `go test ./...`, both `node --test` suites, the opt-in real S3 tests against RustFS, `go fmt ./...`, `golangci-lint run` and `make test` passed. After the remediation merge, the same Go, Node and lint gates plus `npm test` (222 Playwright tests) and targeted race tests passed; migrations 0022, 0023 and 0024 were added by the fixes. The migration and recovery rehearsal is recorded in `docs/release/rehearsal.md`.

## Limits

- P8-1 itself did not change product behaviour; the eight failed scenarios were fixed afterwards by follow-up changes recorded in the owning tickets and `docs/release/traceability.md`.
- UI-01 and A11Y-01 were deferred to P8-2 and P8-3 with owner approval on 2026-12-17 and are now passed.
- The opt-in S3 tests were run against a disposable RustFS container and removed afterwards; no real provider calls are used for provider-facing scenarios.
- Follow-up verification of provider-facing paths uses mocks/fixtures; the details of each remediation's limits are in its ticket follow-up section.
