---
id: P5-3
title: Append-only execution and decision history with 90-day retention
phase: 5
status: closed
assignee: unassigned
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 5, work package 5.3
---

## Goal

Answer "why was this episode skipped last month" with durable records, as decided in `0016`.

## Acceptance criteria

- Every run and every episode decision writes an append-only record with its execution ID.
- A record survives a restart.
- A retention job removes history older than 90 days, and removes nothing newer.
- The 90-day period is a management setting with that default.

## Result

- Migration 0010 adds append-only feed execution events and episode decisions, each keyed by the execution ID. History has no feed foreign key, so it remains readable after a feed is removed.
- The scheduler's execution ID flows into the update pipeline. Direct runs create one too. Starts and outcomes are appended for every run, and explicit episode decisions are appended when made. Administrative reprocessing decisions receive their own execution ID.
- The history retention setting defaults to 90 days in the management database. Administrators can read or change it through `GET` and `PUT /api/v1/history/settings`; retention runs at startup and every day. It deletes records strictly older than the cutoff, leaving the boundary and every newer record.
- Tests reopen the database to prove durability and check the exact retention boundary. An updater integration test checks that a run and its episode decision have the same execution ID.
