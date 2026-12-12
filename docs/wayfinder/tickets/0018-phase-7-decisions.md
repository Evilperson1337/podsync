---
title: Phase 7 decisions
label: wayfinder:grilling
mode: HITL
state: closed
blocked_by: 0017
assignee: josh
---

## Question

Which notification channels launch, how events and incidents work, how delivery is retried, and how retirement, restore, deletion, and startup reconciliation behave?

## Resolution

Decided. Full text in `docs/wayfinder/PLAN.md`, phase 7.

- **Webhooks only** at launch. Email waits for a later ticket.
- **Fixed event types** with feed and severity filters. No expressions.
- **At-least-once delivery:** up to 8 attempts with exponential backoff, each attempt recorded for 90 days, and a stable event ID on every event.
- **Incidents:** same feed and type within one hour is one incident. It closes on the next successful update, or when an administrator closes it.
- **Retire before delete:** retirement stops updates and keeps the feed URL serving its last state. Deletion needs a Recovery Vault backup and typed confirmation.
- **Retiring the last feed** leaves the empty-install state.
- **Retirement and runs:** queued runs are cancelled, the active run finishes, then the schedule is removed. Startup reconciles state and schedule.
- **Restore resumes without backfill,** within normal page-size limits.
