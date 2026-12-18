---
id: P8-7
title: Release package and written approval
phase: 8
status: open
assignee: unassigned
depends_on: P8-1, P8-2, P8-3, P8-4, P8-5, P8-6
source: docs/wayfinder/PLAN.md, Phase 8, work package 8.7
---

## Goal

Assemble everything a maintainer needs to approve and roll back a release.

## Acceptance criteria

- Release notes state that provider calls were mocked.
- Deployment instructions and rollback instructions are written.
- The approval record names the repo owner, the date, and the revision released.
- The list of remaining limitations is complete.
- Nothing deploys without the approval record.

## Result

The release package is assembled at candidate revision
`247bb55e4343e1ff67a6c6caa82636be5115919e` (`admin-ui`, 282 commits after `v3.0.1`):

- `docs/release/README.md` indexes the package.
- `docs/release/notes.md` holds the release notes and states that all provider calls and
  provider-facing scenarios were mocked, with no production data or live credentials used. It
  summarizes the phases 1-7 changes, the P8-5 hardening, verification results and upgrade notes.
- `docs/release/deployment.md` covers prerequisites, artifacts, directories, configuration tiers,
  admin authentication and TLS, OIDC, storage and S3 migration, Recovery Vault, hooks, outbound
  policy, Docker, the upgrade procedure, run modes, observability and a checklist.
- `docs/release/rollback.md` covers binary, configuration, management store schema (schema 24,
  pre-migration backups), storage migration and Recovery Vault rollback, plus what cannot be
  rolled back and how to verify.
- `docs/release/approval.md` records `owner: josh`, the candidate revision, and pending
  `status` and `date` fields with the approval statement and signature block. The owner fills
  the date and status; the record is not signed on the owner's behalf.
- `docs/release/limitations.md` consolidates the remaining limitations from every gate document
  and ticket limits: mocked providers, absent listener server and variants, public feed reads,
  legacy interface, the remaining plainer administrative workspaces (the Ledger skeleton and
  link-colour findings were fixed in the P8-4 follow-up), no real screen reader, Windows and macOS
  runtime gaps, storage migration and S3 limits, backup and restore limits, feed lifecycle and
  deletion limits, notification limits, security residual observations, forward-only schema,
  release process and verification coverage.
- `scripts/check-release-approval.sh` (also `make release-check`) is the concrete release gate. It
  fails while the record is pending and requires `status: approved`, a named owner, an ISO date,
  and a revision that is an ancestor of the released revision with only release-package files
  changed after it. `.github/workflows/release.yml` runs it in a `release-approval` job that the
  `publish` job depends on, so a `v*` tag cannot publish without a passing record.

Gate results at the candidate (2026-12-18): `gofmt -l .` clean, `golangci-lint run` 0 issues,
`go test ./...` passed, `go test -race` passed on the security-touched packages, `node --test
services/webui/` 528 passed, `node --test services/admin/ui/` 7 passed, `PODSYNC_E2E_DIR=...
npm test` 222 Playwright tests passed, the approval script fails as expected while pending (a
simulated approved record passed, then was restored to pending), and the rehearsal was rerun at
the candidate with 61 checks passing, schema 14 to 24, with the rollback performed and recorded in
`docs/release/rehearsal.md`, and the design-score capture was rerun after the P8-4 follow-up with
0 visible skeletons and 0 off-palette links on all routes.

The ticket stays **open** until the repo owner signs `docs/release/approval.md` for the released
revision and date. No tag was created.
