---
id: P8-3
title: Accessibility checks with axe-core and manual review
phase: 8
status: closed
assignee: josh
depends_on: P4-6
source: docs/wayfinder/PLAN.md, Phase 8, work package 8.3
---

## Goal

Meet WCAG 2.2 AA on every screen and state, as decided in `0019`.

## Acceptance criteria

- axe-core runs on every workspace and every shared state, with no violations.
- Manual checks are recorded per workspace: keyboard, screen reader, contrast, reduced motion, and zoom.

## Result

Done. Status: closed.

What was added:

- **axe-core dependency:** `@axe-core/playwright` 4.14.1 added to `package.json` and
  `package-lock.json`.
- **Automated accessibility suite:** `e2e/accessibility.spec.mjs` runs axe with tags `wcag2a`,
  `wcag2aa`, `wcag21a`, `wcag21aa` and `wcag22aa` on all 23 routes in `ROUTES` at 390, 768,
  1024 and 1440 px (92 scans) and on all 16 shared states on `/app/states` at 390 and 1440 px
  (32 scans, including inline, banner, toast, operation-center and open-dialog placements). It
  asserts zero violations, disables no rules and excludes no elements. Completeness tests assert
  that the workspace map matches `ROUTES` and the state list matches `STATES`, so a new route or
  state fails until covered. `e2e/workspaces.spec.mjs` now shares the readiness map and route
  path helpers through `e2e/support/workspaces.mjs`.
- **Review checks:** `e2e/accessibility-review.spec.mjs` runs the measurable manual-review
  checks on every route: keyboard-only tab walk (focus visible on every stop, no trap, cycle
  returns to the start), Chromium accessibility-tree inspection via CDP (landmarks, headings,
  unnamed controls, live regions), reduced-motion emulation (zero running animations, all
  durations <= 0.01ms), reflow at 640 and 320 CSS px with no horizontal overflow, and dialog
  Escape/focus-return checks on `/app/states` plus an Account leave-dialog flow.
- **App fixes found by axe:**
  - Removed the redundant `aria-label` on Library `.ps-library-cover` links in
    `services/webui/library.js`; it omitted the card's visible title and author, causing
    `label-content-name-mismatch`.
  - Added `ps-ledger-chooser` and `ps-publication-chooser` list classes and a 24 px minimum link
    height in `app.css` for the Episode Ledger and Publication Inspector feed chooser links,
    fixing WCAG 2.5.8 `target-size`.
- **Record:** `docs/release/accessibility.md` records the commands, reused P8-2 fixture, axe
  coverage, violations and fixes, per-workspace manual-check results, shared-state results,
  computed contrast ratios and the screen-reader limit.

Verification (2026-12-17, branch `p8-3-accessibility` based on `admin-ui` at `a6b5210`):

- `npm test`: 222 passed (1 real sign-in setup, 93 workspace tests, 127 accessibility tests,
  1 accessibility review test), Playwright 1.66.1 / Chromium 161.0.8219.4.
- `e2e/accessibility.spec.mjs`: 127 passed, zero WCAG 2.2 AA violations on every route width
  and shared state.
- `e2e/accessibility-review.spec.mjs`: passed for all 23 routes; no hidden focus, no focus trap,
  one main landmark, zero unnamed interactive controls, zero running animations under reduced
  motion, no reflow overflow at 320 or 640 CSS px, dialogs close on Escape and restore focus.
- Gates: `go fmt ./...` (no diff), `golangci-lint run` (0 issues), `make test` (pass),
  `node --test services/webui/` (pass), `node --test services/admin/ui/` (pass), and
  `go test -race ./e2e/... ./cmd/podsync ./services/admin/...` (pass; no Go files touched).

## Limits

- No real screen-reader binary is installed (`orca`, `speech-dispatcher` and `espeak` are
  absent). Screen-reader checks inspected the Chromium accessibility tree and axe results
  instead; live speech output and announcement timing were not verified.
- `/app/setup` is checked in its "Setup is complete" existing-installation state; listener
  variants remain the phase 6 open item, as recorded for P8-2.
- Keyboard and zoom checks are scripted Chromium measurements, not a human usability study.
