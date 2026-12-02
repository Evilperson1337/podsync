---
id: P7-5
title: Feed deletion gated on retirement, backup, dry run, and typed ID
phase: 7
status: open
assignee: unassigned
depends_on: P7-4, P6-5, P6-7
source: docs/wayfinder/PLAN.md, Phase 7, work package 7.5
---

## Goal

Make permanent deletion of a feed hard to do by accident, as decided in `0018`.

## Acceptance criteria

- Deleting a feed that is not retired is refused.
- Deleting a retired feed requires a Recovery Vault backup, a dry-run plan, and the typed feed ID.
