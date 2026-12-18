# Accessibility checks

Ticket P8-3 adds axe-core checks to the committed Playwright suite and records manual
keyboard, screen-reader, contrast, reduced-motion and zoom checks for every workspace and shared
state. This work is on branch `p8-3-accessibility` based on `admin-ui` at `a6b5210`.

## Commands and fixture

Setup and run from the repository root:

```sh
npm install
npx playwright install chromium
npm test
```

`@axe-core/playwright` 4.14.1 requires Node 22.12 or newer; this run used Node 26.15.0.

Focused runs:

```sh
npx playwright test e2e/accessibility.spec.mjs
npx playwright test e2e/accessibility-review.spec.mjs
PODSYNC_A11Y_REVIEW_OUT=/tmp/podsync-a11y-review.json npx playwright test e2e/accessibility-review.spec.mjs
```

The suite reuses the P8-2 deterministic fixture: `e2e/global-setup.mjs` builds the current
`cmd/podsync` binary and `e2e/fixture/main.go` into a temporary directory, imports four synthetic
feeds with explicit cron schedules, seeds the management store and episode database with invented
episode, publication, review, signal, Engine Room and Recovery Vault data, starts the real server
on loopback ports, and signs in through `/login.html` with the synthetic administrator password
(`e2e/auth.setup.mjs`). No provider is contacted and no developer configuration, database or
media directory is read.

## Automated axe-core coverage

`e2e/accessibility.spec.mjs` uses `@axe-core/playwright` 4.14.1 with tags `wcag2a`, `wcag2aa`,
`wcag21a`, `wcag21aa` and `wcag22aa`, and asserts zero violations. No rule is disabled and no
element is excluded.

- **Routes:** all 23 routes in `ROUTES` at 390, 768, 1024 and 1440 px: 92 workspace scans. Each
  route waits for its real fixture data before scanning.
- **Shared states:** all 16 states on `/app/states`, each clicked by `data-state-key`, with the
  state rendered at 390 and 1440 px: 32 scans. Inline, banner, toast, operation center and modal
  dialog placements are all exercised. The `dirty` and `destructive` dialogs are scanned while
  open, then closed with Escape.
- **Completeness:** the route map is asserted against `ROUTES` and the state key list against
  `STATES`; a new route or state fails the suite until covered.

Run on 2026-12-17 with Playwright 1.66.1, Playwright Chromium v1260 (Chrome for Testing
161.0.8219.4): `e2e/accessibility.spec.mjs` passed 127 tests (1 route completeness, 1 state
completeness, 1 states-page catalogue check, 92 route scans, 32 state scans), and the full
`npm test` run passed all 222 Playwright tests.

## Violations found and fixed

The first axe run found three real violations:

| Rule | Where | Fix |
|---|---|---|
| `label-content-name-mismatch` | Library feed cover links `.ps-library-cover` had `aria-label` set to the feed title while the link also contained the visible title and author, so the visible text was not part of the accessible name. | Removed the redundant `aria-label` in `services/webui/library.js`; the accessible name now comes from the card's contents (artwork alt text, title and author). |
| `target-size` (WCAG 2.5.8) | Feed chooser links in Episode Ledger (`/app/ledger`) and Publication Inspector (`/app/publication-inspector`) were 19 px tall and spaced less than 24 px apart. | Added `ps-ledger-chooser` and `ps-publication-chooser` list classes in `ledger.js` and `publication-inspector.js`, and styled their links in `app.css` with `display: inline-flex; align-items: center; min-height: 24px`. |

After the fixes, every route scan at all four widths and every shared-state scan at both widths
reported zero violations. The committed axe tests are the regression coverage.

## Manual checks

`e2e/accessibility-review.spec.mjs` runs the measurable review checks in Chromium against the
same fixture and asserts them on all 23 routes. The records below are measured results from that
run on 2026-12-17 unless marked not verified.

### Per-workspace results

