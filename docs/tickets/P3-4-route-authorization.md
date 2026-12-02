---
id: P3-4
title: One authorization function on every write route
phase: 3
status: open
assignee: unassigned
depends_on: P3-1
source: docs/wayfinder/PLAN.md, Phase 3, work package 3.4
---

## Goal

Make the server, not the navigation, the boundary for every change, as decided in `0013`.

## Acceptance criteria

- Every write route calls the single authorization function.
- A write without a valid session is rejected with a typed 401 or 403.
- Public read routes (feed XML, OPML, enclosures, artwork, health) return the same response with or without a session.
- Personal read routes (`/api/v1/me/...` and operation status for the caller's own account) require a session.
- `private_feed` does not change any access check.
- Routes call `authz.Authorize` (built in P2-5) and report failures with `apierror.Write`, behind `apierror.Middleware`, so every failure carries a correlation ID.
