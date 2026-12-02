---
id: P5-4
title: Persist finished signature jobs
phase: 5
status: open
assignee: unassigned
depends_on: P5-3
source: docs/wayfinder/PLAN.md, Phase 5, work package 5.4
---

## Goal

Keep signature job history across restarts, as decided in `0016`.

## Acceptance criteria

- A finished signature job is stored in the management store with the same 90-day retention as history.
- A job finished before a restart is still listed after it.
- Active jobs stay in memory only.
