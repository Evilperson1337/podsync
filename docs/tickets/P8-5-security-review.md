---
id: P8-5
title: Independent security review of phases 3 and 6
phase: 8
status: closed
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

At the first review (`53a6f84`), all nine findings were open; they were subsequently fixed and
re-tested at `a1e9961`, with the R-01 `web_ui` regression fixed and re-tested at `7dc7c3e` as
recorded below. Original evidence is in
`docs/release/security-review.md`:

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

## Re-test after fixes (2026-12-18)

The worktree was fast-forwarded to `a1e9961` with fixes for SEC-01 through SEC-09. An independent re-test (no product/test edits, synthetic fixtures under `/tmp/opencode`) verified every original finding with concrete temporary PoCs and the focused Go/Node gates. Full details and evidence are in `docs/release/security-review.md` under "Re-test after fixes".

- **SEC-01:** resolved. Config GET/validate/save/invalid-save/import/export responses contain only masked secrets (token arrays, password hash, OIDC secret); internal save of a new secret still writes the config file; preview/error/reload_error masking verified.
- **SEC-02:** resolved. Local storage rejects traversal, backslashes, encoded backslashes, absolute/drive/control/dot paths and symlink escapes; valid nested names work; Windows cross-compilation succeeded (`go test -c` for `pkg/fs`, `services/web`, `pkg/feed`).
- **SEC-03:** resolved. Directories, staged files, unpublished RSS/OPML/enclosures and traversal return 404 with no names or bytes; published files serve. Re-tested with `web_ui = true` after `7dc7c3e`.
- **SEC-04:** resolved. Unsafe feed IDs and `custom_format.extension` rejected by config load (`--check-config`), admin validate/save and import with field errors; valid IDs (`my show`, `news.daily`) and `m4a` accepted.
- **SEC-05:** resolved. `shell = "none"` reports direct mode, never invokes a shell for shell-like single strings, and multi-argument direct commands still work.
- **SEC-06:** resolved. Messages/fields are redacted before log capture; `/api/logs`, `/api/logs/download`, `/api/status`, updater fields and youtube-dl log output retain hosts/paths but no URL-query/bearer/secret values.
- **SEC-07:** resolved. Existing `0644` management DB is tightened to `0600`; fresh DB, WAL/SHM, migration backups, snapshots and restore copies are `0600` (non-Windows tests).
- **SEC-08:** resolved. Legacy `server.data_dir` is used as the media root for recovery validation; vault/identity inside media are refused and valid outside paths pass.
- **SEC-09:** resolved. Atomic disable/reset + session deletion and session validation refuse disabled/missing local accounts (deleting surviving rows) while OIDC-only sessions remain valid.

**Commands run:** targeted package tests and focused re-test tests (`go test -count=1`), `go test ./...`, `go test -race` on all touched packages, `node --test services/webui/` (527 passed), `node --test services/admin/ui/` (7 passed), `gofmt -l .` (clean), `golangci-lint run` (0 issues), `go build` to `/tmp/opencode`, and Windows cross-compilation of `pkg/fs`, `services/web` and `pkg/feed`. After `7dc7c3e`, `go test ./...`, targeted `go test -race`, the Node suites and lint were rerun, and a synthetic `web_ui = true` binary fixture verified `/` and `/index.html` return the 30,061-byte embedded page while unpublished/staged/directory/traversal paths remain 404. Playwright was not rerun by this reviewer; the main session reports it passed on the merged tree.

### Regression R-01 (resolved in `7dc7c3e`)

With `server.web_ui = true`, the public server previously served the embedded page at `/` and `/index.html` (old binary `53a6f84`: `200`, 30,061 bytes). On `a1e9961`, both returned `404` because `publicFileSystem` passed relative `index.html` while `Local.Open`'s special case checked `/index.html`, and root directory access was rejected. `7dc7c3e` registers explicit `GET /` and `GET /index.html` handlers when `server.web_ui` is enabled, serving the embedded `html/index.html` without re-enabling directory listings or storage-root index files. Re-tested with a synthetic built-binary fixture: `/` and `/index.html` returned `200`, `30,061` bytes, byte-identical to `html/index.html`; directories, staged files, unpublished feed files, traversal paths and the storage-root `index.html` marker were not served (`404`/no leaks); published files served normally. A test covers `web_ui = true`.

## Status

Closed: SEC-01 through SEC-09 are fixed and re-tested, and regression R-01 is fixed in `7dc7c3e` and re-tested. All acceptance criteria are met.
