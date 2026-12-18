# Building a workspace

A workspace is one screen of the new interface at `/app/`, such as the Library. This page describes how a workspace is built, so that each one after the Library (P4-6b to P4-6g) follows the same shape. The Library (`services/webui/library.js`) is the worked example.

## The module

Each workspace is one module in `services/webui/`, named after the workspace, with a test beside it. It exports a mount function:

```js
export function mountLibrary(ctx) → { title, heading, page, draft?, canLeave?, update?, unmount? }
```

- `title` is the route title. The shell puts it in the document title as `<title> · Podsync`.
- `heading` is the page's `h1`, with `tabindex="-1"`. After a navigation the router moves focus to it.
- `page` is the element the shell puts on the stage.
- `draft()` is optional. It returns what the user typed but did not save, for the draft policy (`docs/ui/states.md`, "Draft policy"). Filters and search text are not drafts. They go in the address.
- `canLeave()` is optional. The router calls it before it leaves the view: on an app link, on a full page load, and on Back or Forward to another page. Return `true` to let the user go, `false` to stay, or a promise of either. While the promise is open the router ignores other leave requests, and if the user stays after Back or Forward it puts the view's address back. Ask with the `dirty` dialog (`states.render(stateOf("dirty", …))`), which answers Keep editing or Discard. Signing out never asks.
- `update(search)` is optional. With it, Back and Forward between two addresses of the same view call `update` with the new query string instead of mounting the view again. Without it, the view is mounted again.
- `unmount()` is optional. The router calls it when the user leaves the view or the session ends. Use it to remove listeners, cancel timers and clear any banner the workspace raised. An answer that arrives after unmount must draw nothing.

`ctx` holds what the workspace needs from the shell. `app.js` builds it in `viewFor`:

| Field | What it is |
| --- | --- |
| `api` | `api.js`. Every request goes through it. A `401` ends the session in the shell, so a workspace only stops on `401`. |
| `states` | The shared renderer (`state-view.js`): `render`, `clear`, `announce`. |
| `operations` | `operations.js`: `track` for a `202`, and `onFinish(listener)` to reload when an operation ends. |
| `feeds` | `feeds.js`: `load()` reads `GET /api/v1/library`, and `title(feedId)` gives a feed's title from a short cache. |
| `playback` | `playback.js`: `play({feedId, episodeId, title, subtitle})` plays an episode in the shell's player. Use the feed's title as the subtitle. `current` and `playing` say what the player holds and whether it plays; `pause()` and `resume()` act on it; `onChange(listener)` calls the listener on every change and returns the function that stops it, for a button that follows the player. Call that function in `unmount`. |
| `role` | The signed-in role. Use it to offer actions. The server checks every request anyway. |
| `params` | The route's decoded parameters, for example `feedId`. The Library has none. |
| `search` | The query string the view was opened with. |
| `draft` | The value of the view's last `draft()` that the draft policy kept, or `null`. A view that keeps drafts restores from it. |
| `replace(search)` | Puts the view's own state in the address with `history.replaceState`. It adds no history entry and redraws nothing. |
| `push(search)` | Puts the view's own state in the address as a new history entry, so Back returns to it. It redraws nothing; Back and Forward then reach the view's `update`. |
| `navigate(path)` | Goes to another app path. |
| `back` | The address of the list above the page, with the filters it was left with: the Library for Podcast details, the podcast's page for Episode details. `back-links.js` keeps each list's filters for the tab, so the way back works after a reload too. A list that keeps filters in the address gets them kept by calling `replace`. |
| `library` | For a page two levels down, such as Episode details: the Library's address with its filters, for the way out when the parent is not found. |

## Loading data and reporting outcomes

Follow `docs/ui/states.md` exactly. The workspace never draws a state itself.

