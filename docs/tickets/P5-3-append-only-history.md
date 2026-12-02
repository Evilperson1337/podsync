---
id: P5-3
title: Append-only execution and decision history with 90-day retention
phase: 5
status: open
assignee: unassigned
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 5, work package 5.3
---

## Goal

Answer "why was this episode skipped last month" with durable records, as decided in `0016`.

## Acceptance criteria

- Every run and every episode decision writes an append-only record with its execution ID.
- A record survives a restart.
- A retention job removes history older than 90 days, and removes nothing newer.
- The 90-day period is a management setting with that default.
