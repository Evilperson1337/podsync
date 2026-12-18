---
id: P5-1
title: Per-field manual override layer that sync never overwrites
phase: 5
status: closed
assignee: unassigned
depends_on: P2-2, P4-3
source: docs/wayfinder/PLAN.md, Phase 5, work package 5.1
---

## Goal

Keep manual metadata edits through every sync, as decided in `0016`.

## Acceptance criteria

- Overrides for title, description, artwork, author, and order are stored per field, with source and time, in the management store.
- Sync writes only the synced layer. A manual title survives a sync run.
- Clearing an override restores the synced value.
- A sync run that changes the synced title leaves the override in place, and the override wins on every read.

## Result

- Migration 0008 stores one value per feed or episode field, with source and timestamp. Removing a feed removes its overrides.
- Publication and admin reads apply the manual layer to copies. The updater still receives the original Badger storage, so sync cannot write an override into the synced layer.
- RSS, OPML, and admin reads use the effective value. A test changes the synced title after setting an override, checks that the manual title still publishes, and checks that clearing it reveals the current underlying value.
- P5-2 owns the review actions that set or clear these records. Those actions must republish the affected RSS and OPML files immediately; otherwise subscribers see the change only after the next publication.
