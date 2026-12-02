---
id: P5-5
title: Cutting Room capture, preview, profiles, and explicit reprocessing
phase: 5
status: open
assignee: unassigned
depends_on: P5-1, P5-4
source: docs/wayfinder/PLAN.md, Phase 5, work package 5.5
---

## Goal

Let an administrator shape audio without changing anything they did not ask to change, as decided in `0016`.

## Acceptance criteria

- Capture works only on downloaded media. A capture for a non-downloaded episode is refused with a typed error, and no download starts.
- Editing a signature rule does not change any downloaded episode until a reprocess is started.
- A reprocess shows a preview of every episode it would change before anything is written.
- Profiles are copied into a feed when attached. A profile edit does not change a feed that copied it, until that feed is updated from the profile.
