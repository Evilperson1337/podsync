---
id: P7-3
title: Incident grouping within one hour
phase: 7
status: closed
assignee: Codex
depends_on: P7-1
source: docs/wayfinder/PLAN.md, Phase 7, work package 7.3
---

## Goal

Stop one broken feed from flooding alerts, as decided in `0018` and `0020`.

## Acceptance criteria

- Repeated events for the same feed and type within one hour form one incident. The window is a management setting with this default.
- Five update failures for one feed within an hour produce one incident.
- A successful update closes the incident. An administrator can also close it by hand.

## Result

Migration 0019 adds a management-owned `incident_window_seconds` setting, default 3600, plus durable incidents and event membership. `EmitSignal` records membership in the same transaction as event history, rule matches and the outbox pointer. The window is a rolling gap from the incident's previous event; an event exactly at the boundary joins, and a later one opens a new incident. Nearby events that commit out of timestamp order also join without moving the last-event time backward. An older incident can remain open until resolution or manual close. A manually closed incident is never reopened.

Actionable `update_failed`, `feed_retired`, and `storage_nearly_full` events open incidents. Informational `update_succeeded` and `feed_restored` remain in event history without opening one. A successful update closes every open `update_failed` incident for its feed, even across an older window. Other incident types need manual closure. Signal Desk lists incidents, changes the window, and closes one after a confirmation. The server requires `confirmed: true` and the normal administrator authorization.

Only the first event in an incident with a matched rule and enabled destination gets webhook targets; later repeats still enter event history and retain rule snapshots. If the first event had no target, the first later target-bearing event sends once. This prevents repeated failures from sending repeated alerts while allowing a rule added mid-incident to alert. Success events can still be delivered as resolution notifications.

Tests cover five failures in one incident with one alert target, feed/type/global isolation, the exact boundary and changed window, manual close, success closing older incidents, rollback with outbox failure, concurrent emission and restart, reversed concurrent timestamps, paging past 100 open incidents without duplicates, and API confirmation and setting validation.

## Limits

A destination disabled or removed after it was selected for an incident stops its queued delivery; later repeats do not create a replacement alert. Incidents are not automatically aged out or closed by elapsed time alone. The event list returns the newest 100 records. Incidents are paged 100 at a time, open first, so an old open incident remains reachable for manual close.

## Follow-up for P8-1 NOTIF-01

Incident one-alert behavior remains the durable deduplication baseline for repeated non-critical events: repeated events still join their incident and record matches, while a rule's cooldown and suppress policy can further skip notifications. Aggregate and digest batches include repeated incident events that arrive while their batch is still open so counts and details are not lost, but a repeat does not open a new batch after the first alert for that incident was flushed. Critical events are exempt from incident alert deduplication and from suppress, cooldown, quiet hours, aggregation and digest, so every critical event is delivered and recorded according to the critical fallback policy. Incident membership, rule matches, cooldown state, batches and outbox pointers remain atomic in the emission transaction and roll back together on failure.
