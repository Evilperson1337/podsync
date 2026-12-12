---
id: P5-4
title: Persist finished signature jobs
phase: 5
status: closed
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

## Result

- Migration 0011 archives terminal signature job snapshots in the management database. Queued and running jobs remain only in the in-memory queue.
- The existing job routes read current jobs from memory and finished jobs from the archive, without showing the same job twice. A finished job can be looked up by ID or listed by feed after restart; the feed list keeps the latest 50 visible, as before.
- The daily P5-3 retention job removes archived jobs strictly older than the same configured history period. Store tests check the exact 90-day boundary, and a real signature check is listed after closing and reopening the database.
