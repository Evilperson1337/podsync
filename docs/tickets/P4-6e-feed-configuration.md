---
id: P4-6e
title: Feed configuration workspace
phase: 4
status: open
assignee: unassigned
depends_on: P4-6b
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Feed configuration workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-feed-config-v3.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-feed-config-v3.png, -filters.png, -processing.png, -mobile.png)
- Old screen it replaces: per-feed editing in `ui/editor.js` and `ui/manage.js`

## Data

`GET/PUT /api/config` with its revision and `GET /api/schema`. Until P4-7 the file owns feeds, so this is the same API as today.

## Acceptance criteria

- Every feed option the editor exposes today is reachable here (the requirements matrix and `docs/admin.md` list them); nothing is dropped.
- Filters use the rule builder (`ps-rule-builder`); sections follow the handoff tabs (`ps-tabs`).
- Save sends the revision; a `409` shows `conflict` with local and server values labelled apart; `422` shows field errors in place; secrets stay masked and are never put in a draft.
- Settings that need a restart say so, as the editor does today.
- Meets every shared check in `P4-6-phase4-workspaces.md`.
