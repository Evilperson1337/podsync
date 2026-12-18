---
id: P1-3
title: Use the parity register as the source for the field list
phase: 1
status: closed
assignee: josh
depends_on: P1-1
source: docs/wayfinder/PLAN.md, Phase 1, task 3
---

## Goal

Make the reconciled audit register the single source for which configuration fields exist.

## Acceptance criteria

- The first-pass register (`0007`) and the second-pass findings (`0010`) are referenced as the source.
- Every new key found in the checkout (admin, providers.rumble, silence, signature_rules, min_votes, environment overrides, Audiobookshelf sub-keys) is in the field list.

## Result

Closed against earlier work, not re-run:

- The first-pass register (`docs/wayfinder/tickets/0007-parity-audit-reconciliation.md`) lists the new keys as D1–D7. That covers admin, providers.rumble, silence, signature_rules, min_votes, and environment overrides.
- The second pass (`docs/wayfinder/tickets/0010-parity-second-pass.md`) resolves the Audiobookshelf sub-keys as `podcast_root` and `directory`, and checks audit findings F2–F9.
- Both are the source for the field list, as this ticket requires.
