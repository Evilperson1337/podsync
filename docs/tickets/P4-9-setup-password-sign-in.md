---
id: P4-9
title: Make the first-run password work on the sign-in page
phase: 4
status: closed
assignee: josh
depends_on: P3-2, P4-6f
source: found while building P4-6f
triage: needs-triage
---

## Goal

After first-run setup and a restart, the password chosen in setup works only for HTTP Basic. The sign-in page still takes the temporary password, which Podsync printed once.

Setup saves the new hash to `admin.password_hash`. The recovery administrator in the management store was created from the temporary hash on the first start, and `ensureRecoveryAdmin` never changes it afterwards (P3-2, `cmd/podsync/management.go`). The old setup view and the new one (`/app/setup`) both behave this way, so both say "The new admin password takes effect after restart", which is true only for Basic sign-in.

Seen in P4-6f's browser run: after setup and a restart, Basic sign-in with the new password answered 200 and with the temporary password 401. Session sign-in with the new password answered 401 and with the temporary password 200.

Until this is fixed, an administrator can change the recovery administrator's password on the Account page (`/app/account`), giving the temporary password as the current one.

## Acceptance criteria

- After first-run setup and a restart, the sign-in page accepts the password chosen in setup and refuses the temporary one.
- The first-run decision is recorded: either setup also changes the recovery administrator's password (for example through `POST /api/v1/session/password` while the temporary password is still current), or the recovery administrator follows `admin.password_hash` until its first password change.
- The setup page's words match what happens.

## Decision

The recovery administrator follows `admin.password_hash` until its first password change in Podsync, recorded in [ADR 0001](../adr/0001-recovery-administrator-follows-password-hash.md). Having setup change the account's password through `POST /api/v1/session/password` was rejected: setup would have to ask for the temporary password again, it cannot work when setup runs over HTTP Basic, the old setup view would need the same change, and the sign-in page would change at once while HTTP Basic waited for a restart. Following the configuration fixes both setup views with one server change, and both sign-in paths change at the same restart.

## Result

- **Marker** (`pkg/mgmtstore/migrations/0006_recovery_password_from_config.sql`). `users.password_from_config` is 1 while the recovery administrator's password still comes from the configuration. A recovery account stored before the migration gets 1 only if it was never updated (`updated_at = created_at`), so an upgrade does not undo a password someone already changed.
- **Each start** (`mgmtstore.EnsureRecoveryAdmin`, `cmd/podsync/management.go`). It returns what it did: `RecoveryCreated`, `RecoveryPasswordUpdated` or `RecoveryUnchanged`. While the marker is 1 and the configured hash differs, one transaction replaces the hash and deletes the account's sessions, so the temporary password's sessions end. The log says the password now matches `admin.password_hash` and names no password or hash. With no `admin.password_hash`, the account is left as it is. It never renames the account.
- **First change in Podsync** (`mgmtstore.SetPasswordHash`). The Account page and a reset on the Users screen both go through it. It clears the marker, so later starts keep that password whatever the configuration says.
- **Setup's words** (`services/webui/setup.js`). "The new admin password takes effect after restart" is now true for both sign-in paths. Done no longer says the sign-in page keeps the temporary password. It says to sign in with the new password after the restart, that the temporary one stops working and its sessions end, and that a password already changed on the Account page stays. The old setup view's message was already true and is unchanged.
- **Unchanged.** Sign-in, the login limits and lockouts, and the password change endpoint.
- **Tests.** `TestSetupPasswordWorksOnTheSignInPageAfterRestart` simulates the restart with the real store file and the admin server built as main builds it. After the restart, the setup password gets `200` and the temporary one `401` from session sign-in and HTTP Basic, and the temporary password's session cookie gets `401`. `TestAccountPagePasswordSurvivesRestart` changes the password through `POST /api/v1/session/password`, restarts with the same configuration, and the Account page password still signs in while the configured one gets `401`. Store tests: `TestEnsureRecoveryAdminFollowsTheConfiguredHash` (other accounts keep their sessions; a second run changes nothing), `TestEnsureRecoveryAdminKeepsAPasswordChangedInTheStore`, `TestMigrationKeepsChangedRecoveryPasswords`. With the `UPDATE` removed from migration 0006, or with `SetPasswordHash` not clearing the marker, the matching test fails.

**Browser run** against the built binary in headless Brave, over CDP (scratch scripts, outside the repository). A fresh start with no configuration file printed the temporary password once. Sign-in with it opened `/app/setup`. Setup with a new password reached Done, which showed the new wording, and the new password was not in the page, URL, `localStorage`, `sessionStorage` or cookies. Before the restart: session and Basic sign-in with the temporary password `200`, with the new one `401`. After the restart: the new one `200` for both, the temporary one `401` for both. The log said the recovery administrator's password now matches `admin.password_hash`. In the browser, the old session was gone (`/app/account` led to the sign-in page), the sign-in page said "Wrong username or password." for the temporary password, and the new one opened the Account page. Then the password was changed through the Account page's endpoint and Podsync restarted again: the changed password `200`, the setup password `401`. Neither password nor the hash appeared in the log, apart from the first-run banner that prints the temporary password to stdout. The console showed no errors.

Not done:

- The login form (`services/admin/ui/login.html`) has no `method="post"`. A submit before `login.js` loads sends the username and password as a query string in a `GET`. The browser run hit this once by submitting too early. It predates this ticket and is not fixed here.
