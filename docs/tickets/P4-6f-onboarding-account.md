---
id: P4-6f
title: Onboarding and account workspace
phase: 4
status: closed
assignee: josh
depends_on: P4-6a
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Onboarding and account workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-onboarding-v3.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-onboarding-v3.png, -account.png, -login.png, -import.png, -failure.png, -mobile.png)
- Old screen it replaces: the first-run setup view (`setup` in `ui/app.js`) and sign-in handling

## Data

`GET /api/me` (add the fields the screen needs), first-run setup endpoints (`Setup` option), `GET/POST /api/v1/session`, `GET /api/v1/users` for the signed-in user's own row. User and group management stays in the old Users screen until the Control Room (phase 6) replaces it.

## Acceptance criteria

- First-run setup works end to end in the new interface with the same outcomes as the old one, including its warnings.
- The account page shows who is signed in, their role and how they signed in, and offers Sign out and a password change for local accounts.
- Import and invite views in the handoff are built only where a backing feature exists; the rest is listed as not built, with its owning ticket.
- The sign-in page keeps its current behaviour; restyling it to match is optional and must not weaken it.
- Meets every shared check in `P4-6-phase4-workspaces.md`.

## Result

Done. Status: closed.

What was built:

- **First-run setup** (`services/webui/setup.js`, at `/app/setup`, administrator only). The old setup view in steps: Defaults (global keep most recent episodes, and the Rumble `cookies.txt` when the server takes uploads), Secure (new admin password, typed twice, at least 12 characters), Review, then Done. It saves exactly as the old view did, through the same API: `POST /api/password-hash`, `POST /api/rumble-cookies`, then `PUT /api/config` with the revision the page loaded, changing only `cleanup.keep_last`, `providers.rumble.cookies_file` and `admin.password_hash`. No feed is created. The old view's warnings are kept: no feed is created, and the new admin password takes effect after restart. Done also says that this is the HTTP Basic password and that the sign-in page keeps the temporary one until it is changed on the Account page (P4-9).
- **Routing.** While `/api/me` `setup` is true, an administrator who opens `/app/` is sent to `/app/setup` (`firstPath` in `routes.js`), and setup is in the navigation (`navFor(role, {setup})`). Deep links are followed as they are. After setup, `/app/setup` shows "Setup is complete" with the way to the Library.
- **Setup states.** The step is in the address (`?step=secure`), and Back, Forward and reload work. A step's errors are drawn in place, focused and counted in an announcement. The server's refusals land on their field: the password-hash refusal under the password, a refused cookies file under its field, and `422` issues from the configuration placed by path. A `409` renders `conflict`; Compare shows this setup and the newer file side by side, and "Apply my settings to the newer version" builds the same setup on it. With no connection the values stay, a retryable `failure` says nothing was saved, and the draft keeps the step and the retention only. Passwords and the file never go in a draft, the address, an announcement or the review. `canLeave()` asks while anything is typed.
- **Account** (`services/webui/account.js`, at `/app/account`, both roles). It shows the name, role, how the user signed in (local password session, OIDC session, HTTP Basic, reverse proxy, or a session from before Podsync recorded it), the admin sign-in mode and the version. For a session it shows when the session started, the 30-minute idle limit and the time it ends at the latest, plus Sign out. It reads `GET /api/v1/session` only for a session: for Basic and proxy that endpoint answers `401`, which would end the shell's session. Sign out (`signOut`, shared with the account menu) stops playback, then sends `DELETE /api/v1/session`, then opens the sign-in page.
- **Change password** for a local account signed in with its password: current password, new password and repeat. A wrong current password is shown on that field, a short new password on its field (checked in the browser, and by the server), a lockout as a `failure` with its reference and no Try again, and no connection as a retryable `failure`. Success clears the three fields and announces that every other session ended. For OIDC, Basic and proxy sign-in, the form is replaced by where the password is managed. A `409` from the server hides the form too.
- **Server: how a request signed in.** Sessions store a `method` (`password` or `oidc`, migration `0005_session_method.sql`; older sessions read as empty), and `authz.Principal` carries `Method` for sessions, Basic and proxy alike. `/api/me` adds `auth_method`. `GET /api/v1/session` adds `method`, `started_at`, `expires_at` and `idle_timeout_seconds`. Both additions are backward compatible.
- **Server: `POST /api/v1/session/password`** with `{current_password, new_password}`. Its security behaviour:
  - It is on the protected mux, so it goes through sign-in, the `X-Podsync-Admin` check and the single `authorize` wrapper (administrator). `TestEveryAdminRouteIsAuthorized` covers it: `401` without sign-in, `403` for a listener.
  - The account is always the session's user. The path names nobody, and the body has no username field, so a `username` in the body is ignored.
  - Only a session with method `password` may use it. OIDC, Basic and proxy sign-in get `409` saying where the password is managed. This also covers an OIDC user whose name matches a local account. A session from before methods were recorded gets `409` asking the user to sign in again with their password.
  - Throttling is the sign-in limiter itself (`pkg/loginlimit`, the same instance). `Allow(user, address)` runs first. Every attempt that reaches the password check counts against the address. Every wrong current password counts against the account. Five wrong passwords in 15 minutes lock the account for 15 minutes, for sign-in too, from every address. A correct current password clears the account's failures (`RecordSuccess`), exactly as sign-in does. Requests that fail validation (missing current password, new password under 12 characters) are refused with `422` field errors before the password check, and they count nothing.
  - A wrong current password is `403` "the current password is wrong", not `401`, so the shell does not end a session that is still valid. bcrypt always runs, against a dummy hash when the account cannot be found, and a disabled account fails the same way. Nothing else about the account is revealed.
  - On success the new hash is set, every session of the account ends, this one included, and the same `204` response sets a new session cookie (`Secure`, `HttpOnly`, `SameSite=Strict`, `__Host-` prefix). The browser that asked stays signed in, and a token from before the change, possibly the reason for changing, works nowhere. The cost is that the new session's 12-hour limit counts from the change.
