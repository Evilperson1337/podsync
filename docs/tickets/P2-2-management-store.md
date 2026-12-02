---
id: P2-2
title: Build the management store with migrations and an outbox
phase: 2
status: open
assignee: unassigned
depends_on: P2-1
source: docs/wayfinder/PLAN.md, Phase 2, work package 2.2
---

## Goal

Hold management state in SQLite through the pure-Go `modernc` driver, as decided in `0011`, behind a durability gate.

## Acceptance criteria

- A write-durability test passes on Linux, Windows, macOS, and arm. If it fails on any platform, the Badger fallback is taken and recorded before any other work in this ticket.
- Migrations are versioned and run at startup. A backup is written before each one.
- The binary refuses to start if the schema is newer than it understands.
- Management writes record a pending event. Startup reconciles pending events, and an unknown outcome is checked before any retry.
