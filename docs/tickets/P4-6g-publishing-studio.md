---
id: P4-6g
title: Publishing Studio workspace
phase: 4
status: open
assignee: unassigned
depends_on: P4-6b, P4-6c, P4-6e
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Publishing Studio workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-publishing-v3.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-publishing-v3-overview.png, -workspace.png)
- Old screen it replaces: the Overview tab as a whole, together with Library and Podcast details

## Data

Everything the three workspaces it ties together already use. Add endpoints only for what the handoff shows and no API serves.

## Acceptance criteria

- The studio gathers one feed's overview: publication status, recent episodes, operations in flight, and entry points to configuration, episodes and processing.
- It reuses the components and states of the earlier workspaces; no state is drawn by the studio itself.
- It is administrator-only; a listener gets the `permission` state in the page and 403 from the server.
- When this and Library, Podcast details and Feed configuration have passed the shared checks, the old Overview and Feeds tabs are removed.
- Meets every shared check in `P4-6-phase4-workspaces.md`.
