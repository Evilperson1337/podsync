---
title: Management database choice
label: wayfinder:grilling
mode: HITL
state: closed
blocked_by: none
assignee: josh
---

## Question

Which store holds management state (configuration, users, sessions, audit records, operations), and what does the store guarantee? `0005` gathered the evidence but made no decision. Phase 2 needs this choice before the configuration store can be built.

## Resolution

Decided.

- **Scope:** the management store holds management state only: configuration, users, sessions, audit records, and operations. Episode and media data stays in Badger, and the migration covers only the configuration store.
- **Consistency:** management writes go first and record a pending event. Startup reconciles any event that didn't finish, and an unknown outcome is checked before any retry. There is no shared transaction across the two stores.
- **Build:** releases stay `CGO_ENABLED=0`, which rules out the cgo SQLite driver.
- **Engine:** SQLite through the pure-Go `modernc` driver. Before the phase 2 build, it must pass a write-durability test on Linux, Windows, macOS, and arm. If it fails, the fallback is Badger with prefix-built indexes.
- **Migrations:** versioned and applied in order at startup, with a backup written before each one. Rollback restores that backup. The binary refuses to start if the schema is newer than it understands.

Open item carried to the map: the platform durability test, which becomes a phase 2 task.
