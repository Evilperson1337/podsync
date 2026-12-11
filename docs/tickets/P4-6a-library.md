---
id: P4-6a
title: Library workspace
phase: 4
status: open
assignee: unassigned
depends_on: P4-3, P4-4, P4-5
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Library workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-library-v3.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-library-v3.png, -listener.png, -mobile.png)
- Old screen it replaces: Overview and Feeds tabs (`ui/feeds.js`)

## Data

`GET /api/status` has each feed's id, title, schedule, last success and failure, and episode counts. Artwork and descriptions are gaps: check what `/api/status` and the feed config carry, add the smallest read endpoint that is missing, and record it in `docs/admin.md`.

## Acceptance criteria

- Library lists every feed as an artwork card (`ps-artwork-card`) with title, status (`ps-status-label`), episode counts and last update, from the real API.
- Search and filter chips (`ps-filter-chips`) narrow the list; no results shows the `search` state, an empty installation shows `empty`, a failed request shows `failure`.
- A card opens Podcast details by feed ID (`/app/feeds/:feedId`).
- Feed titles are available to the shell, so the player's subtitle (P4-5) shows the feed title instead of the feed ID.
- Meets every shared check in `P4-6-phase4-workspaces.md`.
