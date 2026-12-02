---
id: P6-4
title: Media archive inventory, cleanup dry run, and resumable migration
phase: 6
status: open
assignee: unassigned
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 6, work package 6.4
---

## Goal

Keep media storage inspectable and movable without loss, as decided in `0017`.

## Acceptance criteria

- The storage inventory lists each media object with its checksum.
- Cleanup shows a dry-run plan before it runs.
- A local-to-S3 migration copies, verifies each file's checksum, and switches the backend last.
- The migration resumes after an interruption.
- The source is kept until an administrator confirms.
