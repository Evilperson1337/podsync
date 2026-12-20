---
id: P4-6d
title: Add feed workspace
phase: 4
status: closed
assignee: josh
depends_on: P4-6a
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Add feed workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-add-feed-v2.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-add-feed-v2.png, -source.png, -metadata.png, -settings.png, -review.png, -processing.png, -mobile.png)
- Old screen it replaces: the add-feed flow in `ui/manage.js`

## Data

`GET /api/feed-url` (source check), `PUT /api/config` with the revision (`409` on conflict, `422` field errors). Until P4-7 the TOML file still owns feeds, so this saves through the existing config editor API.

## Acceptance criteria

- The steps in the handoff (source, metadata, settings, review, processing) work in order with Back and a visible step indicator; keyboard and screen-reader order follow the steps.
- The source is checked through the real endpoint; field errors from `422` appear next to their fields (`ps-revision-form`); a `409` shows the `conflict` state without overwriting.
- After saving, the first update runs as an operation shown in the operation center and the user lands on the new feed's Podcast details.
- Leaving with unsaved input uses the draft policy (`drafts.js`): nothing sensitive is kept.
- Meets every shared check in `P4-6-phase4-workspaces.md`.

## Result

Done. Status: closed.

What was built:

- **Add feed** (`services/webui/add-feed.js`, at `/app/feeds/new`, administrator only). Five steps: Source, Metadata, Settings, Review and Processing. The step is in the address (`?step=settings`), so Back, Forward and reload work; a step not reachable yet moves back to the first one that is. Back and Next move focus to the step's heading and announce "Step N of 5: Label." A publication preview beside the form shows the title, author, output, schedule, retention and the real feed address.
- **Source** checks the address through `GET /api/feed-url` after a short pause. A newer check aborts the older one, a stale answer draws nothing, and the result is announced. The feed ID is suggested from the address until the user types one. A feed ID or source already in the configuration is caught before save; the same source can be added again only by ticking "Add this source again as a separate feed".
- **Fields from the schema** (`services/webui/feed-form.js`). Each field is offered only if `GET /api/schema` has it, with the schema's description as its help. The old flow's options are all here, plus podcast metadata, cron schedules and episode filters. Filters are plain fields, because each filter is a fixed key in the feed's table and does not map to `ps-rule-builder`'s free rules.
- **Review** lists every choice with an Edit button that goes back to its step, checks the configuration with `POST /api/config/validate`, and shows what is written to the file. Only the feed's own table is shown: the validate preview is the whole file with real secrets.
- **Save** is `PUT /api/config` with the `version` from `GET /api/config`, through `ps-revision-form`. A `422` puts each issue under its field, marks its step in the step list, goes to the first one and announces that nothing was saved. A `409` renders `conflict` and blocks Save; "Compare revisions" shows the draft and the server's newer file side by side, each labelled, and "Add my feed to the newer version" rebases on purpose. With no connection every value stays and a retryable `failure` says nothing was saved. Other failures render the shared `failure` with Retry.
- **Processing** starts the first update with `POST /api/feeds/{id}/update`, tracks it with `operations.track` so it shows in the operation center, and draws it with `ps-progress`. When it ends the page says so. A failed update shows the safe message and Try again, and says the feed is still saved. "Open podcast" goes to the new feed's Podcast details. A reload on Processing finds the feed through the Library.
- **Leaving.** While there is unsaved input, leaving by an app link, a full load, or Back or Forward to another page asks with the `dirty` dialog (Keep editing or Discard). After save nothing is unsaved. The draft holds the step and values without secret fields or secret-looking names (`draftValue`), and nothing goes in the address but the step and, on Processing, the feed ID.
- **Shell.** The router gained `push` and two view hooks: `canLeave()` before leaving and `update(search)` for Back and Forward within one view (`services/webui/router.js`). `fromOutcome` now reads the config API's error shape (a string `error` and `current.version` on `409`).
- **Component.** `ps-steps` (`services/webui/components/steps.js`), added to the catalogue first: the current step with `aria-current="step"`, done steps as buttons back, steps ahead as text, and a step that needs attention marked "!".
- **Pattern.** `docs/ui/workspaces.md` gained the `canLeave` and `update` hooks, the `draft` and `push` context fields, and a "Steps and forms" section: the step in the address, fields from the schema, errors in place, drafts without secrets, and saving to the configuration file with `422`, `409` and rebase.

Tests:

