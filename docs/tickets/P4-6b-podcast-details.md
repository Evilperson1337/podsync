---
id: P4-6b
title: Podcast details workspace
phase: 4
status: open
assignee: unassigned
depends_on: P4-6a
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Podcast details workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-details-v2.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-details-v2.png, -listener.png, -mobile.png, -player.png)
- Old screen it replaces: per-feed rows in `ui/feeds.js` and `ui/manage.js`

## Data

`GET /api/status` (feed), `GET /api/feeds/{id}/episodes`, `POST /api/feeds/{id}/update` (already tracked as an operation by P4-4).

## Acceptance criteria

- The page shows the feed's artwork, title, source, schedule, last result and episode table (`ps-episode-table`), from the real API.
- Update now starts an operation and shows it in the operation center; a failure shows its safe message and Retry.
- An unknown feed ID shows a not-found state, never an empty page.
- Opening an episode goes to Episode details by stable episode ID.
- Meets every shared check in `P4-6-phase4-workspaces.md`.
