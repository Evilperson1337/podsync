---
id: P4-7
title: Switch feed ownership to the management store
phase: 4
status: closed
assignee: josh
depends_on: P2-3, P4-6
source: docs/wayfinder/tickets/0008-configuration-ownership.md (Q6); split out of P2-3 by user decision
notes: P6-7 was a dependency only for re-import that removes feeds. The project lead had this ticket done first without that path; removal by re-import is left to P6-7.
---

## Goal

Make the management store the owner of feeds and other management settings, as decided in `0008`, and move the admin editor onto it. Until this ticket, the TOML file and the current editor stay in charge.

## Acceptance criteria

- The management store is already open at startup (moved to P3-2). This ticket adds the feed seed.
- The other management settings (`cleanup`, `downloader.self_update`, `downloader.timeout`) are imported along with feeds, because P2-3 imported feeds only.
- Re-import that removes feeds is not exposed until the P6-7 typed confirmation exists. (Done that way: re-import only adds and updates. Removal is P6-7's work.)
- On first run, the TOML file seeds the store through the P2-3 import.
- After the seed, a file edit to a feed is ignored with a logged warning. Re-import uses the P2-3 preview and explicit apply.
- The admin editor saves management settings to the store, and shows deployment settings read-only (`0008` Q2).
- The running feeds and schedules come from the store, not the file.
- `TestConfigReloaderAppliesFeedsAndTokens` and `TestWatchConfigFile` are replaced, because they expect file edits to reach feeds.
- The deployment-tier file watcher still reloads deployment settings.

## Plan

Scope limit from the project lead: everything above except a path that removes feeds on re-import. Re-import adds and updates only; removal stays unexposed until P6-7's typed confirmation.

- **Composition.** The running configuration is the file's document with the management paths (`feeds`, `cleanup`, `downloader.self_update`, `downloader.timeout`, from `settingTiers`) replaced by the store's. The result is loaded through `loadConfigData`, so defaults, environment overrides and validation are unchanged.
- **First run.** If the store has no import run, the file seeds it through the P2-3 import, now also carrying `cleanup`, `downloader.self_update` and `downloader.timeout` (new `management_settings` table, migration 0007), in one transaction.
- **Later starts and reloads.** The file is compared with the import record. Each feed (or the global settings) that differs is logged once per start: the file change is ignored, and re-import is how to apply it.
- **Running feeds and schedules.** `configReloader` composes on every reload, so a store change followed by `Reload` reschedules without a restart, the same `feedSchedule.Apply` path P2-4 uses for an empty install.
- **Editor.** `GET /api/config` returns the composed document plus the tier of each path. `PUT` writes management paths to the store and secret paths to the file (setup's password hash and the Rumble cookies path), and refuses a change to a deployment path. The old editor shows deployment settings disabled. Restoring a file backup is refused, because it would bypass that rule. Importing a file in the editor keeps feeds the file lacks.
- **Re-import.** `podsync --reimport` prints the P2-3 preview; `--reimport --apply` writes added and changed feeds and settings. Feeds in the store but not in the file are listed and kept.
- **Tests.** `TestConfigReloaderAppliesFeedsAndTokens` and `TestWatchConfigFile` are replaced by tests that a file edit to a feed is ignored with one warning, that a store change reschedules, that tokens and deployment settings still reload from the file, and that the watcher still fires. An upgrade test checks that an existing file's feeds load identically after the first start.

## Result

All acceptance criteria are met, with re-import limited to adding and updating as the project lead decided.

- **Store** (`pkg/mgmtstore`). Migration `0007_management_settings.sql` adds one row for `cleanup`, `downloader.self_update` and `downloader.timeout`, as a TOML document of the keys that are set, plus what the file said at the last import. `Store.Import` (was `ImportFeeds`) writes feeds and settings in one transaction, once. `ApplyReimport` no longer takes removals and checks the settings revision. `SaveManagement` writes editor saves: feeds upserted or removed and settings replaced, with import records left alone.
- **Composition** (`cmd/podsync/managed_config.go`). The running configuration is the file's document with `feeds` and the settings paths from `settingTiers` replaced by the store's, rendered in the file's format and loaded through `loadConfigData`. Defaults, environment overrides (`PODSYNC__FEEDS__...` included) and validation work as before.
- **Startup** (`cmd/podsync/main.go`). The management store now opens right after the log setup, before `ytdl.New`, because the downloader settings come from it. If no import has run, the file seeds the store. The log says how many feeds were imported and how to re-import. Headless mode uses the same composed configuration.
- **File edits** are compared with the import record on every start and reload. Each feed that changed, was added or was removed, and the global settings, gets one warning per process. The warning names the feed ID only, never values, and says how to re-import. A removed feed keeps running.
- **Reload** (`configReloader`). It composes on every `Reload`, so an editor save, or `SIGHUP` after a re-import, reschedules through `feedSchedule.Apply` without a restart. The file watcher and `SIGHUP` still reload tokens and the Rumble cookies file, and still warn about restart-only sections.
- **Editor** (`configEditorStore`, was `fileConfigStore`). `GET /api/config` returns the composed document and `tiers`. `PUT` saves management settings to the store and secret references (`tokens`, `admin.password_hash`, `oidc.client_secret`, `providers.rumble.cookies_file`) to the file. It refuses any change to a deployment setting with a `422` naming the path. The version covers the file and the store. Restore is refused, and History only lists backups. An editor import adds and updates and keeps missing feeds and current deployment values. The old editor draws deployment settings disabled with a read-only badge. Setup still saves the password hash to the file, so P4-9 is unchanged.
- **Re-import** (`cmd/podsync/reimport.go`). `podsync --reimport` prints added and changed feeds with their changed keys, changed global settings, and the feeds it keeps. It writes nothing. `--reimport --apply` writes the same preview, checking revisions. A running Podsync applies it on `SIGHUP` or restart.
- **Tests.** Replaced: `TestConfigReloaderAppliesFeedsAndTokens` became `TestConfigReloaderAppliesStoreFeedsAndFileTokens`, and `TestWatchConfigFile` became `TestWatchConfigFileReloadsDeploymentSettings` and `TestWatchConfigFileSettles`. New: `TestFirstStartKeepsAnExistingInstallationsFeeds` (the 15-feed fixture loads with identical effective feeds, cleanup, downloader and tokens after the seed, and a second start does not import again), `TestFirstStartImportsTheGlobalManagementSettings`, `TestConfigStoreRefusesDeploymentEdits`, `TestConfigStoreSaveWritesFeedsToTheStore`, `TestConfigStoreSaveWritesSecretsToTheFile`, `TestConfigStoreParseImportsOnlyAddAndUpdate`, `TestConfigStoreRestoreIsRefused`, `TestRunReimportPreviewsThenAppliesWithoutRemoving`, and store tests in `pkg/mgmtstore/management_test.go`. `TestEmptyInstallSchedulesFeedAddedLater` and `TestConfigReloaderRemovesAllFeeds` now change the store.

**Binary and browser run** (built binary, headless Brave over CDP, scratch scripts outside the repository). A TOML with two feeds and a literal YouTube token started, logged "Imported 2 feeds", and `/api/status` listed both on their schedules. Editing `feeds.alpha`'s schedule and adding `feeds.gamma` in the file logged one warning for each, and the schedule did not change. In `/app/feeds/alpha/settings`, the page showed the store's schedule. Saving a new schedule and page size changed `/api/status` at once, left the file unchanged with no backup, and survived a restart. That restart logged the two file warnings again, once each, and did not import again. In the old editor, `server` showed the read-only badge with disabled inputs, `feeds` was editable, and in `downloader` only `custom_binary` was locked. A `PUT` changing `server.port` got `422` naming `server.port`. A file edit to the token and `[log]` reloaded: "changes to [log] take effect after Podsync is restarted", and `pending_restart` was `["log"]`. `podsync --reimport` listed gamma to add and alpha's changed keys. `--reimport --apply`, run after `feeds.beta` was deleted from the file, kept beta, and `SIGHUP` scheduled gamma. The token appeared in no log, API response or page. Upgrade: the `412e3ae` binary ran on a TOML, then this binary on the same data. It backed up `management.db` before migration 0007 and imported both feeds.

Not done, or limits:

- **Re-import removal** was P6-7's work and is now wired: the preview lists the feeds the file no longer has with a removal token, and `--reimport --apply --removal-token <token> --confirm-removal <count>` removes them (see P6-7's Result). Without both flags a re-import still only adds and updates.
- **Startup still loads the whole file first**, to find the database path. A file whose feed table no longer validates stops startup even though the store's copy is used. A reload ignores such a file feed.
- **The literal-token warning repeats** at startup, once per load: the file, the first-start import, and the composed configuration.
- **`--reimport --apply` from another process** relies on SQLite locking and the store's revision checks. The editor's save checks the version under its own lock, so an apply landing between an editor load and save makes that save a `409`, as intended. An apply landing inside the editor's own save transaction is not ruled out.
- **A feed deleted in the editor that is still in the file** is warned about at every start as "added to the configuration file after it was imported", because deleting it drops its import record.
- `--check-config` still validates the file alone and counts the file's feeds.
- The new interface (`/app/`) has no screen for deployment settings, so only the old editor shows them read-only.
