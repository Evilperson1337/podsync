---
id: P5-5c
title: Copy audio profiles into feeds
phase: 5
status: closed
assignee: unassigned
depends_on: P5-5b
source: docs/wayfinder/PLAN.md, Phase 5, work package 5.5
---

## Acceptance criteria

- Attaching a profile copies its processing settings into the feed.
- Editing a profile leaves a feed that copied it unchanged.
- Updating a feed from its profile is explicit and previews the differences before saving.

## Result

- Migration `0012` adds `audio_profiles` (name, settings, revision) and `feed_profiles`. `feed_profiles` records only which profile and revision a feed copied. It is removed with the feed or the profile.
- A copy writes the profile's Processing settings into the feed's own table through the configuration editor's save, so it is validated and reloaded like any save. Fields the profile leaves unset are removed from the feed.
- Editing a profile changes no feed. The feed shows that its profile moved on, and updating it is the same preview and copy.
- `GET /api/v1/feeds/{id}/profile-preview` lists every differing setting with a token. `POST /api/v1/feeds/{id}/profile` refuses a stale token with `409`. The token covers the feed's Processing values and the profile revision, like the P5-5b reprocess preview.
- Routes are administrator-only. Feed configuration's Processing section has the Audio profile panel.
