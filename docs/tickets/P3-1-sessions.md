---
id: P3-1
title: Secure cookie sessions with timeouts and audience
phase: 3
status: open
assignee: unassigned
depends_on: P2-5
source: docs/wayfinder/PLAN.md, Phase 3, work package 3.1
---

## Goal

Replace per-request credentials for the UI with server-side sessions, as decided in `0009`.

## Acceptance criteria

- Cookies carry `Secure`, `HttpOnly`, and `SameSite=Strict`.
- Idle timeout is 30 minutes and absolute timeout is 12 hours. An expired session cannot write.
- Login is rate-limited per account and per source address, as set in `0014`.
- Logout invalidates the session on the server.
- Each session records its audience, `admin` or `listener`, and each server refuses the other audience's sessions.
