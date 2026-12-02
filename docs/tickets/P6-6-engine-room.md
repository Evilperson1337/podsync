---
id: P6-6
title: Engine Room version history, pin and rollback, and hook allow-list
phase: 6
status: open
assignee: unassigned
depends_on: P2-1
source: docs/wayfinder/PLAN.md, Phase 6, work package 6.6
---

## Goal

Make downloader changes reversible and hooks restricted, as decided in `0017` and `0008`.

## Acceptance criteria

- The last three downloader binaries are kept, with pin and rollback.
- Self-update is off by default, and stays off until an administrator enables it in management settings.
- A hook not on the allow-list cannot be selected in the UI, and the server rejects it too.
