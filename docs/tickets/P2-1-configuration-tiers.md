---
id: P2-1
title: Split configuration into deployment, secret, and management tiers
phase: 2
status: open
assignee: unassigned
depends_on: P1-5
source: docs/wayfinder/PLAN.md, Phase 2, work package 2.1
---

## Goal

Give each configuration field exactly one owner, as decided in `0008`.

## Acceptance criteria

- Loading separates deployment settings, secret references, and management settings, using the field list from P1-3.
- Environment overrides beat the file, and the file beats defaults.
- `tokens.*` resolves from environment variables or files. A literal TOML token loads with a warning. Existing environment token names still work.
- Each feed's Audiobookshelf `directory` must be relative and resolve under `podcast_root`. Otherwise it is rejected.
- The hook allow-list has a deployment-owned format. The UI can only select from it.
