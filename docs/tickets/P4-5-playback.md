---
id: P4-5
title: Shell-level player that persists across navigation
phase: 4
status: open
assignee: unassigned
depends_on: P4-1
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.5
---

## Goal

Keep playback going while a user moves around the app, as decided in `0015`.

## Acceptance criteria

- The player is part of the shell and persists across every screen for any signed-in user.
- It pauses and clears protected presentation when the session expires.
