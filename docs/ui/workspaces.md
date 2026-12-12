# Building a workspace

A workspace is one screen of the new interface at `/app/`, such as the Library. This page describes how a workspace is built, so that each one after the Library (P4-6b to P4-6g) follows the same shape. The Library (`services/webui/library.js`) is the worked example.

## The module

Each workspace is one module in `services/webui/`, named after the workspace, with a test beside it. It exports a mount function:

```js
export function mountLibrary(ctx) → { title, heading, page, draft?, unmount? }
```

- `title` is the route title. The shell puts it in the document title as `<title> · Podsync`.
- `heading` is the page's `h1`, with `tabindex="-1"`. After a navigation the router moves focus to it.
- `page` is the element the shell puts on the stage.
- `draft()` is optional. It returns what the user typed but did not save, for the draft policy (`docs/ui/states.md`, "Draft policy"). Filters and search text are not drafts. They go in the address.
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
| `replace(search)` | Puts the view's own state in the address with `history.replaceState`. It adds no history entry and redraws nothing. |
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

Reload when an operation that the workspace cares about ends (`operations.onFinish`) and when the tab is shown again (`visibilitychange`). Do not start a polling loop.

## Components

Build the page only from the catalogue (`docs/ui/components.md`), from native elements (`input`, `select`, `a`, `button`), and from text. Set a component's data as properties. Before you build a component that is not in the catalogue, add its catalogue row with a one-line reason.

A long list, such as a feed's episodes, is drawn a page at a time with a Show more button that moves focus to the first new item. Podcast details draws 50 at a time.

Text from a source, such as show notes, is untrusted. Draw it as text with `h()`, which never parses markup, split into paragraphs at blank lines, and do not turn it into links. A link to a source address is drawn only when it is `http` or `https`, with `target="_blank"` and `rel="noopener noreferrer"`. Episode details does this (`paragraphs`, `sourceLink`).

Mark administrator-only elements in the module's header comment and build them only when `role` is the administrator, so the listener version can drop them.

Links to other workspaces use `href(name, params)` from `routes.js`. It encodes every ID, so IDs such as `news.daily` or `new` round-trip. The router takes over plain clicks on app links.

Styles for the workspace go in `services/webui/app.css` under a comment with its name. Use the token custom properties only.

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
- Every feature of the old screen it replaces is built, or is listed in the ticket as not built, with its owning ticket.
- Remove the old screen only after the replacement passes these checks.
- There are no console errors or CSP violations in a real browser.
