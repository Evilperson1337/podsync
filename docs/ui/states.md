# Shared states

The new interface draws its 16 shared states from one contract and one renderer, so a state looks and behaves the same on every screen. The states and their words come from the handoff's Shared States workspace, `design/ui-redesign/workspaces/podsync-states-v4.html`. To see every state in a browser, open `/app/states` as an administrator.

## Files

| File | What it holds |
| --- | --- |
| `services/webui/states.js` | The contract: `STATES`, `GROUPS`, `stateOf` and `fromOutcome`. No DOM. |
| `services/webui/state-view.js` | The renderer: `createStateView({shell})` returns `render`, `clear` and `announce`. |
| `services/webui/api.js` | `createApi({onUnauthorized}).request(path, options)`, which returns an outcome and never throws for an HTTP error. |
| `services/webui/drafts.js` | The draft policy: `createDrafts()`. |
| `services/webui/operations.js` | Operation progress: `createOperations({api, view})` polls accepted operations until they end. |
| `services/webui/states-page.js` | The `/app/states` page and its example values. |

## How a screen shows a state

A screen never draws a state itself. It makes a request, turns the outcome into a state, and gives the state to the renderer:

```js
const outcome = await api.request(`/api/v1/feeds/${id}/config`);
const state = fromOutcome(outcome, { baseRevision, items: (body) => body.feeds });
if (state) states.render(state, { host: content, onAction: (action) => action === "retry" && load() });
else draw(outcome.body);
```

`fromOutcome` returns `null` when the outcome is data to show. `render` draws inline states into `host`, which is the stage by default. It puts banners, toasts and operations in the shell's notice area, and it asks dialog states with `ps-confirm`. For a dialog state, `render` returns `{answer}`, a promise of the user's choice. An operation keeps its place in the one operation center when it is drawn again. Its Retry and Dismiss buttons call the `onAction` of the state that drew it, with `"retry"` or `"dismiss"`, and `removeOperation(id)` takes it away.

## State values

A state value is a frozen object `{kind, ...fields}`. `stateOf(kind, fields)` builds one. It throws a `TypeError` for an unknown kind, a missing required field, an unknown field, or a field of the wrong type.

| Kind | Required fields | Optional fields | Placement | Actions |
| --- | --- | --- | --- | --- |
| `loading` | | `label` | inline (`ps-skeleton`) | |
| `empty` | | `heading`, `message`, `action` | inline (`ps-empty-state`) | `primary`, only when `action` is given |
| `search` | `query` | | inline (`ps-empty-state`) | `clear` |
| `offline` | | `lastConnected` | banner (`ps-notice`) | `retry` |
| `degraded` | `capabilities` | `evidenceHref` | banner (`ps-notice`) | |
| `auth` | | | inline page | `resume` |
| `permission` | | `message` | inline page | none, never a retry |
| `maintenance` | | `retryAfter` (seconds), `message` | banner (`ps-notice`) | `retry` |
| `dirty` | | `message` | dialog (`ps-confirm`) | `answer`: `true` to discard |
| `conflict` | `serverRevision` | `baseRevision` | inline (`ps-notice`) | `review` |
| `progress` | `operationId` (string or `null`) | `label`, `status`, `progress`, `error`, `retryable` | operation center | `retry` from a failed row, only when `retryable`; `dismiss` from a row that is not queued or running |
| `destructive` | `action`, `impact` | | dialog (`ps-confirm`) | `answer`: `true` to go ahead |
| `success` | `message` | | toast (`ps-notice`) | |
| `failure` | `message` | `correlationId`, `retryable`, `intact` | inline (`ps-error-panel`) | `retry`, only when `retryable` |
| `combined` | | | inline page | `resume` |
| `offlinejob` | `operationId` (string or `null`) | `label`, `progress` | operation center and banner | `retry` |

Each `STATES` entry also holds the handoff's `title`, `headline`, `purpose`, `rule`, `accessibility` and `api` text, and these behaviour flags:

- `placement`: where the renderer draws the state, as in the table.
- `politeness`: `polite` states are announced through the shell's one live region. A `failure` is announced by its own `role="alert"`. A dialog is announced by the focus move into it.
- `hidesProtected` (`auth`, `combined`, `permission`): the renderer clears the host and the context bar.
- `endsSession` (`auth`, `combined`): the renderer also clears the notice area and withdraws an open question. The sign-in link takes focus.
- `retry`: the state can offer a retry that the user starts. Nothing retries by itself.
- `stale` (`offline`, `offlinejob`): the data on screen is last known, and no write counts as saved.

## From outcome to state

`fromOutcome(outcome, context)` follows the handoff's api table. The first matching row wins.

