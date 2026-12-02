---
id: P8-2
title: Playwright suite across all workspaces and widths
phase: 8
status: open
assignee: unassigned
depends_on: P8-1
source: docs/wayfinder/PLAN.md, Phase 8, work package 8.2
---

## Goal

Test every workspace in a real browser at every width, as decided in `0019`.

## Acceptance criteria

- Playwright tests run for every workspace at 390, 768, 1024, and 1440 px.
- At 390 px there is no horizontal scroll, and no header is duplicated.
