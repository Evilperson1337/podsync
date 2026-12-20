---
id: P1-5
title: Write the requirements-to-tests matrix
phase: 1
status: closed
assignee: josh
depends_on: P1-3, P1-4
source: docs/wayfinder/PLAN.md, Phase 1, task 5
---

## Goal

Make every settled decision traceable to a test, so none can be dropped silently.

## Acceptance criteria

- The matrix covers every decision in `0008`, `0009`, `0011`, `0012`, `0013`, and `0014` that affects phases 2 and 3.
- Each row links a decision in `docs/wayfinder/` to a named test, or states that the test is not yet written and which ticket will write it.

## Result

Done. The matrix is at `docs/tickets/requirements-matrix.md`. It covers 37 rows across `0008`, `0009`, `0011`, `0012`, `0013`, and `0014`. Every row names an existing test, or the ticket that will write one.

Counts: 37 rows. 17 exist, are partial, or are kept. 17 are not written. 3 are conflicts with the current code, from 2 distinct conflicts: the rate-limit rows in `0009` and `0014` describe the same limiter.

Conflicts, which the owning tickets must resolve:

1. **Config file changes still apply to feeds.** `TestConfigReloaderAppliesFeedsAndTokens` and `TestWatchConfigFile` expect this, but `0008` Q6 makes the file ignored for feeds after the seed. P2-3 replaces both.
2. **Login limiter differs from `0014`.** The current limiter allows 10 failures per 5 minutes per client address, with no per-account limit. `0014` sets 5 per account and 20 per address, each over 15 minutes, with a 15-minute account lockout. P3-1 replaces the limiter and `TestPasswordAuthLockout`. The decision stands.

These are the only conflicts found. The rows marked partial are not yet checked against the decision in detail, and P2 and P3 will check them as they are built.
