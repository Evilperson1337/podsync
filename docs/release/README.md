# Phase 8 release package

Everything a maintainer needs to approve, deploy and roll back the admin UI redesign release.
The candidate revision is `247bb55e4343e1ff67a6c6caa82636be5115919e` (`admin-ui`). Written owner
approval is pending in [`approval.md`](approval.md); nothing releases until it is approved.

## Documents

| Document | What it covers |
|---|---|
| [`notes.md`](notes.md) | Release notes: scope, verification results, upgrade notes, and the statement that provider calls were mocked |
| [`deployment.md`](deployment.md) | Build, prerequisites, configuration, admin auth and TLS, storage, Recovery Vault, Docker, upgrade procedure, run modes and checklist |
| [`rollback.md`](rollback.md) | Rolling back the binary, configuration, management store schema, storage migration and Recovery Vault restore, plus what cannot be rolled back |
| [`approval.md`](approval.md) | The written approval record (pending owner signature) |
| [`limitations.md`](limitations.md) | Complete consolidated list of remaining limitations and verification gaps |
| [`traceability.md`](traceability.md) | P8-1 map of the 29 acceptance scenarios to tests, fixtures and results (29 passed, 0 failed, 0 deferred) |
| [`browser-suite.md`](browser-suite.md) | P8-2 Playwright suite and result (23 routes at 390/768/1024/1440 px) |
| [`accessibility.md`](accessibility.md) | P8-3 axe-core result (zero WCAG 2.2 AA violations) and manual checks |
| [`design-score.md`](design-score.md) | P8-4 rubric scores and per-workspace evidence (all routes ≥ 90, lowest 92.0) |
| [`security-review.md`](security-review.md) | P8-5 independent review, nine findings and the `web_ui` regression, all resolved and re-tested |
| [`rehearsal.md`](rehearsal.md) | P8-6 migration and recovery rehearsal, with the release-candidate rerun (61 checks, schema 14 → 24, rollback performed); [2026-12-18 log](rehearsal-2026-12-18.log), [2026-12-17 log](rehearsal-2026-12-17.log) |

## Approval gate

`scripts/check-release-approval.sh` (also `make release-check`) fails while
[`approval.md`](approval.md) is pending. It requires `status: approved`, an owner, an ISO date and
a revision that is an ancestor of the revision being released, with no product changes after it.
The `release-approval` job in `.github/workflows/release.yml` runs the same script before the
publish job, so a `v*` tag cannot publish without a passing record. The operator runs it before a
manual deployment as well.

## Phase 8 gate status

| Ticket | Gate | Status |
|---|---|---|
| P8-1 | Traceability of 29 acceptance scenarios | closed (29 passed, 0 failed, 0 deferred) |
| P8-2 | Playwright browser suite | closed (222 tests passed at the candidate) |
| P8-3 | Accessibility (axe-core and manual checks) | closed (0 violations) |
| P8-4 | Design scoring | closed (all 23 routes ≥ 90; follow-up fixed the Ledger skeleton and link-colour findings) |
| P8-5 | Independent security review | closed (9 findings and 1 regression resolved) |
| P8-6 | Migration and recovery rehearsal | closed (61 checks, rerun at the candidate) |
| P8-7 | Release package and written approval | open, package complete, awaiting owner signature |
