---
id: P4-4
title: Operation progress by polling, with unconfirmed state
phase: 4
status: closed
assignee: josh
depends_on: P3-4
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.4
---

## Goal

Show long-running work honestly, as decided in `0015`.

## Acceptance criteria

- A `202` response is shown as accepted, not complete.
- The browser polls `GET /api/v1/operations/{id}`, starting at 1 second and backing off to 10 seconds. It stops at a terminal state, or when the tab is hidden.
- After a reconnect or reload, the state shows as "unconfirmed" until a fresh read succeeds. It is never shown as success.
- Administrators see every operation. Listeners see only their own, and the server checks this on every read.

## Notes from P4-3

- The shell's notice area (`.ps-notices`) holds the shared operation center and sits above the stage in a full-height column, so it takes height from the stage. At 390px a disconnected-job notice plus the section bar leaves the stage about half the screen (seen on `/app/states`, "Disconnected + job"). When building the operation center, collapse it on narrow screens (for example a one-line summary that expands) so the workspace keeps most of the height.
- At 390px the section select is blank on routes that are not in the navigation, such as `/app/states`.

## Result

Done. Status: closed.

What was built:

- **Registry** (`pkg/operation`): in-memory operations with `id` (random 128-bit hex), `kind`, `label`, `owner`, `state`, `progress` (0 to 1, or `null`), `error`, `created_at` and `updated_at`. One transition table decides every move: queued to running, failed or cancelled; running to running (progress), succeeded, failed or cancelled; nothing out of a terminal state. It keeps every unfinished operation and the newest 200 finished ones, each for at most an hour. `Join(key, spec)` returns the unfinished operation that holds a key, so asking for the same feed update twice follows one operation. `Discard` drops an operation whose request was refused. A restart forgets everything, so a browser that asks again gets `404`.
- **Visibility** (`operation.Visible`): administrators see every operation, listeners only their own, anyone else none. `Get` and `List` take the principal, so no read can skip the rule. Someone else's operation is `404`, the same as a missing one.
- **API** (`GET /api/v1/operations`, `GET /api/v1/operations/{id}`): `operation.ListHandler` and `GetHandler` depend only on the registry and a principal function, so the listener server can mount them in phase 6. On the admin server they sit behind the usual `authorize` wrapper.
- **Update now**: `POST /api/feeds/{id}/update` keeps `queued` and adds `operation_id`. The scheduler gained `EnqueueWatched(cfg, RunWatcher)`: the watcher hears when the update starts and how it ends, follows an update that is already queued or running, and hears `ErrStopping` when the scheduler stops before the update runs. A failed update says "The update failed. The Podsync log has the details.", because the error can quote request URLs with API keys in them (the browser run showed the YouTube key in the first version).
- **Signature jobs**: each job is a `signature-job` operation. `SignatureJobRequest.OnChange` reports every state and progress change in order, and the `202` body carries `operation_id` beside the job's fields.
- **Poller** (`services/webui/operations.js`): `track(id, label, {retry})` shows the operation as queued at once. It polls at 1, 2, 4, 8, then every 10 seconds (`nextDelay`), stops at a terminal state, and stops while the tab is hidden. Shown again, every unfinished operation reads "Not confirmed yet" and is read at once. A lost connection shows `offlinejob` with the last acknowledged progress; a `429` or `5xx` shows unconfirmed; polling goes on in both cases. A `404` says the outcome is unknown, stops polling, and the user dismisses it. IDs, labels and a safe retry request (method and path, never a body) are kept in `sessionStorage` per account, and come back as unconfirmed after a reload. Results go through `fromOutcome` and the renderer into the one operation center.
- **Operation center** (`ps-operation-center`): Retry only on rows marked `retryable`, Dismiss on every row that is not queued or running, the error shown in any state, and rows updated in place. At 850px and below the list folds into a one-line summary (`summarize`, for example "2 operations · 1 running"), a disclosure button with `aria-expanded` and `aria-controls`.
- **Section select**: on a page in no section (`/app/states`, Page not found) the narrow-screen select shows a disabled option with the page title instead of a blank.
- **Trigger**: the Podcast details placeholder has **Update now** for administrators. A refused request is drawn under the button; an accepted one is tracked with its POST as the safe retry.
- **Contract**: `202` now reads `body.operation_id`. The `progress` state gained `error` and `retryable`. `state-view` gained `removeOperation(id)` and routes Dismiss to the state's `onAction`.
- **Docs**: `docs/ui/states.md` (new "Operations" section), `docs/ui/components.md` (operation center, section navigation), `docs/admin.md` (both endpoints and the `operation_id` fields).

Tests:

- Go: `pkg/operation` (13 tests, 20 transition subtests covering every legal and illegal move, expiry and the cap with an injected clock, `Visible`, both handlers as administrator, listener, other listener, no role and anonymous, and a concurrency test; `go test -race` is clean). Scheduler watchers (2), signature job change reports (1), and the admin update-now and signature-job endpoint tests now follow each operation to succeeded or failed.
- JS: `operations_test.js` (16), new cases in `operation-center_test.js`, `state-view_test.js` and `section-nav_test.js`. `node --test` runs 187 UI tests, all passing.
- **Browser run** against the built binary in headless Chromium, with one YouTube feed whose API traffic went to a local proxy that held the connection, so the update stayed running until the proxy let go: 23 checks, all passed. Update now showed Queued 103 ms after the click. Polls went out 1.0, 2.0, 4.0 and 8.0 seconds apart and showed Running. A reload with the read held back showed "Not confirmed yet" until the read was let through. With the tab hidden (another tab activated) there were no polls for 15 seconds; shown again, the row read "Not confirmed yet" and was read at once. When the proxy dropped the connection the row read Failed with the generic message, Retry and Dismiss, polling stopped and storage forgot it. Retry re-sent the POST and a new queued row took its place. At 390 the center was one 54 px line, the stage kept 680 of 844 px, there was no horizontal scroll, and the summary expanded on demand. The select on `/app/states` read "Shared states". There were no console errors or CSP violations. Screenshots were checked at 1440 and 390.

`make test` passes. `golangci-lint run` reports 0 issues.

Not done:

1. **Operations are in memory.** A restart forgets them, and the browser shows the outcome as unknown.
2. **No listener server mounts the handlers yet.** They are tested with a listener principal; phase 6 mounts them.
3. **Retry after a reload exists only for requests that store a retry.** Update now does; signature jobs are not started from the new interface yet.
4. **Several lost operations share one lost-connection banner**, because the renderer keeps one banner per kind.
