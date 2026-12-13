---
id: P6-7
title: Shared dry-run and typed confirmation for destructive actions
phase: 6
status: open
assignee: unassigned
depends_on: P6-5
source: docs/wayfinder/PLAN.md, Phase 6, work package 6.7
---

## Goal

Use one safeguard flow for every destructive action, as decided in `0017`.

## Acceptance criteria

- Permanent deletion, storage cleanup, and restore each show a dry-run plan first.
- Each of those three requires the feed ID to be typed before it runs.
- Other consequential actions use a plain confirmation.
- Each destructive action refuses to run without its dry-run plan and typed ID.
- Re-import can remove feeds the configuration file no longer has, behind this safeguard. P4-7 left this out: today a re-import (`podsync --reimport --apply`) only adds and updates, and its preview lists the feeds it keeps. Adding removal means filling `mgmtstore.ReimportChanges` with the removed feeds again (P2-3 had this) and exposing it only through the typed confirmation.

## Handoff from P6-5

- `recovery.Vault.Restore` rehearses a backup and applies it only if that rehearsal passes. Nothing calls it yet: wire it behind this ticket's dry-run plan and typed confirmation, with Podsync's management store closed while it runs.
- P6-5 built the Recovery Vault API but no workspace in the new interface. Build that workspace here, with the restore flow.
