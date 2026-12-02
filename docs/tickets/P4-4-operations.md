---
id: P4-4
title: Operation progress by polling, with unconfirmed state
phase: 4
status: open
assignee: unassigned
depends_on: P3-4
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.4
---

## Goal

Show long-running work honestly, as decided in `0015`.

## Acceptance criteria

- A `202` response is shown as accepted, not complete.
- The browser polls `GET /api/v1/operations/{id}`, starting at 1 second and backing off to 10 seconds. It stops at a terminal state, or when the tab is hidden.
- After a reconnect or reload, the state shows as "unconfirmed" until a fresh read succeeds. It is never shown as success.
- Administrators see every operation. Listeners see only their own, and the server checks this on every read.
