---
id: P6-2
title: Episode ledger with protection and reversible unpublish
phase: 6
status: open
assignee: unassigned
depends_on: P6-1
source: docs/wayfinder/PLAN.md, Phase 6, work package 6.2
---

## Goal

Let an administrator protect episodes and unpublish them safely, as decided in `0017`.

## Acceptance criteria

- The ledger lists each episode with its lifecycle and protection.
- A protected episode survives a cleanup run that would otherwise remove it. Unprotecting it restores normal cleanup.
- Manual unpublish removes the episode from the feed. Undo returns it, with its history intact.