1. While the first request runs, render `loading` into a host element in the page.
2. Pass each outcome to `fromOutcome(outcome, context)`. A `null` result means the data is ready to draw. For a collection, pass `items` so an empty list becomes `empty`, or `search` when a query is set.
3. Render any other state with `states.render(state, {host, onAction})`. Use the page's own host for inline states, so that the shell's navigation stays usable. `onAction` receives `"retry"`, `"primary"` or `"clear"`.
4. If the request finds no connection (status `0`) and nothing has been loaded, render a `failure` with the message "Podsync could not be reached." and `retryable: true`. If data is already shown, keep it, label it stale in the page, and render `offline`. It is a banner with Retry. Clear the banner on the next success and on unmount.
5. To fit a state to the workspace, build it with `stateOf`, for example `empty` with a heading, a message and an action that only an administrator gets. A page for one feed or episode that the server does not know (`404`, or an ID missing from the list) is `empty` with a "not found" heading and a way back, never an empty page. Podcast details (`podcast.js`) does this. Episode details (`episode.js`) tells the two apart: a feed the Library does not list is "Podcast not found" with the way to the Library, and a `404` for an episode of a listed feed is "Episode not found" with the way to the podcast.
6. Announce results that change without a navigation through `states.announce`. This is the shell's one polite live region. Never move focus to do it.

Reload when an operation that the workspace cares about ends (`operations.onFinish`) and when the tab is shown again (`visibilitychange`). Do not start a polling loop. `GET /api/v1/operations` lists scheduled feed updates too, owned by `(system)`, but `onFinish` fires only for operations this browser tracks, so a scheduled update appears and ends on the next load.

## Components

Build the page only from the catalogue (`docs/ui/components.md`), from native elements (`input`, `select`, `a`, `button`), and from text. Set a component's data as properties. Before you build a component that is not in the catalogue, add its catalogue row with a one-line reason.

A long list, such as a feed's episodes, is drawn a page at a time with a Show more button that moves focus to the first new item. Podcast details draws 50 at a time.

Text from a source, such as show notes, is untrusted. Draw it as text with `h()`, which never parses markup, split into paragraphs at blank lines, and do not turn it into links. A link to a source address is drawn only when it is `http` or `https`, with `target="_blank"` and `rel="noopener noreferrer"`. Episode details does this (`paragraphs`, `sourceLink`).

A destructive action (storage cleanup, restore, permanent feed deletion) shows its server dry-run plan, then ends with `typedConfirmation({confirm, actionLabel, onConfirm})` from `typed-confirm.js`. It is built from native elements: a labelled field and a button that is enabled only while the field holds the plan's `confirm` text exactly. Send the plan's `token` with the typed text, and show a `409` or `422` in the server's words, then draw the plan again. A consequential action asks with `ps-confirm` and sends `confirmed: true` with the token of the state it showed. See "Destructive actions" in `docs/admin.md`.

Mark administrator-only elements in the module's header comment and build them only when `role` is the administrator, so the listener version can drop them.

Links to other workspaces use `href(name, params)` from `routes.js`. It encodes every ID, so IDs such as `news.daily` or `new` round-trip. The router takes over plain clicks on app links.

Styles for the workspace go in `services/webui/app.css` under a comment with its name. Use the token custom properties only.

## Steps and forms

Add feed (`add-feed.js`) is the worked example of a task in steps that saves to the configuration file. Until P4-7 the file owns feeds, so a form that changes a feed saves the same way.

- **Step in the address.** The step is in the query string (`?step=settings`), so Back, Forward and reload work. Moving to a step calls `push`; Back and Forward reach `update`. A step that is not reachable yet, for example from a link or a reload, is moved back to the first one that is, and the address is corrected with `replace`. The rules are pure functions in `step-flow.js` (`createStepFlow(steps)` gives `readStep`, `stepSearch`, `reachable`, `next`, `previous`); `add-feed-steps.js` and First-run setup (`setup.js`) each list their steps and use it.
- **Moving between steps.** Next checks the step's own fields first. If one is wrong, focus goes to the first field in error and the count is announced. Otherwise focus goes to the new step's `h2` (`tabindex="-1"`), and "Step N of M: Label." is announced. `ps-steps` shows every step, with the current one marked and the steps already done as buttons back.
- **Fields from the schema.** `feed-form.js` lists the fields of a feed, with their step, kind, options and the checks the browser can make. `fieldsFor(schema)` keeps only the options that `GET /api/schema` has, takes each field's help from the schema's description, and marks `x-secret` fields secret. `feedDocument` turns the values into the feed's TOML table and leaves out empty and default values. `feed-fields.js` draws one field (`drawField`) and its error (`showError`) for both Add feed and Feed configuration.
- **Errors in place.** Each field error is drawn under its field with `aria-invalid` and `aria-describedby`. A closed `details` that holds the field is opened. `placeIssues` puts the server's issues (`path` such as `feeds.<id>.cron_schedule`) on the nearest field it knows; an issue with no field is drawn as a `failure` above the form.
- **Draft.** `draft()` returns the step and the values when the user has typed something, and `null` once saved. `draftValue` leaves out secret fields and any name that looks like a secret, so a draft never holds one. The draft is never put in the address.
- **Leave confirm.** `canLeave()` asks with the `dirty` dialog only while there are unsaved values. After a save it returns `true`.
- **Editing a feed that exists.** Feed configuration (`feed-config.js`) is the worked example. `feed-settings.js` lists every feed option by section; `feed-settings_test.js` fails when the schema gains a feed option that no field covers. When a Go change adds one, run `go test ./cmd/podsync -run TestFeedSchemaFixtureIsCurrent -update-feed-schema` to refresh `services/webui/testdata/feed-schema.json`, then add the field. Read the feed through `canonicalFeed`, which folds older key names the way the server's importer does, and write back with `applyChanges`, which changes only the options the user changed and keeps every other key as written. A section with errors is marked through `ps-tabs`' `invalid` prop.

