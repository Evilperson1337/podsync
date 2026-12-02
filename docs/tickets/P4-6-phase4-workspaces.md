---
id: P4-6
title: Build phase 4 workspaces against the real API
phase: 4
status: open
assignee: unassigned
depends_on: P4-3, P4-4, P4-5
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build Library, Podcast details, Episode details, Onboarding, Add feed, Feed configuration, Publishing Studio, and Shared states. Migrate one workspace at a time, as decided in `0012` and `0015`.

## Acceptance criteria

- Each workspace renders from the real API, not prototype data. No iframes.
- Deep links to feed and episode IDs resolve after a reload.
- The player keeps playing across navigation.
- Each workspace is checked at 390, 768, 1024, and 1440 px, with no horizontal scroll at 390.
- Keyboard access, focus restore after dialogs, reduced motion, and announced async results are checked.
- A route the role cannot use returns 401 or 403 from the server.
- Screenshots are compared to the approved HTML, and any difference is recorded.
- The old screen is removed only after its replacement passes these checks.
