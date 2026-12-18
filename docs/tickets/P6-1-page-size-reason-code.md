---
id: P6-1
title: Reason code for page-size exclusions
phase: 6
status: closed
assignee: unassigned
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 6, work package 6.1
---

## Goal

Make episodes skipped by `page_size` visible in the ledger, closing audit finding F5.

## Acceptance criteria

- A new reason code exists for page-size exclusions.
- An episode skipped by `page_size` is recorded with that reason, not only logged.

## Result

The P5-3 history work already persisted `page_size_limit` on the episode and in its decision history. This ticket gives that reason a model constant and adds a test proving the limit records the reason and execution ID while leaving the episode eligible for the next run.
