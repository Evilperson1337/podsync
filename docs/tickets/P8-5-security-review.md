---
id: P8-5
title: Independent security review of phases 3 and 6
phase: 8
status: open
assignee: unassigned
depends_on: P3-6, P6-7
source: docs/wayfinder/PLAN.md, Phase 8, work package 8.5
---

## Goal

Get an independent check of the highest-risk areas before release, as decided in `0019`.

## Acceptance criteria

- An independent review covers sign-in, sessions, route authorization, backups, probes, and hooks.
- Every finding is fixed and re-tested, or accepted in writing by the repo owner.

## Result

Independent review completed on the `p8-5-security-review` worktree at `53a6f84` (based on
`admin-ui`). The full report, evidence, reproduction notes and verified-control list are in
`docs/release/security-review.md`. The review did not modify product code or tests, made no
provider calls, and used only synthetic temporary fixtures.

All targeted Go tests, the full `go test ./...`, targeted `go test -race`, and both Node unit
suites passed. The review verified sign-in (local/Basic/proxy/OIDC), session cookies/timeouts/
audience/revocation/CSRF, the admin route authorization matrix, public route separation and S3
redirects, backup encryption/rehearsal/restore/rollback, outbound probe/webhook policy, hook
allow-list/direct-shell/environment policies, evidence redaction and the P8-1 findings/deletion/
restore-gate changes.

## Findings

Nine findings are open; none are fixed or accepted in writing yet (details and evidence are in
`docs/release/security-review.md`):

- **SEC-01 High:** Config validate, save and import responses disclose write-only secrets
  (API tokens, admin password hash, OIDC secret) in `validation.preview` and import documents.
- **SEC-02 High:** Local public storage path traversal via backslash paths on Windows
  (unauthenticated file read and unpublished-gate bypass).
- **SEC-03 Medium:** Public local storage directory listings and staged temporary publication
  files bypass unpublished-feed gating/reveal unpublished feed names and publication names.
- **SEC-04 Medium:** Feed IDs and `custom_format.extension` are unvalidated path components,
  allowing admin-configured writes/deletes/reads outside storage root.
- **SEC-05 Low:** `shell = "none"` does not force direct execution and still runs `/bin/sh -c`.
- **SEC-06 Medium:** Logs and `/api/status` expose unredacted URL queries/error values that can
  carry API keys or tokens.
- **SEC-07 Low:** Management database and migration backups are created with default mode 0644.
- **SEC-08 Low:** Deprecated `server.data_dir` bypasses recovery vault/identity path restrictions.
- **SEC-09 Low:** Account disable/password reset and session deletion are two writes; a failure
  or cancellation between them leaves a disabled/reset account's session valid.

## Status

Open pending fixes and re-tests of SEC-01 through SEC-09, or written owner acceptance for any
finding the owner chooses to accept. Re-test should verify the API secret masking, public storage
path handling/directory handling, config path validation, hook `shell = "none"`, diagnostic
redaction, database permissions, legacy recovery validation and session revocation failure path.
