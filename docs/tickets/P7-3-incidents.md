---
id: P7-3
title: Incident grouping within one hour
phase: 7
status: open
assignee: unassigned
depends_on: P7-1
source: docs/wayfinder/PLAN.md, Phase 7, work package 7.3
---

## Goal

Stop one broken feed from flooding alerts, as decided in `0018` and `0020`.

## Acceptance criteria

- Repeated events for the same feed and type within one hour form one incident. The window is a management setting with this default.
- Five update failures for one feed within an hour produce one incident.
- A successful update closes the incident. An administrator can also close it by hand.
