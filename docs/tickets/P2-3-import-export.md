---
id: P2-3
title: Import TOML once, keep presence, and export canonical keys
phase: 2
status: open
assignee: unassigned
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 2, work package 2.3
---

## Goal

Move feed configuration from the file into the store without losing explicit values, as decided in `0008`.

## Acceptance criteria

- Import runs once, on first run. Explicit false, zero, and empty values are kept, with presence recorded.
- The original alias keys are kept in an import record.
- Export writes canonical keys. An unchanged feed can be exported verbatim from its import record.
- A later file edit to a feed is ignored with a warning. Re-import needs a preview and an explicit apply.
- Round trip: import, export, import again, with no change in effective settings.
- Moved from P2-2: Podsync opens the management store at startup, so its migrations run then.
- The two tests that expect file edits to reach feeds (`TestConfigReloaderAppliesFeedsAndTokens`, `TestWatchConfigFile`) are replaced, as the requirements matrix notes.
