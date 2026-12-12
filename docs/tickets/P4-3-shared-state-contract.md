---
id: P4-3
title: Shared state contract for the 16 states
phase: 4
status: closed
assignee: josh
depends_on: P4-1
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.3
---

## Goal

Render every shared state from one typed contract, so the states look and behave the same on every screen, as decided in `0015`.

## Acceptance criteria

- One typed state model covers the 16 states from the handoff's Shared States workspace.
- A central renderer draws each state. Screens do not handle states themselves.
- An expired session clears protected content.
- A draft is kept only when it is eligible and non-sensitive.

## Result

Done. Status: closed.

What was built:

- **Contract** (`services/webui/states.js`): `STATES`, one frozen entry for each of the 16 handoff states. Each entry holds the handoff's title, headline, purpose, rule, accessibility and api text, the fields a value may carry with their types, and behaviour flags: `placement` (inline, banner, toast, operation or dialog), `politeness`, `hidesProtected` (`auth`, `combined`, `permission`), `endsSession` (`auth`, `combined`), `retry` (never `permission`, never automatic) and `stale` (`offline`, `offlinejob`). `stateOf(kind, fields)` builds a frozen value and throws on an unknown kind, a missing or unknown field, or a wrong type. `fromOutcome(outcome, context)` is the one place an HTTP outcome becomes a state. It follows the handoff's api table, and a `401` beats everything else.
- **Renderer** (`services/webui/state-view.js`): `createStateView({shell}).render(state, {host, onAction})` draws every state with catalogue components only. Inline states replace the host. Banners, the toast and the one shared operation center go to a new shell notice area. `dirty` and `destructive` ask with `ps-confirm` and return `{answer}`. Every announcement goes through one persistent live region in the shell. A banner that is already showing is not announced again.
- **Draft policy** (`services/webui/drafts.js`): drafts are kept in memory only, for the signed-in account. A view must offer `{eligible: true, sensitive: false, value}`. A value with a secret-looking key (password, secret, token, key, cookie, credential, at any depth) is refused. After expiry, drafts are held but not given back until the same account signs in. A different account discards them all. The router now uses the policy instead of its bare `Map`, and stopping the router keeps the current view's draft.
- **API wrapper** (`services/webui/api.js`): `request(path, options)` returns `{status, method, ok, body, retryAfter}` (status `0` for a lost connection) and never throws, except for an abort. It reports every `401` to the shell.
- **Expired session** (`services/webui/app.js`): a `401` from any request stops the router and hides the drafts. It clears the account menu, the navigation, the context bar, the notices, any open question and the stage. It then shows `auth`, or `combined` when a draft is held, with focus on the sign-in link to `/login.html?next=<path>`, and dispatches `ps-session-expired` on `document` for the player (P4-5). It never redirects by itself. **Continue after signing in** rebuilds the shell from `/api/me`. With a draft held, the sign-in link opens a new tab, because signing in here would reload the page and lose the draft. A route the role cannot use now renders the `permission` state.
- **`/app/states`** (`services/webui/states-page.js`): administrator only and not in the navigation. It draws each state from a labelled example value next to its contract, and it never calls the API.
- **Shell** (`ps-app-shell`): new `notices` and `announcer` regions. `ps-confirm` gained `close()`. Both are in the catalogue.
- **Server** (`services/admin/auth.go`): a `401` to a request that carries `X-Podsync-Admin` has no `WWW-Authenticate: Basic` challenge. With the challenge, Chromium waits on a Basic prompt (headless) or shows its own password dialog over the page, so the app never sees the `401`. The browser run found this. `api.js` now sends the header on every request.
- **Docs**: `docs/ui/states.md` describes the contract, the outcome table, the expiry steps and the draft policy. `docs/ui/components.md` points to it.

Tests:

- JS: `states_test.js` (7, including every row of the api table and the `401` precedence), `drafts_test.js` (7), `api_test.js` (9, with a fake fetch), `state-view_test.js` (15: each of the 16 in its place with its component and words; protected content cleared on `auth`; one live region updated, not recreated; no retry on `permission`), `states-page_test.js` (4, with `fetch` set to fail), and new cases in `router_test.js`, `routes_test.js`, `app-shell_test.js` and `confirm_test.js`. `node --test` runs 165 UI tests, all passing. The CI glob already covers the new files.
- Go: `TestPasswordAuthNoChallengeForOwnPages`.
- **Browser run** against the built binary in headless Chromium: 65 checks, all passed. Each of the 16 states on `/app/states` draws in its place at 1440 and 390, with no horizontal scroll at 390. Every polite state is announced, `auth` and `combined` focus the sign-in link, the dialogs start on the safe choice, and the page made no API call. The run then deleted the session from the page and clicked a nav link. The stage, context bar, notices, navigation and account menu were cleared. "Session expired" was shown with focus on `Sign in` → `/login.html?next=%2Fapp%2Fpublishing`, and the page did not redirect. `ps-session-expired` fired once, and the expiry was announced. After signing in again, Continue restored the workspace without a reload. There were no console errors or CSP violations apart from the base's missing `/favicon.ico`. Screenshots were checked at 1440 and 390. The `ps-confirm` dialog overflowed at 390 (its padding was added to `94vw`) and is fixed.

`make test` passes. `golangci-lint run` reports 0 issues.

Not done:

1. **No screen reports outcomes yet.** The placeholder workspaces make no requests, so until P4-6 the shell checks `/api/me` on every route to notice an expired session. P4-6 screens call `fromOutcome` and `render` as `docs/ui/states.md` shows. Clearing the offline banner when a later response arrives belongs to that glue.
2. **Draft restore after re-sign-in is proven in Node only.** No workspace offers a draft yet.
3. **`dirty` offers Discard or Keep editing only.** `ps-confirm` has two buttons, and Save belongs to the screen's own form.
4. **`progress` and `offlinejob` render only from the state they are given.** Polling is P4-4. The operation center sits in the notice area until P4-4 decides where it lives.
5. **`app.js` still has no Node test.** It was checked in the browser run.
6. **At 390 the navigation select is blank on `/app/states`**, because the page is not in the navigation.

