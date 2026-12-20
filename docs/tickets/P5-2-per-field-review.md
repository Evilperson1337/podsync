---
id: P5-2
title: Per-field review in the Metadata Review Studio
phase: 5
status: closed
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

## Decision

Review is enabled per feed. It is off by default, preserving existing automatic RSS metadata. The user confirmed this before implementation.

## Result

- Migration 0009 stores the per-feed mode and one proposed source/RSS pair and decision per episode field. An unchanged proposal keeps its decision; a changed proposal returns to pending. Approved values are written to the override layer in the same transaction as the decision. Rejected and pending fields show their current source values.
- A review-enabled sync restores title, description, artwork and author to the builder's values before writing them to Badger. It stores the matched RSS values as proposals. Other RSS fields keep their existing behavior. A feed with review off retains the previous automatic overlay behavior.
- The Metadata Review Studio shows every pending field, the source and RSS values, a feed-level mode switch, and independent approve, keep-source and pending actions. Each write carries the candidate revision; a stale revision is refused and the queue reloads.
- A decision republishes the feed XML and OPML immediately. The API reports a saved decision honestly if publication fails.
- Browser checks at 390, 768, 1024 and 1440 px found no horizontal overflow. The real browser loaded the source/RSS comparison at each width; approving a field removed it from the pending queue and announced that it was saved and published.

## Design limits

- The handoff prototype's archived RSS search, matching evidence and listener proof preview use fictional data and have no backing API. This ticket shows the matched RSS and source fields that the updater actually recorded. It does not offer candidate search or manual entry.