Saving to the configuration file:

The shared steps are in `config-file.js` (`loadConfiguration`, `latestConfiguration`, `saveFailure`, `conflictState`, `comparison`); use them rather than writing them again.

1. Load `GET /api/config` and keep its `version`. Put it in `ps-revision-form`'s `baseRevision`.
2. Check with `POST /api/config/validate` on the review step. Its `preview` is the whole file with real secrets, so show only the feed's own table (`feedSection`), never the whole preview.
3. Save with `PUT /api/config` and `{document, version}`. Masked secrets (`__podsync_secret_unchanged__`) go back as they came; the server keeps the stored values.
4. On `422`, draw the issues in place, mark their steps as needing attention, go to the first one, and announce that nothing was saved.
5. On `409`, render `conflict` from `fromOutcome` and block Save. "Compare revisions" reads the configuration again and shows the draft and the server side by side, each labelled. The user adds the change to the newer version on purpose; nothing is overwritten silently.
6. On status `0`, keep every value and render a retryable `failure` that says nothing was saved.
7. After a save, start the follow-up work through the API, track its `202` with `operations.track`, and show it with `ps-progress`. If that work fails, say plainly that the save still holds.

## Adding a route

1. If the route is not in `ROUTES` (`services/webui/routes.js`), add it with its pattern, title, roles and navigation entry.
2. In `viewFor` in `app.js`, mount the workspace for the route's name, and pass the `ctx` fields it uses.
3. Serve any new API route from the admin server's protected mux. `TestEveryAdminRouteIsAuthorized` then checks that it answers `401` without sign-in and `403` to a listener. Add the route to the API table in `docs/admin.md`.

## Checklist for the shared checks

Each item comes from `docs/tickets/P4-6-phase4-workspaces.md`. Record the evidence in the ticket's Result.

- The workspace renders from the real API. It holds no sample data, and its tests keep their test data in the test file.
- Deep links to feed and episode IDs resolve after a reload, and so do the view's query parameters.
- The player keeps playing across navigation to and from the workspace.
- Take screenshots at 390, 768, 1024 and 1440 px. There is no horizontal scroll at 390.
- Use it with the keyboard only. Check the tab order and the focus rings, and check that nothing traps focus. If the workspace opens a dialog, check that focus returns to the opener. Emulate `prefers-reduced-motion`. Check that async results are announced.
- A request to a new route without sign-in, or by a role that may not use it, gets `401` or `403` from the server.
- Compare the screenshots with the approved design. Record each difference, and why, in the ticket.
- Every outcome goes through `fromOutcome` or `stateOf` and `states.render`.
- The fake DOM's `querySelectorAll` returns an array, but a browser returns a `NodeList` with no `some`, `map` or `filter`. Spread it (`[...node.querySelectorAll("option")]`) before using array methods; only the browser run catches the mistake.
- Every feature of the old screen it replaces is built, or is listed in the ticket as not built, with its owning ticket.
- Remove the old screen only after the replacement passes these checks.
- There are no console errors or CSP violations in a real browser.
