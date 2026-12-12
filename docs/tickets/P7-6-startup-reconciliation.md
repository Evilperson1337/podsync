---
id: P7-6
title: Startup reconciliation of feed state and schedule
phase: 7
status: open
assignee: unassigned
depends_on: P7-4
source: docs/wayfinder/PLAN.md, Phase 7, work package 7.6
---

## Goal

Recover cleanly from a crash in the middle of retirement, as decided in `0018`.

## Acceptance criteria

- At startup, each feed's state is compared with its schedule. A mismatch is fixed.
- Each correction is logged as an event.
- After a crash mid-retirement, startup restores agreement between the feed's state and its schedule.
- Retiring the last feed leaves an installation that starts, warns, and serves the admin interface.
