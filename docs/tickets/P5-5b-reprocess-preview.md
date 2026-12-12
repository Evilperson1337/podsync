---
id: P5-5b
title: Explicit reprocessing with per-episode preview
phase: 5
status: open
assignee: unassigned
depends_on: P5-5a
source: docs/wayfinder/PLAN.md, Phase 5, work package 5.5
---

## Acceptance criteria

- Editing a signature rule does not change any downloaded episode until an administrator starts a reprocess.
- A feed or single-episode reprocess previews every episode it plans to change before writing media.
- Applying a stale preview is refused; the admin interface shows the planned episodes and requires an explicit action.
