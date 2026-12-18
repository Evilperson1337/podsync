---
id: P3-1
title: Secure cookie sessions with timeouts and audience
phase: 3
status: closed
assignee: josh
depends_on: P2-5
source: docs/wayfinder/PLAN.md, Phase 3, work package 3.1
---

## Goal

Replace per-request credentials for the UI with server-side sessions, as decided in `0009`.

## Acceptance criteria

- Cookies carry `Secure`, `HttpOnly`, and `SameSite=Strict`.
- Idle timeout is 30 minutes and absolute timeout is 12 hours. An expired session cannot write.
- Login is rate-limited per account and per source address, as set in `0014`.
- Logout invalidates the session on the server.
- Each session records its audience, `admin` or `listener`, and each server refuses the other audience's sessions.

## Result

Done for the session and rate-limit machinery. Status: closed. Signing in through a session needs local accounts, so the login endpoint that issues sessions comes with P3-2.

What was built:

- **Sessions** (`pkg/session`, store in `pkg/mgmtstore/sessions.go`, migration `0004_sessions.sql`): the cookie holds 32 random bytes, and the store keeps only the token's SHA-256 hash. Cookies are `Secure`, `HttpOnly`, `SameSite=Strict`, with `__Host-podsync-admin` and `__Host-podsync-listener` names, so the browser keeps them on this host only. A session ends after 30 minutes without use or 12 hours after sign-in; an expired session is deleted and the request is anonymous, which `authz.Authorize` refuses with 401. Use is written at most once a minute. A session for the other audience is refused even under the right cookie name. Signing out deletes the stored session and clears the cookie. `DeleteUserSessions` ends every session of a user, for P3-6.
- **Login limits** (`pkg/loginlimit`): 5 failures on an account within 15 minutes lock it for 15 minutes, from every address. One address may make 20 attempts within 15 minutes. Counters are in memory. `ClientAddress` reads `X-Forwarded-For` only when the request comes from a trusted proxy, and walks it right to left past trusted hops.
- **The admin Basic-auth login now uses the new limits.** This replaces the old limiter (10 failures per 5 minutes, per address), as the requirements matrix required. `admin.trusted_proxies`, when set, is now also used and validated in password mode.

Tests: 9 in `pkg/session`, 5 in `pkg/loginlimit`, 2 in `pkg/mgmtstore/sessions_test.go`, and 3 in `services/admin` (`TestPasswordAuthLockout` rewritten, plus the address limit and trusted forwarding). `make test` passes with 23 packages. `golangci-lint run` reports 0 issues.

Behaviour changes to know about:

1. **An admin account lockout now applies from every address.** The old limiter locked only the failing address. This is what `0014` decided, and it means 5 bad guesses lock the admin out for 15 minutes.
2. **In Basic-auth mode, only failed checks count against the address.** Basic auth sends credentials with every request, so counting every request would block normal use after 20 page loads. The session login in P3-2 will count every attempt, as `0014` says. Confirmed by the user.
3. **`Secure` cookies need HTTPS.** Browsers treat `localhost` and `127.0.0.1` as secure, so the first-run admin on `127.0.0.1` works. An admin reached over plain HTTP on another address will not keep the cookie. P3-2 should say so in the docs.

Not done: no endpoint issues sessions yet (P3-2), and no route reads them yet (P3-4). Expired sessions are deleted when next presented, but never swept in bulk.

## Security review follow-up (P8-5)

- SEC-09: session validation (`pkg/mgmtstore.Session`) left-joins `users` and refuses a session whose local account is missing or disabled, removing the refused row; OIDC-only identities with no local account row stay valid. Session checks therefore cannot be bypassed by a crash or failure that leaves a session row behind.
- Tests: `TestSessionDisabledOrMissingLocalAccountIsRefused` covers disabled-account rows that bypass `EndSessions`, missing local accounts, OIDC-only identities, and a disabled local account sharing an OIDC username.
