---
title: Launch settlements
label: wayfinder:grilling
mode: HITL
state: closed
blocked_by: 0019
assignee: josh
---

## Question

What remains open before implementation starts: destinations at launch, rehearsal disk space, the workspace count, the release sign-off, the launch defaults, and where the design rubric lives?

## Resolution

Decided. Each point is recorded in `docs/wayfinder/PLAN.md`.

- **Destinations at launch:** webhooks only. Gotify, ntfy, Discord, email, and in-app are deferred, each as its own adapter ticket.
- **Rehearsal disk space:** a restore is refused unless free space is at least twice the backup's size, with a typed error that states the space needed.
- **Workspace count:** 19 is the scope. The README's 21 is out of date.
- **Release sign-off:** the repo owner, with a written approval recorded with name and date.
- **Launch defaults:** 8 webhook attempts and a one-hour incident window. Both are management settings, and tests run against these defaults.
- **Design rubric:** copied now to `docs/design/rubric.md`, unchanged from the handoff.