- Go: no server code changed. `TestEveryAdminRouteIsAuthorized` already covers `/api/config`, `/api/config/validate`, `/api/schema`, `/api/feed-url` and `/api/feeds/{id}/update`.
- JS: 358 UI tests pass, among them `add-feed_test.js` (23), `feed-form_test.js` (14), `steps_test.js` (6), `add-feed-steps_test.js` (4), `router_test.js` (25, 6 new) and 2 new rows in `states_test.js`.

**Browser run** against the built binary in headless Brave, with `p46ddrive.mjs` and `p46dstart.sh` in the session scratchpad and a configuration with two feeds, a token and a cleanup default. 49 checks passed: the deep link to a later step moves back to Source; the source check is announced; an unusable address and a taken feed ID block Continue; Back and Forward move between steps; a bad cron schedule comes back as a `422` under its field with focus on it; the review shows the feed's table and no token; there is no horizontal scroll at 1024, 768 and 390; a `409` from a second save is compared, rebased and saved, and the file on disk then holds both feeds and the real token; the first update shows in the operation center; with the source unreachable the update fails with Try again and the feed stays saved; a reload on Processing still works; Open podcast shows the new feed and the Library lists it; leaving by the navigation and by Back asks, Keep editing returns focus and restores the address, and Discard leaves; the keyboard alone reaches every control in step order with visible focus rings; reduced motion is honoured; no secret is in the address, storage or page; and `/api/config`, `/api/schema`, `/api/feed-url` and `/app/feeds/new` answer `401` without sign-in. There were no console errors or CSP violations; the only error lines logged were the `401`, `409` and `422` responses the run caused on purpose and the missing favicon.

`make test` passes. `golangci-lint run` reports 0 issues.

Differences from the approved design (`podsync-add-feed-v2*.png`), and why:

1. **Navigation**: the shell's sidebar instead of the design's top bar, as in every workspace (P4-1).
2. **Step order and Processing**: the steps are Source, Metadata, Settings, Review and Processing, the order in this ticket's acceptance criteria. The design's Processing step held audio rules (SponsorBlock, audio signatures, visibility) before Review; here Processing is the first update after save, which the acceptance criteria ask for.
3. **Quick and Advanced setup**: one path with every step. A two-step path would skip the metadata and settings the old flow offered.
4. **Feed ID**: asked on Source, not Review, so a taken ID is caught before the user fills in the rest.
5. **Source discovery**: no "Try configured example", provider links, discovered artwork or initial download selector. The server's check only parses the address; it does not fetch the source.
6. **Metadata overlay comparison** and "Preview RSS overlay": not built. The RSS metadata address is a field, but nothing fetches it before the first update.
7. **Queue first update immediately**: not offered. Saving always starts the first update, as the old flow did.
8. **Artwork**: a placeholder with the title's first letter. The interface loads images only from its own origin.
9. **Feed address**: the real address from the server's hostname instead of an illustrative one.
10. **Step nav**: Back and Continue sit under the form, not across all three columns, so they stay next to the fields they act on.
11. **Footer**: dropped; it described the prototype.
12. **After save**: the step list is locked and Back stays on Processing, so the saved feed cannot be edited from here (P4-6e edits feeds).

The old flow (`services/admin/ui/manage.js`, Add a feed) is covered: the address check, the ID suggestion and its rules, the duplicate ID check, format, quality, update period, episodes per update, maximum video height, keep last, OPML, private feed, saving through the config API with its version, and the first update. Its plain `409` and `422` messages are replaced by the conflict comparison and field errors.

Not built:

1. Custom format, downloader arguments, hooks, audio signature rules, silence detection, SponsorBlock, Audiobookshelf, iTunes subcategories, artwork quality and custom feed fields. Owner: P4-6e (Feed configuration).
2. The old flow's "Advanced settings…" link to the raw configuration editor; the editor stays in the old interface. Owner: P4-6e (Feed configuration).
3. RSS overlay comparison and match review. Owner: P5-2 (Metadata Review Studio).
4. The design's proposed feed visibility. Decision `0013` makes feed reads public, so no ticket owns a per-feed setting; "Ask podcast directories not to index this feed" is the private-feed option there is.
5. Removing the old add-feed form. Owner: P4-6g (Publishing Studio).

Not done:

1. **No prompt on reload or tab close.** Drafts live in memory only, so a reload loses typed values; a `beforeunload` prompt would be the browser's own dialog, not `ps-confirm`.
2. **`403` for a listener** was not checked in the browser. No new server route was added, and `TestEveryAdminRouteIsAuthorized` checks it for every route used.
