---
id: P4-6e
title: Feed configuration workspace
phase: 4
status: closed
assignee: josh
depends_on: P4-6b
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Feed configuration workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-feed-config-v3.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-feed-config-v3.png, -filters.png, -processing.png, -mobile.png)
- Old screen it replaces: per-feed editing in `ui/editor.js` and `ui/manage.js`

## Data

`GET/PUT /api/config` with its revision and `GET /api/schema`. Until P4-7 the file owns feeds, so this is the same API as today.

## Acceptance criteria

- Every feed option the editor exposes today is reachable here (the requirements matrix and `docs/admin.md` list them); nothing is dropped.
- Filters use the rule builder (`ps-rule-builder`); sections follow the handoff tabs (`ps-tabs`).
- Save sends the revision; a `409` shows `conflict` with local and server values labelled apart; `422` shows field errors in place; secrets stay masked and are never put in a draft.
- Settings that need a restart say so, as the editor does today.
- Meets every shared check in `P4-6-phase4-workspaces.md`.

## Result

Done. Status: closed.

What was built:

- **Feed configuration** (`services/webui/feed-config.js`, at `/app/feeds/:feedId/settings`, administrator only). A header with "Back to podcast" (from `back-links.js`), the podcast's title and a "Switch podcast" selector; seven sections in a vertical `ps-tabs` (Source & output, Schedule & retention, Filters, Metadata, Processing, Publishing, Advanced); and an "Effective configuration" panel with the artwork, output, schedule, retention, directory indexing, OPML, whether an update is running and the next update. The section is in the address (`?section=filters`), so Back, Forward and reload work; the first section has no query.
- **Every feed option** (`services/webui/feed-settings.js`). The fields Add feed already had, plus custom format, cover art quality, iTunes subcategories, SponsorBlock, silence detection, audio signature rules, Audiobookshelf, downloader arguments, and the post-download and download-error hooks. Signature rules and hooks are lists of structured entries with Add, Move up, Move down and Remove, and focus follows each change. Signature files are suggested from `GET /api/feeds/{id}/signatures`. Only options that `GET /api/schema` has are shown, with the schema's descriptions as help.
- **Completeness test.** `feed-settings_test.js` fails if the schema has a feed option that no field covers. Its schema is `services/webui/testdata/feed-schema.json`, and `TestFeedSchemaFixtureIsCurrent` (`cmd/podsync/feed_schema_fixture_test.go`) fails when that copy differs from the server's schema. `-update-feed-schema` rewrites it.
- **Reading and writing the feed.** The feed is read from `GET /api/config` through `canonicalFeed`, which folds `feed_custom` and the older `sponsorBlockEnabled`/`sponsorBlockCategories` keys into their current names, as the server's importer does; a notice says so. Save writes back only the options the user changed (`applyChanges`), so key spelling, unknown keys and explicit values such as `opml = false` stay as written. Clearing a field removes the option, so the server default applies again.
- **Environment and secrets.** An option set by `PODSYNC__FEEDS__<ID>__<KEY>` is read-only, with the variable named and the reason given. Secret fields start empty, masked values go back as they came, and neither secrets nor masks go in the draft, the address or the page.
- **Save** is `PUT /api/config` with the `version`, through `ps-revision-form`. "Check" validates first with `POST /api/config/validate` and lists any options that would need a restart. A `422` puts each issue under its field in its section, marks the section's tab "!" (needs attention), opens that section, focuses the field and announces that nothing was saved. Local checks do the same before any request. A `409` renders `conflict`; "Compare revisions" shows the draft and the server's newer revision side by side, each labelled with its revision, plus what else changed on the server. "Apply my changes to the newer version" rebases on purpose. With no connection every value stays and a retryable `failure` says nothing was saved; other failures render the shared `failure` with Retry.
- **After save**: a polite announcement ("Saved the settings of …"). A schedule change reloads the Library and says "The new schedule is live: … Next update: …". A pending restart or a reload error is shown and announced.
- **Dangerous changes** ask first. Keeping fewer episodes uses the `destructive` state, which states how many episodes are kept now, how many after, and that older ones are deleted from storage. A new or changed hook command uses `ps-confirm` ("Run new commands on the Podsync host?").
- **Leaving.** `canLeave()` asks with the `dirty` dialog while there are unsaved changes; Discard asks too. The draft holds the section and the values without secrets.
- **Shared code.** `config-file.js` (load, re-read, save failure, conflict, comparison) and `feed-fields.js` (one field and its error) came out of Add feed, which now uses them too. `feed-form.js` gained number, list and list-of-entries fields and the read/write helpers.
- **Component.** `ps-tabs` gained `orientation` (vertical, with Up and Down arrows) and `invalid` (marks a tab "!" with ", needs attention" for screen readers). The catalogue in `docs/ui/components.md` was updated first.
- **Pattern.** `docs/ui/workspaces.md` notes the shared modules, editing an existing feed (completeness test, fixture flag, `canonicalFeed`, `applyChanges`, the `invalid` prop) and that a `NodeList` must be spread before array methods.

Tests:

- Go: `TestFeedSchemaFixtureIsCurrent` (new). No server route changed; `TestEveryAdminRouteIsAuthorized` already covers `/api/config`, `/api/config/validate`, `/api/schema` and `/api/feeds/{id}/signatures`.
- JS: 390 UI tests pass, among them `feed-config_test.js` (23), `feed-settings_test.js` (7) and `tabs_test.js` (6, 2 new). `add-feed_test.js` (23) passes unchanged except for two renamed class selectors.

