---
title: Phase 8 decisions
label: wayfinder:grilling
mode: HITL
state: closed
blocked_by: 0018
assignee: josh
---

## Question

What tools and gates decide that the redesign is ready to release?

## Resolution

Decided. Full text in `docs/wayfinder/PLAN.md`, phase 8.

- **Browser tests** use Playwright, with axe-core for automated accessibility checks. Both run only at the release gate. Manual checks are recorded alongside them.
- **Design score:** the handoff's rubric (usability 20, visual 15, consistency 15, workflow 15, accessibility 10, responsive 10, backend compatibility 10, rendering 5), threshold 90. A passing score does not waive a critical security or data-integrity gate. The rubric is copied to `docs/design/rubric.md`.
- **Sign-off:** a written approval from the repo owner, and an independent security review of phases 3 and 6. Nothing deploys without both.
- **Gate list:** the 29 scenarios in the handoff's acceptance test specification, each mapped to a test, a fixture, and a result.
