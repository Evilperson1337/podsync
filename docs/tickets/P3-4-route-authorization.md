---
id: P3-4
title: One authorization function on every write route
phase: 3
status: closed
assignee: josh
depends_on: P3-1
source: docs/wayfinder/PLAN.md, Phase 3, work package 3.4
---

## Goal

Make the server, not the navigation, the boundary for every change, as decided in `0013`.

## Acceptance criteria

- Every write route calls the single authorization function.
- A write without a valid session is rejected with a typed 401 or 403.
- Public read routes (feed XML, OPML, enclosures, artwork, health) return the same response with or without a session.
- Personal read routes (`/api/v1/me/...` and operation status for the caller's own account) require a session.
- `private_feed` does not change any access check.
- Routes call `authz.Authorize` (built in P2-5) and report failures with `apierror.Write`, behind `apierror.Middleware`, so every failure carries a correlation ID.

## Result

Done. Status: closed.

What was built:

- **One access check for the admin server** (`services/admin/auth.go`): `wrap` now only authenticates and puts an `authz.Principal` in the request context. `authorize` calls `authz.Authorize(principal, ActionAdminister)` in front of the whole admin router, so no route can be added without it. Everything the admin server serves is management, so every route, reads included, needs an administrator. Proxy and Basic users stand for the administrator; a session carries its own role.
- **Typed failures**: every authentication and authorization failure (untrusted proxy, missing user header, failed Basic check, rate limit, missing CSRF header, cross-site and cross-origin requests) now answers with `apierror`, which carries a kind and a correlation ID. The Basic challenge header stays, so browsers still prompt.
- **A recording router** (`routeMux`): every pattern the admin server registers is recorded, so the test walks the real route list.

Tests:

- `TestEveryAdminRouteIsAuthorized` builds the admin server with each optional route group on, collects every registered route (more than 20), and checks each one: anonymous gets a typed 401, a listener and a user with no role get a typed 403, and an administrator gets through. Removing the `authorize` step makes it fail, so it does check.
- `TestAuthenticationFailuresAreTyped` and `TestBasicChallengeStaysForBrowsers`.
- `services/web/access_test.go`: feed XML, a private feed, OPML, an enclosure, and artwork return identical responses with no credentials, a listener session, an admin session, or Basic credentials; health is public; `private_feed` needs no sign-in; no credential or personal route exists, and a token in the URL is ignored.

`make test` passes with 24 packages. `golangci-lint run` reports 0 issues.

Not done, and why:

1. **Listener personal routes** (`/api/v1/me/...`) do not exist yet; they come with the listener server in phase 4, and will need the same single check with `ActionReadOwn` and `ActionWriteOwn`.
2. **Handler-level errors** (validation, not found) in the admin API still use the older JSON shape, about 50 call sites. Every response now carries the correlation ID header through the middleware, but moving these bodies to `apierror` would change how the current UI reads errors, so it belongs with the phase 4 UI work.

Decided afterwards (by the user): `/debug/vars` moved behind the admin check.

- **`/debug/vars` was on the public web server.** `0013` names the public reads: feed XML, OPML, enclosures, artwork, and health. Diagnostics are not on the list, but `/debug/vars` is served there without sign-in when `server.debug_endpoints` is on (off by default, and documented as "only when not publicly reachable"). It now lives on the admin server, registered through the recording router, so the single admin check and `TestEveryAdminRouteIsAuthorized` cover it. `TestDebugVarsNeedAnAdministrator` checks it directly, and `TestDebugEndpointNeverOnThePublicServer` checks that the public server never serves it, even with the setting on. `server.debug_endpoints` keeps its name, and Podsync warns when it is on while the admin interface is off.

## Security review follow-up (P8-5)

- SEC-02: local storage names are validated as relative slash-separated object names on every platform: absolute paths, dot segments, backslashes, colons, control characters and escapes are rejected, and `Open`/`Delete`/`BeginPublish` confine access with `os.OpenRoot` plus containment checks. The public server rejects backslash, control and dot-segment request paths before routing, and passes only validated relative names to storage.
- SEC-03: the public server refuses directory and staged temporary publication names (`.tmp-*`, `*.tmp`, `*.part`) before gating or serving, and the public file server never exposes directories or directory listings. Unpublished-feed matching uses the same normalized name for RSS, directories, enclosures and OPML filtering.
- SEC-01, SEC-04 and SEC-06: the existing `authorize` wrapper still covers every admin route, and the configuration, logs and status handlers now keep secrets out of their responses: config validate/save/import mask secrets and validate path components, log entries are redacted before the buffers and `/api/logs` or `/api/logs/download` expose them, and `/api/status` redacts stored failure text and URLs like `/api/v1/library`.
- Tests: `pkg/fs/local_security_test.go` (including symlink escape), `services/web/security_test.go` (directories, staged files, encoded backslashes, OPML filtering, published files) and Windows cross-compilation of `pkg/fs`.
