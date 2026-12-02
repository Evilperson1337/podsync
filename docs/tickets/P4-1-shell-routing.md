---
id: P4-1
title: App shell, role-based navigation, and history routes
phase: 4
status: open
assignee: unassigned
depends_on: P4-2
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.1
---

## Goal

Build the one shell that every screen lives in, as decided in `0015`.

## Acceptance criteria

- Navigation is generated from the signed-in role. A listener never sees admin routes.
- Routes use the browser history API. The server returns the app shell for app paths only, never for `/api/`, RSS, OPML, enclosure, or artwork paths.
- Deep links use stable feed and episode IDs, not array positions.
- Back and forward work, and draft continuity is kept.
