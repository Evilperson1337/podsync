---
id: P6-3
title: Publication Inspector with snapshots, comparison, and restricted probes
phase: 6
status: open
assignee: unassigned
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 6, work package 6.3
---

## Goal

Show what listeners received and check outbound probes safely, as decided in `0017`.

## Acceptance criteria

- Each revision is kept as a snapshot for 90 days.
- Any two revisions can be compared.
- A targeted rebuild rebuilds only the chosen feed.
- Probes go only to the configured hostname and the deployment's list.
- A probe to a private, loopback, or link-local address is refused with a typed error, unless the deployment allows it.
