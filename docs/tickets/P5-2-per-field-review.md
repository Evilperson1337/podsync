---
id: P5-2
title: Per-field review in the Metadata Review Studio
phase: 5
status: open
assignee: unassigned
depends_on: P5-1
source: docs/wayfinder/PLAN.md, Phase 5, work package 5.2
---

## Goal

Let a reviewer accept one field without accepting the rest, as decided in `0016`.

## Acceptance criteria

- Each of title, description, artwork, and author takes approve, reject, or pending.
- Approving a field writes an override for that field only.
- Approving the title does not approve the description.
- A pending queue shows every field waiting for a decision.
- Approving or clearing an override republishes the affected RSS and OPML so subscribers see the effective value without waiting for a sync.
