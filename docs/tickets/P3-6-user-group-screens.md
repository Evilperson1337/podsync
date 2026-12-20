---
id: P3-6
title: User and group screens in the current admin UI
phase: 3
status: closed
assignee: josh
depends_on: P3-2, P3-4
source: docs/wayfinder/PLAN.md, Phase 3, work package 3.6
---

## Goal

Let an administrator manage accounts before the new shell exists. These screens are rebuilt in phase 4 and phase 6.

## Acceptance criteria

- An administrator can create a local account, disable it, and reset its password.
- A disabled account cannot sign in, and its existing session ends.
- The group mapping screen shows the configured mapping read-only, with no way to edit it.

## Result

Done. Status: closed.

What was built:

- **Account API** (`services/admin/users_api.go`), registered only when sign-in sessions are on: list accounts (never with hashes), add one, disable or enable one, and reset a password. Disabling and resetting end the account's sessions. The recovery administrator can't be disabled (`422`), so one way in always works. `GET /api/v1/access` returns the `[access]` group mapping read-only; there is no endpoint to change it.
- **One store adapter** (`services/admin/store_users.go`): `admin.StoreUsers` replaces the two copies that lived in `cmd/podsync` and the tests. `pkg/mgmtstore` gained `ListUsers` and `SetPasswordHash`.
- **Browser sign-in page** (`ui/login.html`, `ui/login.js`): a page opened without credentials gets a `303` to `/login.html` instead of a Basic prompt. API, `/debug/` and requests carrying credentials are unchanged, so scripts using Basic keep working. The page, its script and the stylesheet are the only files served without sign-in. It shows the OIDC link when OIDC is on (`GET /api/v1/session/methods`).
- **Users screen** (`ui/users.js`): the account table with actions, an inline password form, the add form with field errors, and the read-only mapping. The tab shows only when sessions are on. **Sign out** shows only for a session.
- **Basic notice**: shown only when this browser signed in with Basic. Before, it showed whenever `auth = "password"`, even after a session sign-in.

Tests:

- `services/admin`: `TestListUsersNeverSendsHashes`, `TestCreateUserThenSignIn`, `TestCreateUserValidation`, `TestDisableEndsSessionsAndBlocksSignIn`, `TestRecoveryAdministratorCannotBeDisabled`, `TestResetPasswordEndsSessions`, `TestUnknownUserIs404`, `TestGroupMappingIsReadOnly`, `TestBrowserWithoutCredentialsIsSentToSignIn`, `TestSignInPageIsPublic`.
- `pkg/mgmtstore`: listing and password changes.
- JS: `login_test.js` (failure messages), `users_test.js` (which actions each account gets; field errors).
- **Browser run** against the built binary in headless Chromium, 13 checks, all passed: no credentials leads to the sign-in page; a wrong password shows a message; signing in loads the UI with Users and Sign out and without the Basic notice; the cookie is `Secure`, `HttpOnly`, `SameSite=Strict`; the recovery administrator is listed with no Disable button; the mapping shows; a short password gets the field error; an account is added and disabled; no horizontal scroll at 390px; Sign out returns to the sign-in page and the API then answers `401`.

`make test` passes. `golangci-lint run` reports 0 issues.

Not done:

1. **The Basic notice has no automated test.** It was checked in the browser run only.
2. **Listener accounts can be created but have nowhere to sign in yet.** The listener UI comes in phase 6.