| Workspace | Route | Keyboard | Screen reader (Chromium AX tree) | Contrast | Reduced motion | Zoom/reflow |
|---|---|---|---|---|---|---|
| Library | `/app/` | 28 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 6 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Podcast details | `/app/feeds/news%2Edaily` | 34 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 6 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Episode details | `/app/feeds/news%2Edaily/episodes/ep%201` | 19 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 8 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Add feed | `/app/feeds/new` | 17 stops, focus visible, no trap, cycles | banner/form/main/navigation; 1 h1; 6 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Feed configuration | `/app/feeds/news%2Edaily/settings` | 27 stops, focus visible, no trap, cycles | banner/form/main/navigation; 1 h1; 6 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| First-run setup | `/app/setup` | 15 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 5 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Publishing Studio (list) | `/app/publishing` | 18 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 4 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Publishing Studio (feed) | `/app/publishing/news%2Edaily` | 29 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 8 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Metadata Review (list) | `/app/metadata-review` | 20 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 6 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Episode Ledger (list) | `/app/ledger` | 18 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 5 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Media Archive | `/app/media-archive` | 17 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 7 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Publication Inspector (list) | `/app/publication-inspector` | 19 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 5 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Signal Desk | `/app/signals` | 41 stops, focus visible, no trap, cycles | banner/form/main/navigation; 1 h1; 11 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Sunset Desk | `/app/sunset` | 19 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 5 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Engine Room | `/app/engine-room` | 15 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 8 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Recovery Vault | `/app/recovery-vault` | 17 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 5 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Publication Inspector (feed RSS) | `/app/publication-inspector/news%2Edaily` | 20 stops, focus visible, no trap, cycles | banner/form/main/navigation; 1 h1; 8 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Publication Inspector (OPML) | `/app/publication-inspector/opml` | 19 stops, focus visible, no trap, cycles | banner/form/main/navigation; 1 h1; 8 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Episode Ledger (feed) | `/app/ledger/news%2Edaily` | 29 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 4 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Metadata Review (feed) | `/app/metadata-review/news%2Edaily` | 26 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 8 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Metadata Review (episode) | `/app/metadata-review/news%2Edaily/episodes/ep%201` | 22 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 7 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Account | `/app/account` | 19 stops, focus visible, no trap, cycles | banner/form/main/navigation; 1 h1; 7 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |
| Shared states | `/app/states` | 30 stops, focus visible, no trap, cycles | banner/main/navigation; 1 h1; 10 headings; 0 unnamed controls; live status | 0 color-contrast violations; text tokens >= 6.27:1 | 0 running, durations <= 0.01ms | no overflow at 640 and 320 px (body 320px at 320) |

Keyboard checks pressed Tab from the first focusable control until focus returned to the start:
every focused element had a computed visible outline or box shadow, no focus trap occurred, and the
cycle completed on every route. The skip link is the first stop. Dialog checks: on `/app/states`
the `dirty` and `destructive` dialogs started with focus on their safe action ("Keep editing" and
"Cancel"), Escape closed each and returned focus to the button that opened it. A real workspace
leave flow on Account (typing an unsaved password, then following the Library navigation link)
opened the same dialog, started focus on "Keep editing", closed on Escape, stayed on
`/app/account`, and returned focus to the Library navigation link.

Reduced-motion checks emulated `prefers-reduced-motion: reduce`, confirmed zero running
animations and that every computed `animation-duration` and `transition-duration` was 0.01ms or
less. The shared `loading` skeleton, `progress` indicator, `offlinejob` row and `success` toast
were also checked under reduced motion with the same result.

Zoom/reflow checks loaded every route at 640 CSS px (equivalent to 200% zoom on a 1280 px
window) and at 320 CSS px (the WCAG reflow width, equivalent to 400% on 1280 px). Document,
body, shell, workspace, stage and page containers had no horizontal overflow, and body width did
not exceed the viewport at either width.

### Shared-state checks

