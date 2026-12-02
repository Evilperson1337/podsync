---
id: P4-7
title: Switch feed ownership to the management store
phase: 4
status: open
assignee: unassigned
depends_on: P2-3, P4-6, P6-7
source: docs/wayfinder/tickets/0008-configuration-ownership.md (Q6); split out of P2-3 by user decision
---

## Goal

Make the management store the owner of feeds and other management settings, as decided in `0008`, and move the admin editor onto it. Until this ticket, the TOML file and the current editor stay in charge.

## Acceptance criteria

- The management store is already open at startup (moved to P3-2). This ticket adds the feed seed.
- The other management settings (`cleanup`, `downloader.self_update`, `downloader.timeout`) are imported along with feeds, because P2-3 imported feeds only.
- Re-import that removes feeds is not exposed until the P6-7 typed confirmation exists.
- On first run, the TOML file seeds the store through the P2-3 import.
- After the seed, a file edit to a feed is ignored with a logged warning. Re-import uses the P2-3 preview and explicit apply.
- The admin editor saves management settings to the store, and shows deployment settings read-only (`0008` Q2).
- The running feeds and schedules come from the store, not the file.
- `TestConfigReloaderAppliesFeedsAndTokens` and `TestWatchConfigFile` are replaced, because they expect file edits to reach feeds.
- The deployment-tier file watcher still reloads deployment settings.
