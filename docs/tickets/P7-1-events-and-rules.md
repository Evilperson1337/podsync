---
id: P7-1
title: Typed event catalogue, outbox writer, and feed-filtered rules
phase: 7
status: open
assignee: unassigned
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
