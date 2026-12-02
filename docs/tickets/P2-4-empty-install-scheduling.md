---
id: P2-4
title: Support an empty installation and reconcile schedules on reload
phase: 2
status: open
assignee: unassigned
depends_on: P2-1
source: docs/wayfinder/PLAN.md, Phase 2, work package 2.4
---

## Goal

Make an installation with no feeds a supported state, and keep schedules in step with configuration.

## Acceptance criteria

- Startup with no feeds succeeds, logs the existing warning that points to the admin UI, and serves the admin interface.
- Schedules are reconciled on configuration reload.
- No per-feed timezone is added. Current behaviour is kept, as recorded in `0010`.
