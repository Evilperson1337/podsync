# Implementation roadmap
1. Baseline: inspect checkout and existing tests; record source revision, run tests in isolated environment, map all config paths, preserve effective defaults. No production writes. Conventional Commits.
2. Define authoritative configuration and persistence boundaries, migration/rollback, stable IDs, typed API errors and authorization model. Decide management database with evidence. Add empty-install bootstrap and dynamic scheduler safely.
3. Implement secure sessions, scoped RSS/enclosure authorization and deployment provenance; preserve legacy subscriptions with explicit transition plan. Test all resource routes, not only UI.
4. Implement native frontend shell/design system, responsive components, shared state, operation tracking, catalog, playback, feed creation/configuration. Integrate API contracts rather than copying prototype data.
5. Implement editorial/audio/decision trace features, persistent history and targeted recovery. Preserve manual overrides and episode GUIDs.
6. Implement ledger/publication/storage diagnostics, recovery vault, dependency and hook management; enforce destructive operation safeguards. Use isolated fixtures and mocked providers.
7. Implement notification policies and feed retirement, including scheduler and listener/publication reconciliation.
8. Run full regression, security, migration, accessibility, responsive and recovery tests. Perform independent reviewer checks and fix findings. Obtain approval before production deployment.

Each phase: document acceptance criteria, write tests before risky changes where feasible, inspect screenshots generated from real running UI, compare to approved reference, critique and revise until 90/100 design rubric AND release gates pass. Never increase score merely to meet target. Maintain decision log, implementation status matrix and test evidence. Preserve user-approved designs; ask only consequential decisions. Do not perform destructive production actions or invoke arbitrary hooks during validation.