- **Shared code.** The step rules moved from `add-feed-steps.js` to `step-flow.js` (`createStepFlow`), which Add feed and setup both use. Setup reuses Add feed's step layout, `feed-fields.js` and `config-file.js`. No new component.
- **Docs.** `docs/admin.md`: the API table (`auth_method`, `GET /api/v1/session`, `POST /api/v1/session/password`), First launch, and a "Your account" section. `docs/ui/workspaces.md` names `step-flow.js`. New ticket P4-9.

Tests:

- Go: `password_api_test.go`: `TestChangeOwnPasswordRefusals` (9 cases: not signed in, no CSRF header, wrong current, missing current, short new, not JSON, OIDC session for a local name, unrecorded method, listener), `TestBasicAndProxySignInCannotChangeAPassword`, `TestChangeOwnPasswordEndsOtherSessionsAndKeepsThisBrowserSignedIn`, `TestWrongCurrentPasswordsLockTheAccountLikeSignIn` and `TestOneAddressCannotGuessAcrossAccounts`. `session_api_test.go`: `TestSessionReportsHowAndUntilWhen` and `TestMeReportsHowTheRequestSignedIn`. `pkg/session`: `TestCurrentGivesTheSessionTimes`. `pkg/mgmtstore`: `TestSessionStoredWithoutAMethodHasNone`. `go test -race` passes for `services/admin`, `pkg/session`, `pkg/loginlimit`, `pkg/mgmtstore` and `pkg/authz`.
- JS: 434 UI tests pass, among them `setup_test.js` (21), `account_test.js` (17), `step-flow_test.js` (4) and `routes_test.js` (14, 2 new). Add feed's tests pass unchanged.

**Browser run** against the built binary in headless Chrome, with a CDP driver (`cdp.mjs`, `firstrun.mjs`, `account.mjs`, `signout.mjs`, `oldsetup.mjs`) in a `mktemp -d` scratch directory. The binary's own first-run path created the configuration, with only the ports moved by `PODSYNC__ADMIN__PORT` and `PODSYNC__SERVER__PORT`. 69 checks passed:

