---
id: P4-6c
title: Episode details workspace
phase: 4
status: open
assignee: unassigned
depends_on: P4-6b
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Episode details workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-episode-v2.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-episode-v2.png, -diagnostics.png, -listener.png, -mobile.png)
- Old screen it replaces: the episode view (`ui/episode.js`)

## Data

`GET /api/feeds/{id}/episodes` and the media route used by the player (P4-5). Diagnostics need the episode's state and failure reason; check what the episodes endpoint returns and add only what is missing.

## Acceptance criteria

- The page shows the episode's title, description, publication date, duration, status and, for administrators, diagnostics (state, failure reason, files), from the real API.
- Play uses the shell player (P4-5) with the real title and feed title; Play is disabled with a reason when the media is not downloaded. The placeholder's Play button is replaced.
- A missing episode shows not-found; an episode whose media is gone shows the right state.
- A deep link with an ID that needs encoding resolves after a reload.
- Meets every shared check in `P4-6-phase4-workspaces.md`.
