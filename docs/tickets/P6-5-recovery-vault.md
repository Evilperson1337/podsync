---
id: P6-5
title: Encrypted backups, restore rehearsal, and disk-space check
phase: 6
status: open
assignee: unassigned
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 6, work package 6.5
---

## Goal

Make backups restorable and restores safe, as decided in `0017` and `0020`.

## Acceptance criteria

- Backups hold the management store, the import records, and a checksum manifest of media. They are encrypted with an operator key held outside the store.
- A backup decrypts only with the operator key.
- Every restore runs a rehearsal into a separate directory, verifies checksums and schema, and applies only after the rehearsal passes.
- A corrupted backup fails in the rehearsal, and the live data is unchanged.
- A restore with less than twice the backup's size in free space is refused, with a typed error that states the space needed.
