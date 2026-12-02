---
id: P3-2
title: Local accounts, recovery administrator, and Basic auth deprecation
phase: 3
status: open
assignee: unassigned
depends_on: P2-5
source: docs/wayfinder/PLAN.md, Phase 3, work package 3.2
---

## Goal

Provide local sign-in that works even when the identity provider is down.

## Acceptance criteria

- Local account passwords are stored as hashes.
- A recovery administrator is created on first run, and it can sign in while the identity provider is unreachable.
- HTTP Basic auth is kept only for scripts, and the admin UI marks it as deprecated.
- The existing `password_hash` migrates into the first local administrator.
- Moved here from P2-5 and P4-7: Podsync opens the management store at startup, so its migrations run then. Users and sessions live in the store, so it must be open from this phase. Feed seeding still waits for P4-7.
- On first run, the recovery administrator is created with `mgmtstore.EnsureRecoveryAdmin` (built in P2-5), using the first-run password hash.