| State | Placement | axe (390 and 1440 px) | Additional check |
|---|---|---|---|
| `loading` | inline skeleton | 0 violations | reduced motion: 0 running animations |
| `empty` | inline | 0 violations | inline heading/action rendered |
| `search` | inline | 0 violations | heading and Clear filters rendered |
| `offline` | banner | 0 violations | warning banner and Retry connection rendered |
| `degraded` | banner | 0 violations | warning banner with capability text rendered |
| `auth` | inline page | 0 violations | sign-in action rendered |
| `permission` | inline page | 0 violations | no retry action rendered |
| `maintenance` | banner | 0 violations | Check status action rendered |
| `dirty` | dialog | 0 violations | Escape closed; initial focus "Keep editing"; focus returned to opener |
| `conflict` | inline | 0 violations | Compare revisions action rendered |
| `progress` | operation center | 0 violations | reduced motion: 0 running animations |
| `destructive` | dialog | 0 violations | Escape closed; initial focus "Cancel"; focus returned to opener |
| `success` | toast | 0 violations | reduced motion: 0 running animations; Dismiss button named |
| `failure` | inline error panel | 0 violations | alert role and Try again rendered |
| `combined` | inline page | 0 violations | sign-in link and Continue action rendered |
| `offlinejob` | operation + banner | 0 violations | reduced motion: 0 running animations |

### Screen-reader checks and limits

No real screen-reader binary is installed on the test machine: `orca`, `speech-dispatcher` and
`espeak` are absent. Screen-reader checks were therefore performed by inspecting the Chromium
accessibility tree with `Accessibility.getFullAXTree` over CDP, plus axe's accessible-name and
ARIA checks. Every route exposes a banner, one main landmark, at least one navigation landmark
(plus a form landmark on form pages), one h1, a heading tree, zero unnamed interactive controls,
and the shell's polite `role="status"` live region. The shared states add status/alert notices and
native modal dialogs labelled by their titles and descriptions; state announcement wording and
live-region behaviour remain covered by the Node unit tests in `services/webui`.

Not verified: audible output and announcement timing with an actual screen reader (for example
Orca/NVDA/VoiceOver) were not exercised, because no screen-reader binary is available in this
environment.

### Contrast computed checks

Axe's `color-contrast` rule passed on every route at every width and every shared state. Token
pairs were also computed with the WCAG relative-luminance formula:

| Pair | Ratio |
|---|---|
| ink `#f4e9da` on bg `#181614` / panel `#211c18` / walnut `#30241b` | 15.05 / 14.08 / 12.57 |
| muted `#b6a495` on bg / panel / walnut | 7.50 / 7.02 / 6.27 |
| accent `#e8aa73` on bg / panel / walnut | 8.96 / 8.38 / 7.48 |
| success `#a8c3a0` on bg / panel / walnut | 9.43 / 8.83 / 7.88 |
| danger `#f0a18b` on bg / panel / walnut | 8.74 / 8.18 / 7.30 |
| focus outline `#e8aa73` on bg / walnut | 8.96 / 7.48 |
| primary button text bg `#181614` on accent `#e8aa73` / danger `#f0a18b` | 8.96 / 8.74 |

The lowest measured text contrast is 6.27:1 (muted on walnut), above the 4.5:1 AA requirement.
Separator and control borders use the handoff's decorative `--line` token (`#483a30`, 1.38 to
1.65:1 against dark surfaces); they were not changed, and axe does not flag them.

## Limits and not verified

- No real screen-reader binary is installed; the record above is Chromium accessibility-tree
  inspection and axe, not live speech output.
- The fixture is an existing installation, so `/app/setup` is checked in its "Setup is complete"
  state; the first-run form keeps its P4-6f manual browser evidence.
- The suite signs in as an administrator. Listener variants remain the phase 6 listener-server
  open item, as recorded in `docs/release/browser-suite.md`.
- Keyboard and zoom checks are scripted Chromium measurements on fixture data; they do not
  replace a human usability study or real assistive-technology testing.
- No provider is contacted and no developer configuration, database or media directory is used.
