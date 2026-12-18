---
id: P2-3
title: Import TOML once, keep presence, and export canonical keys
phase: 2
status: closed
assignee: josh
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 2, work package 2.3
---

## Goal

Build what moving feed configuration into the store needs, without losing explicit values, as decided in `0008`. The TOML file and the current admin editor stay in charge until P4-7 switches ownership.

## Scope change (user decision, 2026-12-02)

The admin config editor saves feeds by writing the TOML file, and a file watcher applies them. Switching ownership to the store here would break the editor, which phase 2 must not change. So this ticket builds the parts, and P4-7 switches ownership and rewires the editor. These criteria moved to P4-7:

- A later file edit to a feed is ignored with a warning.
- Podsync opens the management store at startup, so its migrations run then. (Moved here from P2-2, and on again to P4-7.)
- Replacing `TestConfigReloaderAppliesFeedsAndTokens` and `TestWatchConfigFile`, which expect file edits to reach feeds.

## Acceptance criteria

- Import runs once. A second import is refused. Explicit false, zero, and empty values are kept, with presence recorded.
- The original alias keys are kept in an import record.
- Export writes canonical keys. An unchanged feed can be exported verbatim from its import record.
- Re-import needs a preview and an explicit apply.
- Round trip: import, export, import again, with no change in effective settings.

## Result

Done for the reduced scope. Status: closed.

What was built:

- **Store** (`pkg/mgmtstore/feeds.go`, migration `0002_feeds.sql`): feeds stored as TOML documents, so TOML types survive exactly. Each feed has a revision. An import record keeps the feed table as written, aliases included, the present key paths, and the revision the import produced. `ImportFeeds` runs once, and a second call returns `ErrAlreadyImported`. `ApplyReimport` checks every touched feed against the revision its preview saw, and writes nothing on a mismatch (`ErrRevisionConflict`).
- **Importer** (`cmd/podsync/feed_import.go`): `importFeeds` validates the whole file with the real loader first, then reads each feed table. `canonicalFeedTable` rewrites only the alias keys, and follows the runtime exactly: `feed_custom` merges the way `mergeFeedCustom` does, using the runtime's own zero test, and the flat SponsorBlock keys resolve the way `SponsorBlockConfig` does, which drops `min_votes` in the flat case.
- **Re-import**: `previewReimport` lists added, removed, changed (with the changed key paths), and unchanged feeds, and writes nothing. `applyReimport` writes that preview.
- **Export**: `exportFeeds` writes canonical keys, or, for a feed unchanged since its last import, the table exactly as the file wrote it.

Tests (`cmd/podsync/feed_import_test.go`), all passing:

- Alias merge and SponsorBlock resolution, rule by rule.
- Round trip on the 15-feed fixture: import, export, reload, and every feed's effective settings match. Importing the export again gives the same canonical tables. A deliberate break of the alias merge makes this test fail on `feed09`, so the test does check the merge.
- Presence: absent, explicit false, zero, and empty stay distinct, and explicit values survive into the canonical table.
- Import runs once; an invalid configuration imports nothing; re-import previews, then applies; a stale preview is refused and writes nothing; verbatim export keeps the aliases of an unchanged feed.

`make test` passes with 19 packages. `golangci-lint run` reports 0 issues.

Not done, and why:

1. **Nothing runs at startup.** By the scope change, the store is not opened or seeded until P4-7.
2. **Only feeds are imported.** The other management settings (`cleanup`, `downloader.self_update`, `downloader.timeout`) are not, and P4-7 needs them before it can switch ownership.
3. **Removing a feed on re-import deletes it.** The preview lists removals, but there is no typed confirmation yet. That safeguard comes with P6-7, and P4-7 should not expose re-import before it.
4. **Verbatim export means unchanged since the last import.** After a re-import, the new raw table is the one exported verbatim.

## Security review follow-up (P8-5)

- SEC-01: export keeps masking every secret; admin import now validates the merged document and never returns current or imported secret values in its response document. Secrets become the unchanged placeholder when a current value exists, or are dropped and counted in `secrets_ignored`, and must be re-entered in the editor.
- SEC-04: CLI and admin imports validate feed IDs and `custom_format.extension` through the normal configuration loader before anything is previewed or applied; unsafe values return validation errors at `feeds.<id>` or `feeds.<id>.custom_format.extension`.
