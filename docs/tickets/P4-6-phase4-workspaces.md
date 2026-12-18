---
id: P4-6
title: Build phase 4 workspaces against the real API
phase: 4
status: closed
assignee: josh
depends_on: P4-3, P4-4, P4-5, P4-6a, P4-6b, P4-6c, P4-6d, P4-6e, P4-6f, P4-6g
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build Library, Podcast details, Episode details, Onboarding, Add feed, Feed configuration, Publishing Studio, and Shared states. Migrate one workspace at a time, as decided in `0012` and `0015`.

This ticket is the umbrella. It holds the checks every workspace must pass and closes when its workspace tickets have closed. Shared states was built by P4-3 (`/app/states`).

| Ticket | Workspace |
|---|---|
| P4-6a | Library |
| P4-6b | Podcast details |
| P4-6c | Episode details |
| P4-6d | Add feed |
| P4-6e | Feed configuration |
| P4-6f | Onboarding and account |
| P4-6g | Publishing Studio |

Suggested order: a, then b and d and f, then c and e, then g.

## Shared checks

Every workspace ticket meets all of these before its old screen is removed.

- It renders from the real API, not prototype data. No iframes.
- Deep links to feed and episode IDs resolve after a reload.
- The player keeps playing across navigation.
- It is checked at 390, 768, 1024, and 1440 px, with no horizontal scroll at 390.
- Keyboard access, focus restore after dialogs, reduced motion, and announced async results are checked.
- A route the role cannot use returns 401 or 403 from the server.
- Screenshots are compared to the approved HTML, and any difference is recorded in the ticket.
- Screens report outcomes through `fromOutcome` and the shared renderer (`docs/ui/states.md`); none draws a state itself.
- Every feature of the old screen it replaces is in the new one, or is listed in the ticket as not built with its owning ticket.
- The old screen is removed only after its replacement passes these checks.

## Open item: listener variants

The handoff shows a listener version of Library, Podcast details, Episode details and Onboarding. The listener server and listener sign-in come in phase 6, and the new interface is mounted on the admin server only. These tickets build the administrator version and keep role-based navigation. The listener versions, with their `/api/v1/me/...` data and a listener media route, are finished when the listener server mounts the interface.

## Result

All seven workspace tickets, P4-6a to P4-6g, are closed, and the old Overview and Feeds tabs are gone from the current interface (P4-6g). Shared states was built by P4-3. The listener variants wait for the listener server (see the open item above).

## Security review follow-up (P8-5)

- No workspace UI changes were needed. The Account page password change still ends every session and issues a fresh one, now through the atomic password-reset store method (SEC-09); public file/directory handling behind library links is covered by the P3-4 follow-up (SEC-02/03).