- **First run (30).** Sign-in, then `/app/` went to `/app/setup`. A wrong retention was caught, focused and announced. Leaving asked, and Escape stayed. Continue moved focus to the step heading, and the step was in the address. Review showed retention, cookies and "a new password is set". The password was not in the markup, the text, the address or storage. Done said saved and live, no feed created, the restart warning, the P4-9 note and the stored cookie count. The save was announced and the password fields were emptied. There was no horizontal scroll at 1440, 1024, 768 and 390, nothing animated under reduced motion, and there were no console errors or CSP violations.
- **Same result as the old view.** A second first-run instance ran the old setup view with the same inputs. Once the hash and the directory are normalised, the two `config.toml` files are identical. The stored cookies files are identical too, both mode `600`. After a restart, Basic sign-in took the new password and refused the temporary one.
- **Account (37).** `/app/account`, `/app/setup`, `GET /api/v1/session` and `POST /api/v1/session/password` answer `401` without sign-in, and a browser is sent to `/login.html?next=%2Fapp%2Faccount`. After setup, `/app/setup` said setup is complete. The Account page showed name, role, method and session times. There was no horizontal scroll at 1440, 1024, 768 and 390. The keyboard alone reached Sign out and the fields with visible focus rings. A typed password asked before leaving, and Escape returned focus to the Library link. Audio from the shell's player kept playing across Library and Account.
- **Changing the password.** A wrong current password showed on its field, was focused and announced, and the session survived. A short new password was a field error, and the server answered `422` with `fields.new_password`. Success was announced, the fields cleared and this browser stayed signed in. A second session, from a separate sign-in, ended. The old password then failed at sign-in and the new one worked. No password was in the DOM, the address or storage. Five wrong current passwords then refused the right one with the lockout message. Sign-in answered `429`, and the session stayed valid. Nothing animated under reduced motion, and the only console lines were the refusals the run caused on purpose.
- **Sign out (2).** With audio playing, Sign out on the Account page held the `DELETE /api/v1/session` request in flight. At that moment the audio was paused, its source removed and the player hidden. Afterwards `/api/me` answered `401`.

`go fmt ./...` changes nothing, `make test` passes, and `golangci-lint run` reports 0 issues.

Differences from the design (`podsync-onboarding-v3*.png`):

- The pages sit in the P4-1 shell (sidebar, account menu), not the prototype's standalone page with its "Prototype views" bar, hero column ("Your sources. Your signal.", rings) and prototype footer.
- Setup's steps are Defaults, Secure, Review and Done. The design has Start, Inspect, Secure, Review and Verify. Start ("Bring an existing installation" or "Start a new library") and Inspect (the migration inspector) have no backing feature. Verify would need a restart. The failure view ("Migration needs attention") belongs to the inspector. Setup's failures use the shared `failure` state.
- The step list is the vertical `ps-steps` that Add feed uses, not the horizontal progress bars. At 850px and below it runs across the page.
- The Account page is the administrator's. The design's listener layout ("Your listening room", tabs for Library, Subscriptions and Account), display name with Save profile, the Web sessions list with End session per device, and Recovery information are not built (see Not built). Signed in, Session and Password sections replace them. A password change requires the current password, as the design's "require reauthentication" asks.
- The sign-in page (`login.html`) is unchanged. Restyling it was optional, and leaving it keeps its behaviour, tests and CSP as they are.

Old screen coverage: the old setup view's fields (retention, cookies upload, password and repeat), rules (12 characters, must match), warnings and save path are all in `/app/setup`, and the file result is identical. Its link to the Configuration tab is replaced by Add feed and the Library. From the old shell: the signed-in name and "version · auth mode" are on the Account page. Sign out is in the account menu and on the Account page, and both stop playback first. The Basic-auth deprecation banner is the Account page's Basic note. The old setup banner's words are the setup page's lead.

Not built:

- "Manage users" link from the Account page. The old interface has no address for its Users view (`/#users` opens the Dashboard), so a link would not work. Users stays in the old interface until Control Room is rebuilt in phase 6 (`docs/wayfinder/PLAN.md` 3.6); no ticket names it yet.
- Import of an existing installation ("Bring an existing installation", the migration inspector): the old Settings Import and Export stay until P4-7.
- Invitations: no ticket owns them.
- Listener account and subscription center, and listener sign-in: the listener server (umbrella P4-6, "Open item: listener variants"; phase 6, no ticket yet). Private subscription credentials have no owner, since feed reads are public (decision `0013`).
- A list of a user's sessions with End session per device: there is no API to list sessions, and no ticket owns one.
- Display name and recovery information: no field in the account model and no ticket.
- Removing the old setup view: P4-6g.

Not done:

- The setup password does not reach the sign-in page. The recovery administrator keeps the temporary password until it is changed on the Account page. The old view behaves the same. Tracked as P4-9.
- A listener's `403` on the Account route was not checked in a browser, because the admin server refuses listener sign-in. The route coverage test checks it.
- The browser run played the tone through the shell's player directly (a signature clip served from `/api/feeds/demo/signatures/tone.wav/audio`), not through an episode's Play button, because a first-run install has no downloaded episodes. Sign out goes through `playback.stop()` either way.

## Security review follow-up (P8-5)

- SEC-01 and SEC-06: setup's password-hash, cookie and configuration save path now receives masked configuration API responses; validate, save and import previews never contain tokens, `admin.password_hash` or `oidc.client_secret`, and validation errors do not echo them. Logs and status printed or returned during setup are redacted centrally.
