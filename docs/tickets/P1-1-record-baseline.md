---
id: P1-1
title: Record baseline revision and working-tree state
phase: 1
status: closed
assignee: josh
depends_on: none
source: docs/wayfinder/PLAN.md, Phase 1, task 1
---

## Goal

Record the exact starting point before any change, so every later result can be traced back to it.

## Acceptance criteria

- The HEAD revision of `admin-ui` is recorded with `git rev-parse HEAD`.
- The uncommitted-path count and the full list of untracked paths are recorded.
- The `config.toml.bak.*` backups in the repo root are listed and noted as untracked.
