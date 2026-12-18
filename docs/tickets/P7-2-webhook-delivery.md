---
id: P7-2
title: Webhook delivery with retries and per-attempt records
phase: 7
status: closed
assignee: Codex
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

## Result

Migration 0018 adds destination references, the management-owned attempt limit (8 by default), event-time destination targets, deliveries and per-attempt records. Destinations accept only `env:NAME` or `file:PATH`; the resolved URL stays outside the management database and never appears in the API. A matching event snapshots enabled destination references in the same transaction as P7-1's event and outbox pointer. The worker turns each pointer into delivery rows and marks it done in one transaction. An edit cannot redirect an already queued event. Disabling or removing a destination stops queued deliveries.

The worker claims and records an attempt before POST. A 2xx response alone marks it delivered. Failures retry with durable exponential backoff, up to the configured cap of 1–32 attempts. A claim left open by a crash becomes `outcome_unknown` after its one-minute lease; the next attempt uses the same event ID in both JSON and `X-Podsync-Event-ID`. After the cap, the delivery is exhausted. The phase 6 outbound policy checks the URL origin and resolved IP on every send. Webhook POST refuses all redirects, so no redirect can change its method or escape the policy. A refused private address records `destination_denied`; stored errors are safe codes and never contain the URL, query or response body.

Attempts are pruned after 90 days at startup and daily, retaining the exact boundary. Signal Desk now manages destinations and the attempt limit and shows recent deliveries and their attempts. Tests cover retry and cap across restart, uncertain crash outcome, an exclusive claim under concurrency, event-time destination snapshots, private-address refusal, redirects, safe records and the retention boundary.

## Limits

Headless runs send due deliveries before exiting. A failed delivery waits for a later headless run or a normal server run after its backoff period. A destination disabled while an HTTP request is already in progress cannot cancel that request. As with any at-least-once delivery, a receiver may get the same event twice after a crash and should deduplicate by event ID.

## Follow-up for P8-1 BACK-02

- `webhook.Worker` takes an optional `restoregate.Gate`. While a restore or rehearsal holds the gate, `RunOnce` prepares nothing, claims no delivery and sends no POST; the background loop skips passes and retention pruning. Queued deliveries stay pending and resume after the gate releases, and a delivery already inside a POST when the gate activates finishes normally. The binary wires the shared gate into both the server worker and headless `RunOnce`.

## Follow-up for P8-1 NOTIF-01

Immediate deliveries may be delayed by quiet hours through a frozen `deliver_at`. Aggregate and daily digest rules coalesce events into durable batches per rule and feed and turn them into one pending delivery per enabled destination when due, carrying `delivery_policy`, `event_count` and safe per-event details while retrying with the same stable anchor event ID. Suppressed rules record history without deliveries. Critical events bypass quiet hours and all suppression policies, and the default critical fallback routes rule-less critical events to enabled destinations. Cooldown records suppress repeated notifications per rule, feed and type while event history remains complete. Webhook retry and delivery stay independent of feed processing and publication, survive restart and races, and prune attempts, stale cooldowns and closed batches at the exact 90-day boundary. Signal Desk edits the new rule fields and settings, shows conflict refusals, and lists aggregated event counts. Tests cover quiet delay, critical bypass and fallback, aggregate/digest payloads and restart-safe retries.
