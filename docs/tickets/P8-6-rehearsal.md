---
id: P8-6
title: End-to-end migration and recovery rehearsal on fixtures
phase: 8
status: open
assignee: unassigned
depends_on: P2-3, P6-4, P6-5
source: docs/wayfinder/PLAN.md, Phase 8, work package 8.6
---

## Goal

Prove the migration and recovery paths work together before release.

## Acceptance criteria

- The run covers: configuration import, the store migration with rollback, a backup restore into an isolated directory, and a storage migration.
- Everything runs on fixtures.
- The rollback is performed and recorded.
