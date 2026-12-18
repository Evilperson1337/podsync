---
status: accepted
---

# The recovery administrator follows admin.password_hash until its first password change

First-run setup saves the new admin password as `admin.password_hash`, but the recovery administrator was created from the temporary hash and never changed afterwards. After setup and a restart, HTTP Basic took the new password and the sign-in page still took the temporary one (P4-9). We decided that at each start, while the recovery administrator's password still comes from the configuration, a different `admin.password_hash` replaces it and ends the account's sessions. The first password change in Podsync (the Account page or a reset on the Users screen) clears the `users.password_from_config` marker, and from then on the configuration never replaces that password.

## Considered options

- **Setup also changes the account's password**, through `POST /api/v1/session/password` with the temporary password as the current one. Rejected: setup would have to ask for the temporary password again, it fails when setup runs over HTTP Basic (only a password session can change a password), and the old setup view needs the same change. The two passwords would also take effect at different times: the sign-in page at once, HTTP Basic after a restart.
- **The configured hash always wins.** Rejected: it would undo a password someone changed on the Account page.

## Consequences

- One server change fixes both setup views and also covers editing `admin.password_hash` by hand. Both sign-in paths change at the same restart, so "takes effect after restart" is true for both.
- Whoever can write the configuration file can set the recovery administrator's password until it is first changed in Podsync. They can already set the HTTP Basic password, so this gives them nothing new.
- Migration 0006 sets the marker only on a recovery account that was never updated (`updated_at = created_at`), so an upgrade cannot undo a password changed before it.
- With no `admin.password_hash`, the account is left as it is.
