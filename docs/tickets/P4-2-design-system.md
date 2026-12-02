---
id: P4-2
title: Design system components from the handoff list
phase: 4
status: open
assignee: unassigned
depends_on: P3-4
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.2
---

## Goal

Build the components the handoff lists, and nothing else, as light-DOM custom elements, as decided in `0012` and `0015`.

## Acceptance criteria

- A component catalogue lists every component. Anything not in the handoff list needs an entry before it is built.
- Components are light-DOM custom elements that use the handoff's CSS tokens.
- Each component has a Node unit test, run under Node's built-in runner.
