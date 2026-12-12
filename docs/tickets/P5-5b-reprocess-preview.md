---
id: P5-5b
title: Explicit reprocessing with per-episode preview
phase: 5
status: closed
assignee: unassigned
depends_on: P5-5a
source: docs/wayfinder/PLAN.md, Phase 5, work package 5.5
---

## Acceptance criteria

- Editing a signature rule does not change any downloaded episode until an administrator starts a reprocess.
- A feed or single-episode reprocess previews every episode it plans to change before writing media.
- Applying a stale preview is refused; the admin interface shows the planned episodes and requires an explicit action.

## Result

- Reprocessing is explicit. Editing a rule changes nothing until a reprocess or apply job starts with a `preview_token`.
- `GET /api/feeds/{id}/reprocess-preview` lists every downloaded episode a feed or episode reprocess would replace, before any media is written.
- A job runs only if the token still matches the current preview. The check runs again under the feed lock, so a stale preview returns `409`.
- A feed-wide reprocess (`reprocess_feed`) runs one episode at a time and keeps going after a single failure.
- Behaviour change: `apply` now also requires a reviewed preview token.
