---
id: P4-9
title: Make the first-run password work on the sign-in page
phase: 4
status: open
assignee: unassigned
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
