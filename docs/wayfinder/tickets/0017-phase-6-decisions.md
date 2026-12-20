---
title: Phase 6 decisions
label: wayfinder:grilling
mode: HITL
state: closed
blocked_by: 0011
assignee: josh
---

## Question

What do backups contain, how are destructive actions guarded, where may probes and webhooks connect, how are engines and restores managed, how is protection and storage migration handled, and how long are revisions kept?

## Resolution

Decided. Full text in `docs/wayfinder/PLAN.md`, phase 6.

- **Backups:** management store, import records, and a checksum manifest of media, encrypted with an operator key held outside the store. Media stays with the storage layer.
- **Destructive actions** (permanent deletion, storage cleanup, restore): a dry-run plan first, and the feed ID typed before they run. Other consequential actions use a plain confirmation.
- **Probes and webhooks:** only to the configured hostname and the deployment's list. Private, loopback, and link-local addresses are blocked unless the deployment allows them.
- **Engine versions:** the last three downloader binaries kept, with pin and rollback. Self-update is off by default.
- **Restores rehearse first** in a separate directory, verify checksums and schema, then apply. They still need the typed confirmation.
- **Protection:** protected episodes are never removed by cleanup. An unpublish can be undone from the ledger.
- **Storage migration:** copy, verify each file, and switch the backend last. The source stays until an administrator confirms.
- **Revision snapshots:** kept 90 days, the same as history.
