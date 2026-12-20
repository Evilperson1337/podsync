---
id: P3-2
title: Local accounts, recovery administrator, and Basic auth deprecation
phase: 3
status: closed
assignee: josh
depends_on: P2-5
source: docs/wayfinder/PLAN.md, Phase 3, work package 3.2
---

## Goal

Provide local sign-in that works even when the identity provider is down.

## Acceptance criteria

- Local account passwords are stored as hashes.
- A recovery administrator is created on first run, and it can sign in while the identity provider is unreachable.
- HTTP Basic auth is kept only for scripts, and the admin UI marks it as deprecated.
- The existing `password_hash` migrates into the first local administrator.
- Moved here from P2-5 and P4-7: Podsync opens the management store at startup, so its migrations run then. Users and sessions live in the store, so it must be open from this phase. Feed seeding still waits for P4-7.
- On first run, the recovery administrator is created with `mgmtstore.EnsureRecoveryAdmin` (built in P2-5), using the first-run password hash.

## Result

Done. Status: closed. Scope confirmed by the user before building: the database file location, backend plus a notice instead of a sign-in page, and creating the recovery administrator only from an existing hash.

What was built:

- **Management database at startup** (`cmd/podsync/management.go`, `main.go`): Podsync opens it on every start, so migrations run then, and each backup is logged. The new deployment setting `[database] management_file` defaults to `management.db` in the directory that holds `[database] dir`, so it lands on the same volume as the episode database.
- **Recovery administrator**: created once from `admin.password_hash` on the first start of this version. On a first run that is the generated temporary password; on an existing password-mode install it is the operator's own, which is how the old Basic password moves into the first local administrator. It is never replaced afterwards. Without a hash, a warning explains how to set one, and only when the admin interface is enabled.
- **Local accounts** (`pkg/mgmtstore/users.go`): passwords stored as bcrypt hashes only. Added `CreateUser`, `SetUserDisabled`, and `HasRecoveryAdmin`.
- **Sign-in endpoints** (`services/admin/session_api.go`): `POST`, `GET`, and `DELETE /api/v1/session`. They sit outside the Basic and proxy check, keep the CSRF header check, and answer with typed errors. Every sign-in attempt counts against the address, and every failure against the account. A failed lookup still runs bcrypt, so timing does not reveal whether an account exists. Disabled accounts and listeners cannot sign in to the admin interface.
- **Sessions alongside the existing modes**: a valid administrator session is accepted on every admin route, in addition to Basic or proxy credentials.
- **Basic auth deprecated in the UI**: password mode shows a notice above every view. Basic stays for scripts.
- **Docs**: `docs/admin.md` describes the new limits, the management database, the recovery administrator, and why session cookies need HTTPS away from `localhost`.

Tests: 7 in `services/admin/session_api_test.go`, 4 in `cmd/podsync/management_test.go` (including signing in as the recovery administrator through the server as `main` builds it), and 1 more in `pkg/mgmtstore/users_test.go`. The parity golden files gained `ManagementFile` only. `make test` passes with 23 packages. `golangci-lint run` reports 0 issues.

Smoke test of the built binary: a fresh start created the database and the recovery administrator; signing in returned 200 with a `Secure` cookie; `/api/me` answered 200 with the session and 401 without; a wrong password returned 401.

Not done, and where it went:

1. **No browser sign-in page.** By the user's choice, it comes with the P3-6 user screens.
2. **The UI notice has no automated test.** The two existing JS tests still pass.

Found while testing:

- **A fresh install got one backup per migration, of an empty database** (four files on first start). Fixed afterwards by the user's choice: a brand-new database (version 0, no tables) now skips backups on its first run. Upgrades still back up before each migration.

## Security review follow-up (P8-5)

- SEC-09: account disable and password reset now update the user and delete that user's sessions in one transaction (`SetUserDisabledAndEndSessions`, `SetPasswordHashAndEndSessions` in `pkg/mgmtstore/users.go`). The Users API uses them, and the Account page's own password change uses the atomic reset before issuing the fresh session, preserving its existing behavior.
- Tests: `TestDisableAndEndSessionsIsAtomic` and `TestPasswordResetAndEndSessionsIsAtomic` inject a failing session-delete trigger and confirm the account update rolls back; `TestDisabledAccountSessionRowBypassingEndSessionsIsRefused` covers the HTTP path.
