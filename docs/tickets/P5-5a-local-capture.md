---
id: P5-5a
title: Capture only downloaded media
phase: 5
status: closed
assignee: unassigned
depends_on: P5-4
source: docs/wayfinder/PLAN.md, Phase 5, work package 5.5
---

## Goal

Refuse clip capture from an episode that is not downloaded, before any decoder or downloader runs.

## Result

- The existing Cutting Room already captures a local stored file and never calls the downloader. The update manager now explicitly checks the episode's downloaded status before resolving media.
- A non-downloaded episode gets a typed 422 validation error from the clip endpoint. The validation test checks the typed error and that the fake downloader was never called.
