---
id: P5-1
title: Per-field manual override layer that sync never overwrites
phase: 5
status: open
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
