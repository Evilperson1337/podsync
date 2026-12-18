---
id: P7-1
title: Typed event catalogue, outbox writer, and feed-filtered rules
phase: 7
status: closed
assignee: Codex
depends_on: P2-2, P4-1
source: docs/wayfinder/PLAN.md, Phase 7, work package 7.1
---

## Goal

Record events reliably and let rules pick from a fixed list, as decided in `0018`.

## Acceptance criteria

- Events come from a fixed catalogue of types, such as update failed, feed retired, and storage nearly full.
- Events are written through the outbox.
- Each rule filters by feed and severity. A rule filtered to one feed does not fire for another feed.
- Rules have no expressions.

## Result

The fixed catalogue has `update_failed` (warning), `update_succeeded` (info), `feed_retired` (warning), `feed_restored` (info), and `storage_nearly_full` (critical). The last three are available for later producers. A feed-scoped type requires a feed ID; the global storage type refuses one.

Each emission commits event history, event-time rule snapshots, and an outbox pointer containing the stable event ID in one SQLite transaction. P7-2 will consume those pointers and deliver against the event-time rule snapshot. Editing or removing a rule affects later events; already queued matches remain queued. Rules allow only catalogue types, an optional feed ID, a minimum severity, and enabled state. The API rejects unknown fields and expressions. Signal Desk can create and remove rules and inspect recent events; webhook destinations and delivery status arrive in P7-2.

Scheduled and administrator-triggered feed updates both pass through `notifyingUpdater`. It emits after `Manager.Update` returns and before the scheduler's finish lock, so SQLite I/O never runs under that lock. Headless updates emit through the same helper. A signal write failure is logged and does not change the update result. A canceled update emits no outcome.

Tests cover feed isolation, global event exclusion, event-time snapshots after rule edit/deletion, stable outbox pointers, unknown-field refusal, and update outcome emission.

## Follow-up for P8-1 NOTIF-01

Migration 0023 extends the fixed-catalogue rule model with feed-specific precedence, delivery policies (`immediate`, `aggregate`, `daily_digest`, `suppress`), per-rule grouping window, per-rule/feed/type cooldown, optional reason filter, and management-owned quiet hours, critical fallback and digest hour settings. Defaults keep older rules immediate with no cooldown and no reason filter. Saving an enabled rule checks conflicts in the same transaction and returns a typed `RuleConflictError` (API `409`) naming the conflicting rule without storing anything; self-edits, disabled rules, disjoint scopes/types/reasons and feed-specific versus global scopes do not conflict. Critical events bypass suppress, cooldown, quiet hours, aggregation, digest and incident alert deduplication, and fall back to enabled destinations when no rule matches unless critical fallback is turned off. Tests cover precedence, reason filtering, validation, conflict atomicity, settings and existing defaults.