**Browser run** against the built binary in headless Chrome, with `drive.mjs` and `player.mjs` in a `mktemp -d` scratch directory and a configuration with two feeds (one ID with a space), a Vimeo token, a cleanup default, an environment override and a signature file. 35 checks passed: a deep link with an encoded ID to `?section=filters`, also after reload; no horizontal scroll at 1440, 1024, 768 and 390; the environment-set option read-only with its variable and reason; no token or mask in the page, address or storage; Back to podcast; a save written to the file with the token kept and announced politely; a schedule change said to be live, with the next update; a bad cron schedule as a `422` on Schedule & retention, marked, with focus on the field; a `409` after another save, compared with both sides labelled, then rebased, with both changes in the file; the retention dialog's wording, Cancel writing nothing and focus back on Save changes; leaving asking, Keep editing staying and Discard leaving; the keyboard alone reaching the sections and fields with visible focus rings; arrow keys moving between sections; reduced motion honoured; an unknown feed not found; and an episode playing on Podcast details that kept playing on Feed configuration and after Back to podcast, with no horizontal scroll at 390 with the player. `/api/config`, `/api/schema`, `/api/config/validate`, `PUT /api/config` and `/app/feeds/my%20show/settings` answer `401` without sign-in. There were no console errors or CSP violations; the only error lines logged were the `409` and `422` the run caused on purpose and the signature list's `422` for an ID with a space (see Not done).

`make test` passes. `golangci-lint run` reports 0 issues.

Differences from the approved design (`podsync-feed-config-v3*.png`), and why:

1. **Navigation**: the shell's sidebar instead of the design's top bar, as in every workspace (P4-1).
2. **Switch podcast** is a selector in the header, not a list in the rail; the rail holds the sections.
3. **Schedule and retention**: no weekly schedule workshop and no Inherit/Override buttons. Schedule and keep-last are plain fields, with the server's default as the placeholder; clearing a field inherits again.
4. **Filters**: plain fields, not `ps-rule-builder`, and no audition against illustrative episodes. Each filter is a fixed key used at most once in the feed's table, which does not map onto the rule builder's free list of rules (the same call as P4-6d). The page holds no sample data, so it cannot audition episodes.
5. **SponsorBlock presets**: not offered; the categories are a list, as the schema has them.
6. **Revision history** and **Export configuration draft**: not built here (see Not built).
7. **Access policy (proposed)**: not built. Decision `0013` makes feed reads public.
8. **More options**: signature rules and silence detection are in Processing, Audiobookshelf in Publishing. The design did not show them, but every feed option has to be reachable.
9. **Hooks** are structured entries (command, shell, timeout), not a JSON text area, so each part is checked in place.
10. **Save** saves directly, without a review dialog, except for the dangerous changes above. "Check" was added to validate without saving.
11. **Artwork**: a placeholder with the title's first letter. The interface loads images only from its own origin.
12. **Footer**: dropped; it described the prototype.
13. **Update period** is a select; a value the select does not offer is kept as "… (as in the file)".
14. **Running now** and **Next update** were added to the effective configuration, from the Library.

The old screen's feed editing (`services/admin/ui/editor.js`, and Edit settings in `manage.js`) is covered: every feed option, options set by the environment shown read-only with the reason, masked secrets, restart notes, validating before save, errors in place, the conflict on a newer file, Reset to default (by clearing the field), confirmation before discarding, and signature file suggestions. Its "Advanced settings…" link (P4-6d's handoff) was there to reach options the form lacked; every option is in the form now, so the link is not needed.

Not built:

1. Removing a feed. Owner: P7-5 (Feed deletion).
2. Renaming a feed. The design says feed identifiers stay stable, and Add feed says the ID cannot be changed later; the old whole-file editor can still rename until P4-7 moves that editor onto the management store.
3. Uploading a signature file; the field suggests files already uploaded. Owner: P5-5 (Cutting Room).
4. Configuration revision history and restore. The old editor's History view stays until P4-7 moves the editor; backups and restore belong to P6-5 (Recovery vault).
5. Export and import of the configuration, and the whole-file editor's other sections and search. They stay in the old interface; P4-7 moves the editor onto the management store.
6. Removing the old feed editing. Owner: P4-6g (Publishing Studio).
7. Per-feed visibility from the design. Decision `0013` makes feed reads public, so no ticket owns it; "Ask podcast directories not to index this feed" is the private-feed option there is.

Not done:

1. **No prompt on reload or tab close.** Drafts live in memory only, as in Add feed; a `beforeunload` prompt would be the browser's own dialog, not `ps-confirm`.
2. **`403` for a listener** was not checked in the browser. No new server route was added, and `TestEveryAdminRouteIsAuthorized` checks it for every route used.
3. **Signature suggestions for an ID with a space.** `GET /api/feeds/{id}/signatures` answers `422` for such IDs (an existing server limit on directory names), so the field offers no suggestions there and the typed name still saves. Owner: P5-5 (Cutting Room).
4. **An option set by the environment shows the file's value**, not the environment's; the configuration API returns only the variable's name.
5. **The fake DOM returns arrays** from `querySelectorAll`, which hid a `NodeList.some` bug that only the browser run found. It is fixed and noted in `docs/ui/workspaces.md`; the fake DOM was not changed.
