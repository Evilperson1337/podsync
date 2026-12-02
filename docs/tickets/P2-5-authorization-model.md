---
id: P2-5
title: Authorization model, roles, recovery admin, and typed errors
phase: 2
status: closed
assignee: josh
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 2, work package 2.5
---

## Goal

Define the roles, the single authorization function, and the error contract, without building sessions yet (that is phase 3).

## Acceptance criteria

- Two installation-wide roles exist: administrator and listener. Per-feed grants are not built.
- One authorization function is the only check that routes call.
- A recovery administrator is created on first run.
- Group mapping is read from deployment configuration. A user with no matching group has no role.
- Errors are typed: 401 and 403 are distinct, 409 and 412 carry revision conflicts, 503 carries maintenance state, and every failure carries a correlation ID.

## Result

Done as design and types. Status: closed.

Sequencing change: the recovery administrator lives in the management store, which the plan did not open at startup until P4-7. Phase 3 needs it open for users and sessions too, and P3-2 already listed the recovery administrator. So opening the store at startup and creating the recovery administrator on first run moved to P3-2. P4-7 keeps only the feed seed.

What was built:

- **Roles and `Authorize`** (`pkg/authz`): administrator and listener, installation-wide, plus no role for a signed-in user in no listed group. `Authorize(principal, action)` returns nil, `ErrUnauthenticated` (401), or `ErrForbidden` (403). Public reads are open to anyone; own-state actions need listener or higher; management needs administrator. Unknown actions are refused.
- **Group mapping** (`[access]` with `administrator_groups` and `listener_groups`): deployment tier, so read-only in the UI. `authz.RoleForGroups` gives administrator when a user is in both lists, and no role when a user matches neither. Empty group names are rejected.
- **Typed API errors** (`pkg/apierror`): every failure has a kind with one status. 401 and 403 are distinct. 409 and 412 carry the current revision. 503 carries a maintenance flag and `Retry-After`. 422 carries field errors. An untyped error becomes a generic 500 and its text is not sent. `Middleware` gives every request a correlation ID, keeping a well-formed one from the caller, and `Write` always sends one.
- **Users and the recovery administrator** (`pkg/mgmtstore/users.go`, migration `0003_users.sql`): local accounts with hashed passwords. `EnsureRecoveryAdmin` creates the recovery administrator once and never replaces it. The schema itself refuses a second recovery account and a recovery account that is not an administrator.

Tests: `pkg/authz` (every role and action, and group mapping), `pkg/apierror` (each kind's status, revisions, maintenance, field errors, no leaked error text, correlation IDs), `cmd/podsync/access_test.go`, and `pkg/mgmtstore/users_test.go`. The tier coverage test caught the new `[access]` section before it had a tier. The parity golden files gained the `Access` key only.

`make test` passes with 21 packages. `golangci-lint run` reports 0 issues.

Not done, and where it went:

1. **Routes do not call `Authorize` yet.** That is P3-4, which now names `authz.Authorize`, `apierror.Write`, and `apierror.Middleware`.
2. **The recovery administrator is not created at first run yet.** Moved to P3-2, with opening the store at startup.

Confirmed by the user: the `[access]` section with `administrator_groups` and `listener_groups`, the four action names (`read_public`, `read_own`, `write_own`, `administer`), and 422 for validation errors.
