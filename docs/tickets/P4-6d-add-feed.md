---
id: P4-6d
title: Add feed workspace
phase: 4
status: open
assignee: unassigned
depends_on: P4-6a
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Add feed workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-add-feed-v2.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-add-feed-v2.png, -source.png, -metadata.png, -settings.png, -review.png, -processing.png, -mobile.png)
- Old screen it replaces: the add-feed flow in `ui/manage.js`

## Data

`GET /api/feed-url` (source check), `PUT /api/config` with the revision (`409` on conflict, `422` field errors). Until P4-7 the TOML file still owns feeds, so this saves through the existing config editor API.

## Acceptance criteria

- The steps in the handoff (source, metadata, settings, review, processing) work in order with Back and a visible step indicator; keyboard and screen-reader order follow the steps.
- The source is checked through the real endpoint; field errors from `422` appear next to their fields (`ps-revision-form`); a `409` shows the `conflict` state without overwriting.
- After saving, the first update runs as an operation shown in the operation center and the user lands on the new feed's Podcast details.
- Leaving with unsaved input uses the draft policy (`drafts.js`): nothing sensitive is kept.
- Meets every shared check in `P4-6-phase4-workspaces.md`.
