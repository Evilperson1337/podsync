---
id: P4-3
title: Shared state contract for the 16 states
phase: 4
status: open
assignee: unassigned
depends_on: P4-1
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.3
---

## Goal

Render every shared state from one typed contract, so the states look and behave the same on every screen, as decided in `0015`.

## Acceptance criteria

- One typed state model covers the 16 states from the handoff's Shared States workspace.
- A central renderer draws each state. Screens do not handle states themselves.
- An expired session clears protected content.
- A draft is kept only when it is eligible and non-sensitive.
