---
id: P8-4
title: Score each workspace against the rubric
phase: 8
status: closed
assignee: josh
depends_on: P4-6
source: docs/wayfinder/PLAN.md, Phase 8, work package 8.4
---

## Goal

Score the redesign against the fixed rubric in `docs/design/rubric.md`, without adjusting the score to pass.

## Acceptance criteria

- Each workspace is scored against every rubric criterion, with screenshots and the evidence for each.
- Scores are recorded as they are. They are never raised to pass.
- Every workspace scores at least 90.

## Result

Done. Status: closed.

- **Scoring record:** `docs/release/design-score.md` scores all 23 routes in `services/webui/routes.js`
  against the fixed rubric (usability 20, visual 15, consistency 15, workflow 15, accessibility 10,
  responsive 10, backend compatibility 10, rendering 5; threshold 90). Weights and threshold are
  unchanged. Every route scores at least 90; the lowest is 92.0 for `/app/ledger` and `/app/signals`.
  Alternate views of one workspace (Publishing Studio list/feed, Metadata Review list/feed/episode,
  Episode Ledger chooser/feed, Publication Inspector list/feed/OPML) are each scored separately.
- **Screenshots and measurements:** `scripts/capture-design-score.mjs` reuses the P8-2/P8-3
  deterministic fixture (`e2e/global-setup.mjs`, `e2e/fixture/main.go`) and the real built binary,
  signs in through `/login.html`, and captures every route at 1440 and 390 px into
  `docs/release/design-score/` with `measurements.json` (layout, tokens, axe, errors, deep-link
  reload and link-colour records). The normal `npm test` suite is unchanged.
- **Findings recorded, not changed in this ticket:** `/app/ledger` (chooser) leaves one visible
  loading `ps-skeleton` after load (`visibleSkeletons: 1`) and its chooser links use default browser
  blue `rgb(158, 158, 255)`; `/app/publishing` and `/app/publishing-feed` have off-palette default
  blue links; later administrative workspaces (Signal Desk, Sunset Desk, Media Archive, Engine Room,
  Recovery Vault, Ledger, Publication Inspector) use plainer native lists/forms than their rich
  design references. Deductions are recorded per criterion, and documented intentional differences
  from P4-6/P5/P6/P7 tickets were considered rather than counted as defects.
- **Scores were not adjusted to pass:** no product behaviour was changed in P8-4 to raise a score.
- **Follow-up (2026-12-18):** commit `247bb55e4343e1ff67a6c6caa82636be5115919e` fixed the Ledger
  stuck skeleton and default-blue chooser links and the Publishing Studio off-palette links. The
  design-score capture was rerun at that revision, with 0 visible skeletons and 0 off-palette links
  on all 23 routes at both widths; the P8-4 scores above remain the original record.

## Verification

Recorded 2026-12-17 on branch `p8-4-design-scoring` based on `admin-ui` at `6cf3fad`:

- `node scripts/capture-design-score.mjs`: 23 routes × 1440/390 screenshots; 0 page errors, 0 console
  errors, 0 CSP violations and 0 failed requests; axe 0 at both widths; deep-link reload returned
  the same path for every route; 0 horizontal overflow and one visible `h1` per route.
- `npm test`: 222 passed (full Playwright suite, including P8-2 workspace and P8-3 accessibility
  suites).
- `go fmt ./...`: no diff. `golangci-lint run`: 0 issues. `make test`: passed.
- `node --test services/webui`: 514 passed. `node --test services/admin/ui`: 7 passed.
- No Go package was touched, so no package needed a separate `go test -race` run.

## Limits

- Screenshots are viewport captures at 1440×900 and 390×844 rather than full-page; lower sections
  are covered by measurements and rendered-DOM checks.
- The P8-2/P8-3 browser suites were rerun; interactive workflow browser evidence from earlier
  tickets is prior reported evidence where cited and was not all rerun here.
- No real screen-reader binary is installed; the accessibility record is axe, Chromium
  accessibility-tree inspection and scripted keyboard/focus checks, not live speech output.
- The fixture is an existing installation, so `/app/setup` is captured in its completed state; the
  first-run form keeps the P4-6f manual browser evidence. Listener variants remain the phase 6
  listener-server open item.
- No provider, S3, notification receiver or developer data was contacted or read.
- The Ledger skeleton/off-palette link findings and the Publishing link-colour findings were fixed
  in the follow-up; the P8-4 scores were not re-judged and they did not lower any route below 90.
