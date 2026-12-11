---
id: P4-1
title: App shell, role-based navigation, and history routes
phase: 4
status: closed
assignee: josh
depends_on: P4-2
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.1
---

## Goal

Build the one shell that every screen lives in, as decided in `0015`.

## Acceptance criteria

- Navigation is generated from the signed-in role. A listener never sees admin routes.
- Routes use the browser history API. The server returns the app shell for app paths only, never for `/api/`, RSS, OPML, enclosure, or artwork paths.
- Deep links use stable feed and episode IDs, not array positions.
- Back and forward work, and draft continuity is kept.

## Result

Done. Status: closed.

What was built:

- **Server fallback** (`services/webui/webui.go`): package `webui` embeds the shell page, its modules and the components, and its handler serves them at `/app/`. An embedded file is served as it is, except a test (the test helpers are not embedded). A path whose last segment has no file extension gets the shell, with `Cache-Control: no-cache`. Anything else is a `404`, never the shell. The admin server mounts it through the same `authorize` wrapper as every route, so the route-coverage test covers `GET /app/`. The mux redirects `/app` to `/app/`. The old interface at `/` is unchanged, and the public web server waits for phase 6.
- **Back to the deep link after sign-in**: the `303` to `/login.html` carries `?next=<path and query>` (not for `/`). `login.js` goes there after signing in only when `safeNext` accepts it as a path on this server.
- **`GET /api/me` reports `role`**, from the request's principal.
- **Route table** (`services/webui/routes.js`): one array with every phase 4 workspace, its pattern, title, roles, navigation entry and parent. `match` decodes params, and a literal segment beats a param. `href` encodes every param, so `match` gives it back unchanged. It also encodes dots, so an ID such as `news.daily` does not look like a file to the server, and the first character of an ID spelled like a literal, so a feed called `new` is not Add feed. `navFor(role)`, `allowed`, `section` (the nav item to mark current) and `resolve(path, role)` (`ok`, `denied` or `not-found`) complete it.
- **Router** (`services/webui/router.js`): `createRouter({role, render, window})` with the window injectable. It handles `ps-navigate`, Back and Forward, and plain clicks on links to `/app/`. Modified clicks, other buttons, `target`, `download`, other origins, paths outside the app and in-page anchors stay with the browser. It keeps drafts per path in memory and moves focus to the stage heading after a navigation.
- **Shell page** (`services/webui/index.html`, `app.js`, `app.css`): fetches `/api/me`, then fills the top bar (account menu with name and role, Sign out), the sidebar (`ps-section-nav` from `navFor`) and the stage, where each workspace is a placeholder with its title and IDs. Unknown paths and refused routes get their own views. A `401` goes to sign-in with `next`, and any other failure shows `ps-error-panel`. The player region is present and empty. No inline script or style.
- **Docs**: `docs/admin.md` describes the preview at `/app/` and the return after sign-in.

Tests:

- `services/webui` (Go): `TestAppPathsGetTheShell`, `TestMissingFilesAreNotTheShell`, `TestAssetsAreServed`, `TestTheShellLoadsOnlyServedFiles` (follows the shell's whole import graph).
- `services/admin`: `TestShellOnlyForAppPaths` (the table over `/api/me`, feed, OPML, enclosure and artwork paths, missing and test files, and app paths, against the full server), `TestAppRedirectsToItsTrailingSlash`, `TestAppNeedsAnAdministrator`, `TestSignInRedirectCarriesTheDeepLink`, `TestMeReportsTheRole`. `TestEveryAdminRouteIsAuthorized` now covers `GET /app/`.
- JS: `routes_test.js` (11 tests, including the round trip on every route for IDs with spaces, slashes, `%`, dots, unicode and literal names), `router_test.js` (15, with a fake history: Back and Forward, drafts restored on Back, denied and not-found views, the link rules), and a `safeNext` test in `login_test.js`. CI now runs `services/webui/**/*_test.js`.
- **Browser run** against the built binary in headless Chromium, 30 checks, all passed. An unauthenticated `/app/feeds/abc` leads to sign-in and back to `/app/feeds/abc`. The nav shows the four administrator sections. A nav click changes the URL without a reload and focuses the heading. Back and Forward work. A reload on `/app/feeds/news%2Edaily/episodes/e%201%2F%C3%BC` shows Episode details with the decoded IDs. `/app/nope` shows the not-found view. `/app/nope.js` and test files are `404`. There is no horizontal scroll at 390px, where the select still routes. Sign out works, and the API then answers `401`. There were no console errors or CSP violations. Screenshots were checked at 1440 and 390.

`make test` passes. `golangci-lint run` reports 0 issues. `node --test` runs 118 UI tests, all passing.

Not done:

1. **Signing in with OIDC still returns to `/`.** `next` reaches only the password form.
2. **`app.js` has no Node test.** It was checked in the browser run only.
3. **Draft continuity is proven in `router_test.js` only.** No placeholder workspace has a draft yet. Drafts stay in memory; which are eligible and which are too sensitive to keep is P4-3.
4. **The listener navigation was not seen in a browser.** The admin server refuses listeners, and the listener mount comes in phase 6.
5. **An ID of exactly `.` or `..` cannot be linked**, because browsers resolve those path segments. An ID with a dot typed by hand with the dot unencoded gets a `404`. The app always writes the dot as `%2E`.