| Outcome | State |
| --- | --- |
| `401` | `combined` when `context.draftHeld`, else `auth` |
| No response (status `0`) | `offlinejob` when `context.job` is given, else `offline` |
| `403` | `permission` |
| `503` with `error.maintenance` | `maintenance`, with `retryAfter` from the `Retry-After` header when sent |
| `409` or `412` | `conflict`, with `serverRevision` from `error.current_revision` (or the configuration API's `current.version`) and `baseRevision` from the context |
| `202` | `progress`, with `operationId` from `body.operation_id`, or `null` |
| `2xx` with an empty collection | `search` when `context.query` is set, else `empty` |
| Other `2xx` | `null` |
| Any other status | `failure`, with the `pkg/apierror` message and correlation ID |

The configuration API (`/api/config`) answers errors as `{"error": "text"}`, with the file as it is now in `current` on a `409`. `fromOutcome` reads that text as the failure's message. A `503` without `error.maintenance` is a failure, because `pkg/apierror` uses it for an unavailable service as well as for maintenance. A failure is `retryable` only for a `429` or `5xx` answer to a `GET` or `HEAD`. A screen decides for itself whether a failed write is safe to repeat. By default the collection is the body itself when it is an array. Pass `context.items` to pick it out of an object.

## An expired session

`api.js` reports every `401` to the shell, whoever made the request. It sends `X-Podsync-Admin: 1` on every request, reads included. With that header present, the admin server answers a `401` without a `WWW-Authenticate: Basic` challenge. Without it, the browser would show its own password prompt over the page, or, headless, wait for one. The shell then does the following, once:

1. It stops the router. The router offers the current view's draft to the policy.
2. It hides every draft and clears the account menu, the navigation, the context bar, the notices and the stage.
3. It shows `combined` when a draft is held, else `auth`, with focus on the sign-in link to `/login.html?next=<current path>`. The shell never redirects by itself.
4. It dispatches `ps-session-expired` on `document`. Anything else that holds protected presentation listens for it to pause and clear.

The player (`services/webui/playback.js`) listens for `ps-session-expired`. When an episode is loaded, it pauses, stops the download, and removes the episode's title, subtitle, address and position from the page and from the system's media controls. It then announces "Playback stopped because your session expired." once. A media error in the player first asks `/api/me`. A `401` ends the session as above, and any other answer shows a failure in the player with **Try again**, which starts from the same position.

Signing in in the same tab reloads the page, so a held draft would be lost. For that reason the `combined` sign-in link opens a new tab. **Continue after signing in** checks `/api/me` and rebuilds the shell. The same account gets its drafts back. A different account starts with none. Playback does not resume.

## Operations

A `202` response means the server accepted the work, not that it is done. The screen that sent the request gives the operation to the tracker, and the tracker shows it as queued at once:

```js
const outcome = await api.request(`/api/feeds/${id}/update`, { method: "POST" });
const state = fromOutcome(outcome);
if (state?.kind === "progress" && state.operationId) operations.track(state.operationId, "Update show", { retry: { method: "POST", path } });
else if (state) states.render(state, { host: result });
```

Pass `retry`, the original request's method and path, only when sending that request again is safe. Asking for a feed update twice is safe, because the server follows the update already under way. Without `retry`, a failed row has no Retry button. Retry sends the request again from the tracker: when the server accepts it, the new operation takes the failed one's place, and when it refuses, the failed row says why.

The tracker (`operations.js`) reads `GET /api/v1/operations/{id}` through `fromOutcome`, and draws each operation through `render`:

- It reads after 1 second, then backs off: 2, 4, 8, then every 10 seconds (`nextDelay`). It stops at `succeeded`, `failed` or `cancelled`.
- It stops while the tab is hidden. When the tab is shown again, every unfinished operation reads "Not confirmed yet" (`unconfirmed`) and is read at once.
- A lost connection shows the operation as `offlinejob`: unconfirmed, with the lost-connection banner and its last acknowledged progress. A `429` or `5xx` answer shows it as unconfirmed. Polling goes on in both cases.
- The ID, label and `retry` request of each unfinished operation are kept in `sessionStorage`, per account. A request body is never kept. After a reload they come back as unconfirmed and are read at once.
- A `404` means the server no longer knows the operation, usually because it restarted. The row stays unconfirmed, says that the outcome is unknown, and stops polling. The user dismisses it.
- When the session ends, the tracker forgets everything in memory. Signing in again as the same account restores the stored IDs.

Nothing in this path turns an unconfirmed operation into success. Only a read that says `succeeded` does that.

## The draft policy

A view's `draft()` returns `{eligible: true, sensitive: false, value}` to offer a draft. The policy does not keep a draft in these cases:

- The offer is anything other than that shape.
- The value has a key that names a secret, at any depth. Secret words are `password`, `passwd`, `secret`, `token`, `key`, `apikey`, `cookie` and `credential`, plural or not, in any case, and as a word in a camelCase, snake_case or kebab-case key. This holds even when the view declares the draft non-sensitive.

Drafts are kept in memory only, keyed by path, for the signed-in account. They are copied on the way in and on the way out.
