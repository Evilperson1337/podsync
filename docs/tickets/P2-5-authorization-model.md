---
id: P2-5
title: Authorization model, roles, recovery admin, and typed errors
phase: 2
status: open
assignee: unassigned
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 2, work package 2.5
---

## Goal

Define the roles, the single authorization function, and the error contract, without building sessions yet (that is phase 3).

## Acceptance criteria

- Two installation-wide roles exist: administrator and listener. Per-feed grants are not built.
- One authorization function is the only check that routes call.
- A recovery administrator is created on first run.
- Group mapping is read from deployment configuration. A user with no matching group has no role.
- Errors are typed: 401 and 403 are distinct, 409 and 412 carry revision conflicts, 503 carries maintenance state, and every failure carries a correlation ID.
