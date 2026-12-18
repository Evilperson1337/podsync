---
id: P5-5
title: Cutting Room capture, preview, profiles, and explicit reprocessing
phase: 5
status: closed
assignee: unassigned
depends_on: P5-1, P5-4
source: docs/wayfinder/PLAN.md, Phase 5, work package 5.5
---

## Goal

Let an administrator shape audio without changing anything they did not ask to change, as decided in `0016`.

This is an umbrella ticket. P5-5a covers capture, P5-5b covers reprocessing with preview, and P5-5c covers copied profiles. It closes when all three close.

## Acceptance criteria

- Capture works only on downloaded media. A capture for a non-downloaded episode is refused with a typed error, and no download starts.
- Editing a signature rule does not change any downloaded episode until a reprocess is started.
- A reprocess shows a preview of every episode it would change before anything is written.
- Profiles are copied into a feed when attached. A profile edit does not change a feed that copied it, until that feed is updated from the profile.

## Result

P5-5a, P5-5b and P5-5c are closed and merged. They cover downloaded-media capture, explicit reprocessing with a preview, and copied profiles with an explicit preview before updating a feed from its profile.
