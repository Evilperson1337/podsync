---
id: P7-2
title: Webhook delivery with retries and per-attempt records
phase: 7
status: open
assignee: unassigned
depends_on: P7-1, P6-3
source: docs/wayfinder/PLAN.md, Phase 7, work package 7.2
---

## Goal

Deliver alerts at least once, safely, as decided in `0018` and `0020`.

## Acceptance criteria

- Each fixed event type reaches a configured webhook, with the same event ID on every retry.
- A failing receiver is retried up to 8 times with growing gaps. The count is a management setting with this default.
- Each attempt is recorded and kept for 90 days.
- A webhook to a private address is refused on every attempt, with a typed error, using the phase 6 destination check.
- Gotify, ntfy, Discord, email, and in-app are not built in this ticket.
