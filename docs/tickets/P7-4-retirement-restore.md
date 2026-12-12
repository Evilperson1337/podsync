---
id: P7-4
title: Feed retirement and restore without backfill
phase: 7
status: open
assignee: unassigned
depends_on: P7-1
source: docs/wayfinder/PLAN.md, Phase 7, work package 7.4
---

## Goal

Stop a feed's updates without breaking its subscribers, as decided in `0018`.

## Acceptance criteria

- Retiring a feed cancels its queued runs, lets its active run finish, and then removes its schedule.
- The feed URL keeps serving its last published state.
- Restoring a retired feed resumes its schedule with normal page-size limits. It does not download a backlog in one run.
