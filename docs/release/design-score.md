# Design score

P8-4 scores every route in `services/webui/routes.js` against the fixed rubric in
`docs/design/rubric.md`, as fixed by `docs/wayfinder/tickets/0019-phase-8-decisions.md`.
The weights and threshold are unchanged: usability 20, visual 15, consistency 15, workflow 15,
accessibility 10, responsive 10, backend compatibility 10, rendering 5; total 100; threshold 90.

Scores are recorded as measured. No weight or criterion was adjusted, and no product behaviour was
changed in this ticket to raise a score. All 23 routes score at least 90; the lowest is 92.0 for
`/app/ledger` and `/app/signals`. Findings behind the deductions are listed below and in each
workspace section. A follow-up after P8-4 fixed findings 1 and 2 and regenerated the screenshots
and `measurements.json`; the scores below remain the P8-4 record at `6cf3fad` and were not
re-judged. See [Follow-up fix](#follow-up-fix).

## Method

Each of the 23 routes is a scored workspace, including alternate views of the same workspace
(list, feed and OPML views of Publication Inspector; list, feed and episode views of Metadata Review;
chooser and feed views of Episode Ledger; list and feed views of Publishing Studio). This matches
the P8-2 and P8-3 coverage of `ROUTES`.

Scoring starts at full points for each criterion and deducts for an observed issue that affects that
criterion. Intentional differences recorded in the P4-6, P5, P6 and P7 tickets were read and are
noted per workspace so they are not mistaken for defects. Where a documented difference still leaves
a visible rough edge or a real rendering defect, the deduction is recorded with the evidence.
Half points are used where a finding is minor.

- **Usability (20):** task clarity, hierarchy, labels, controls, feedback, states, and effort to
  complete the workspace purpose.
- **Visual (15):** adherence to the approved references and visual identity (graphite/walnut/copper/
  ivory, editorial serif headings, spacing, hierarchy, artwork, and absence of unfinished visual
  artefacts).
- **Consistency (15):** shared shell, navigation, tokens, components, states, link and control
  styling, and behaviour matching the rest of the interface.
- **Workflow (15):** end-to-end behaviour, stable-ID deep links, reload, confirmations, state
  handling, the persistent player where relevant, and the real workflows the ticket owns.
- **Accessibility (10):** axe-core WCAG 2.2 AA results, keyboard cycle and focus, Chromium
  accessibility tree, contrast, reduced motion, reflow, and dialogs.
- **Responsive (10):** the P8-2 four widths (390/768/1024/1440), no horizontal overflow, no duplicate
  header, plus P8-3 zoom/reflow at 640 and 320 px and the 1440/390 screenshots.
- **Backend compatibility (10):** renders real fixture data from the built server with no provider
  call, route authorization, and the real API endpoints the workspace owns.
- **Rendering (5):** real browser rendering, zero page/console/CSP errors, stable layout, no broken
  or stuck placeholders, and loaded design tokens.

## Evidence reproduced and prior evidence

Reproduced on this branch on 2026-12-17:

- `npm test` (full Playwright suite): **222 passed** (1 real sign-in setup, 93 workspace tests
  including route completeness, 127 accessibility tests, 1 accessibility review test),
  Playwright 1.66.1, Chromium 161.0.8219.4. This reruns P8-2 (all 23 routes at 390/768/1024/1440 with
  no horizontal overflow, one h1, one shell header, no duplicate page header, no page errors) and
  P8-3 (axe zero WCAG 2.2 AA violations on 92 route scans and 32 shared-state scans, plus keyboard,
  accessibility-tree, contrast, reduced-motion, reflow and dialog review checks).
- `node scripts/capture-design-score.mjs`: built the current `cmd/podsync` binary and
  `e2e/fixture` with the reused P8-2/P8-3 deterministic fixture (`e2e/global-setup.mjs`), signed in
  through the real `/login.html` form, loaded every route in `ROUTES` at 1440 and 390 px, saved
  screenshots to `docs/release/design-score/`, and wrote `docs/release/design-score/measurements.json`.
  The script checked deep-link reload on every route, axe at both widths, console/page/CSP errors,
  failed requests, overflow/header counts, design tokens and link colours. Result on this head:
  23 routes × 2 widths, axe 0, 0 page errors, 0 console errors, 0 CSP violations, 0 failed requests,
  and every deep-link reload returned the same path. The fixture uses a temporary directory; no
  developer configuration, database or media is read and no provider is contacted.

Prior reported evidence, not all rerun in this ticket:

- Workflow browser runs recorded in P4-6a to P4-6g, P5-2/P5-6, P6-2 to P6-7 and P7-1 to P7-5, and
  their Go/Node tests. The scoring run reproduced route rendering, fixture data loading, deep-link
  reload, axe, layout, console/CSP and error-panel checks, not every interactive workflow. Where a
  criterion relies on a prior run, the row says so.
- The first-run setup form (`/app/setup` while setup is pending) keeps its P4-6f manual browser
  evidence; the fixture is an existing installation, so the captured route is the completed state.
- Listener variants remain the phase 6 listener-server open item recorded in P4-6, P8-2 and P8-3.
- No real screen-reader binary is installed. The P8-3 records use the Chromium accessibility tree,
  axe and scripted keyboard/focus checks, not audible speech output or announcement timing.

## Screenshots and measurements

Every route has a 1440 px and a 390 px screenshot in `docs/release/design-score/`, captured from
the built app and deterministic fixture, plus `measurements.json` with layout, tokens, axe, error,
deep-link reload and link-colour records. The files in the directory were last regenerated after
the follow-up fix at `247bb55e4343e1ff67a6c6caa82636be5115919e`; the scores below are the original
P8-4 record at `6cf3fad`. The script is `scripts/capture-design-score.mjs`; rerun
it with `node scripts/capture-design-score.mjs` after `npm ci` and `npx playwright install chromium`
(or set `PODSYNC_E2E_BROWSER_PATH` to a local Chromium browser as in `docs/release/browser-suite.md`).

| # | Route | Path | 1440 screenshot | 390 screenshot | Score |
|---:|---|---|---|---|---:|---:|
| 1 | Library | `/app/` | [1440](design-score/library-1440.png) | [390](design-score/library-390.png) | **99.0** |
| 2 | Podcast details | `/app/feeds/news%2Edaily` | [1440](design-score/feed-1440.png) | [390](design-score/feed-390.png) | **99.0** |
| 3 | Episode details | `/app/feeds/news%2Edaily/episodes/ep%201` | [1440](design-score/episode-1440.png) | [390](design-score/episode-390.png) | **99.0** |
| 4 | Add feed | `/app/feeds/new` | [1440](design-score/add-feed-1440.png) | [390](design-score/add-feed-390.png) | **99.0** |
| 5 | Feed configuration | `/app/feeds/news%2Edaily/settings` | [1440](design-score/feed-settings-1440.png) | [390](design-score/feed-settings-390.png) | **97.5** |
| 6 | First-run setup | `/app/setup` | [1440](design-score/setup-1440.png) | [390](design-score/setup-390.png) | **97.5** |
| 7 | Publishing Studio (list) | `/app/publishing` | [1440](design-score/publishing-1440.png) | [390](design-score/publishing-390.png) | **94.5** |
| 8 | Publishing Studio (feed) | `/app/publishing/news%2Edaily` | [1440](design-score/publishing-feed-1440.png) | [390](design-score/publishing-feed-390.png) | **97.5** |
| 9 | Metadata Review (list) | `/app/metadata-review` | [1440](design-score/metadata-review-1440.png) | [390](design-score/metadata-review-390.png) | **97.5** |
| 10 | Episode Ledger (chooser) | `/app/ledger` | [1440](design-score/ledger-1440.png) | [390](design-score/ledger-390.png) | **92.0** |
| 11 | Media Archive | `/app/media-archive` | [1440](design-score/media-archive-1440.png) | [390](design-score/media-archive-390.png) | **95.0** |
| 12 | Publication Inspector (list) | `/app/publication-inspector` | [1440](design-score/publication-inspector-1440.png) | [390](design-score/publication-inspector-390.png) | **98.5** |
| 13 | Signal Desk | `/app/signals` | [1440](design-score/signal-desk-1440.png) | [390](design-score/signal-desk-390.png) | **92.0** |
| 14 | Sunset Desk | `/app/sunset` | [1440](design-score/sunset-desk-1440.png) | [390](design-score/sunset-desk-390.png) | **96.0** |
| 15 | Engine Room | `/app/engine-room` | [1440](design-score/engine-room-1440.png) | [390](design-score/engine-room-390.png) | **95.5** |
| 16 | Recovery Vault | `/app/recovery-vault` | [1440](design-score/recovery-vault-1440.png) | [390](design-score/recovery-vault-390.png) | **96.5** |
| 17 | Publication Inspector (feed RSS) | `/app/publication-inspector/news%2Edaily` | [1440](design-score/publication-feed-1440.png) | [390](design-score/publication-feed-390.png) | **97.0** |
| 18 | Publication Inspector (OPML) | `/app/publication-inspector/opml` | [1440](design-score/publication-opml-1440.png) | [390](design-score/publication-opml-390.png) | **97.0** |
| 19 | Episode Ledger (feed) | `/app/ledger/news%2Edaily` | [1440](design-score/ledger-feed-1440.png) | [390](design-score/ledger-feed-390.png) | **98.0** |
| 20 | Metadata Review (feed) | `/app/metadata-review/news%2Edaily` | [1440](design-score/metadata-review-feed-1440.png) | [390](design-score/metadata-review-feed-390.png) | **98.5** |
| 21 | Metadata Review (episode) | `/app/metadata-review/news%2Edaily/episodes/ep%201` | [1440](design-score/metadata-review-episode-1440.png) | [390](design-score/metadata-review-episode-390.png) | **98.5** |
| 22 | Account | `/app/account` | [1440](design-score/account-1440.png) | [390](design-score/account-390.png) | **98.0** |
| 23 | Shared states | `/app/states` | [1440](design-score/states-1440.png) | [390](design-score/states-390.png) | **97.0** |

## Findings recorded by this score

These are recorded as measured in P8-4 and were not changed in that ticket, so the scores reflect
the product at `6cf3fad`. Findings 1 and 2 were fixed afterwards; see
[Follow-up fix](#follow-up-fix).

1. **`/app/ledger` chooser left its loading skeleton visible.** Both widths showed a stuck
   `ps-skeleton` below the feed chooser (`visibleSkeletons: 1` in the P8-4 `measurements.json`).
   The chooser links also rendered in the browser default blue `rgb(158, 158, 255)`. Cause in
   `services/webui/ledger.js`: the no-feed branch replaced `host` with the chooser but never
   cleared the initial `loading` state rendered into `content`. **Fixed in the follow-up.**
2. **Off-palette links on Publishing Studio views.** `/app/publishing` feed links and the
   `/app/publishing/news%2Edaily` `All 5 episodes` link rendered in default browser link blue
   `rgb(158, 158, 255)` instead of the copper palette (measured in both widths). **Fixed in the
   follow-up.**
3. **Plainer visual treatment in later administrative workspaces.** Signal Desk, Sunset Desk,
   Media Archive, Engine Room, Recovery Vault, Ledger and Publication Inspector preserve the shell,
   tokens and workflows but use simpler native lists/forms than the rich approved references.
   Deductions are recorded per criterion; documented scope limits in the owning tickets are noted
   separately and not counted as bugs.

## Follow-up fix

Commit `247bb55e4343e1ff67a6c6caa82636be5115919e` fixed findings 1 and 2:

- `services/webui/ledger.js` clears `content` before drawing the feed chooser, so the initial
  loading state is removed.
- `services/webui/app.css` gives anchors the copper accent (`a { color: var(--accent); }`) as the
  base link colour, so Ledger, Publishing Studio and any future workspace without a more specific
  link rule stay in the palette.
- `e2e/workspaces.spec.mjs` asserts at every route and width that no visible `ps-skeleton` remains
  after the workspace is ready and that every visible link uses a palette colour.
  `services/webui/ledger_test.js` asserts the chooser clears the loading skeleton.

The design-score capture was rerun at the fixed revision with `node scripts/capture-design-score.mjs`
and regenerated the screenshots and `measurements.json`. The fresh measurements record
`visibleSkeletons: 0` and an empty `offPalette` list for all 23 routes at both 1440 and 390 px, 0
axe violations, no page, console or CSP errors, and a matching deep-link reload path on every
route. The P8-4 scores above are unchanged; the deductions for findings 1 and 2 are no longer
present in the product.

## Score summary

| Route | Usability /20 | Visual /15 | Consistency /15 | Workflow /15 | Accessibility /10 | Responsive /10 | Backend /10 | Rendering /5 | Total /100 |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| `/app/` | 19.5 | 14.5 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **99.0** |
| `/app/feeds/news%2Edaily` | 19.5 | 14.5 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **99.0** |
| `/app/feeds/news%2Edaily/episodes/ep%201` | 19.5 | 14.5 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **99.0** |
| `/app/feeds/new` | 19.5 | 14.5 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **99.0** |
| `/app/feeds/news%2Edaily/settings` | 19.0 | 14.0 | 15.0 | 15.0 | 10.0 | 9.5 | 10.0 | 5.0 | **97.5** |
| `/app/setup` | 19.0 | 14.5 | 15.0 | 14.5 | 10.0 | 9.5 | 10.0 | 5.0 | **97.5** |
| `/app/publishing` | 19.5 | 12.5 | 12.5 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **94.5** |
| `/app/publishing/news%2Edaily` | 19.0 | 14.0 | 14.5 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **97.5** |
| `/app/metadata-review` | 19.0 | 13.5 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **97.5** |
| `/app/ledger` | 18.5 | 12.5 | 12.5 | 15.0 | 9.5 | 10.0 | 10.0 | 4.0 | **92.0** |
| `/app/media-archive` | 18.5 | 12.5 | 14.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **95.0** |
| `/app/publication-inspector` | 19.5 | 14.0 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **98.5** |
| `/app/signals` | 17.5 | 12.0 | 13.0 | 15.0 | 10.0 | 9.5 | 10.0 | 5.0 | **92.0** |
| `/app/sunset` | 19.0 | 13.0 | 14.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **96.0** |
| `/app/engine-room` | 18.5 | 13.0 | 14.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **95.5** |
| `/app/recovery-vault` | 18.5 | 13.5 | 14.5 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **96.5** |
| `/app/publication-inspector/news%2Edaily` | 19.5 | 13.5 | 14.5 | 15.0 | 10.0 | 9.5 | 10.0 | 5.0 | **97.0** |
| `/app/publication-inspector/opml` | 19.5 | 13.5 | 14.5 | 15.0 | 10.0 | 9.5 | 10.0 | 5.0 | **97.0** |
| `/app/ledger/news%2Edaily` | 19.0 | 14.0 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **98.0** |
| `/app/metadata-review/news%2Edaily` | 19.5 | 14.0 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **98.5** |
| `/app/metadata-review/news%2Edaily/episodes/ep%201` | 19.5 | 14.0 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **98.5** |
| `/app/account` | 19.0 | 14.0 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **98.0** |
| `/app/states` | 18.5 | 14.0 | 15.0 | 15.0 | 10.0 | 9.5 | 10.0 | 5.0 | **97.0** |

All 23 routes meet the threshold of 90/100. No route was below 90, so P8-4 can close with these
scores recorded as they are.

## Per-workspace scores and evidence

### Library (`/app/`)

**Total: 99.0 / 100.** Screenshots: [1440](design-score/library-1440.png), [390](design-score/library-390.png).
Reference and documented differences considered: `podsync-library-v3.png`; P4-6a differences 1-11.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.5 | Screenshot shows the live count, Needs attention card, search, source/category chips, sort and four feed cards; 390 layout stacks cleanly. P4-6a documents the omitted grid/list toggle and Following as not built; considered, no task blocker. -0.5 for the omitted list view and dense controls. Screenshot: `docs/release/design-score/library-1440.png` and `-390.png`; capture h1 `On the air.` at 1440 and `On the air.` at 390. |
| Visual (15) | 14.5 | Graphite/walnut shell, ivory editorial serif heading and copper accents match `podsync-library-v3.png`; card grid, separator rules and spacing are coherent. Real artwork placeholders replace illustrative covers and the header merges the design Overview (P4-6a differences 1-11), accepted as intentional. -0.5 for the large flat placeholder covers. Screenshot comparison: `docs/release/design-score/library-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 15.0 | Uses the shared shell, section navigation, `ps-artwork-card`, `ps-status-label`, `ps-filter-chips` and shared tokens; capture measured only palette link colours. Shared shell present; nav current `Library`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Search/filter/sort state is in the address, cards open Podcast details by stable ID, Update now feeds In production, and states follow the shared renderer; deep-link reload reproduced; prior P4-6a browser run (51 checks) covered actions and keyboard. Deep-link reload reproduced path `/app/` and h1 `On the air.`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 28 keyboard stops, 6 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/library` and `/api/v1/operations` render four feeds and Morning News with no provider call; artwork route returns placeholders; Admin authorization is covered by Go tests. P8-2 readiness assertion for `/app/` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Podcast details (`/app/feeds/news%2Edaily`)

**Total: 99.0 / 100.** Screenshots: [1440](design-score/feed-1440.png), [390](design-score/feed-390.png).
Reference and documented differences considered: `podsync-details-v2.png`; P4-6b differences 1-10.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.5 | Header facts, Update now, Edit settings, Open studio, episode search/Status chips/sort and Source & distribution are clear; 390 stacks the hero and table. Header facts wrap densely at 390; -0.5. Screenshot: `docs/release/design-score/feed-1440.png` and `-390.png`; capture h1 `Morning News` at 1440 and `Morning News` at 390. |
| Visual (15) | 14.5 | Editorial header, artwork placeholder, serif title and side fact panel match the structure of `podsync-details-v2.png`. `ps-episode-table` replaces the reference Latest release/Earlier episodes cards and the ring illustration/description are absent (P4-6b differences 3-8), accepted as intentional. -0.5. Screenshot comparison: `docs/release/design-score/feed-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 15.0 | Shared shell, hero, fact lists, `ps-episode-table`, `ps-status-label`, `ps-filter-chips` and state renderer; capture measured only palette link colours. Shared shell present; nav current `Library`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Update now starts and tracks an operation, episode rows open stable episode URLs, filters/paging work and not-found/search/offline states use the shared renderer; deep-link reload reproduced; prior P4-6b browser run (68 checks). Deep-link reload reproduced path `/app/feeds/news%2Edaily` and h1 `Morning News`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 34 keyboard stops, 6 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/library`, `/api/feeds/news.daily/episodes` and `/api/v1/operations` render Morning News and The morning briefing; no provider call. P8-2 readiness assertion for `/app/feeds/news%2Edaily` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Episode details (`/app/feeds/news%2Edaily/episodes/ep%201`)

**Total: 99.0 / 100.** Screenshots: [1440](design-score/episode-1440.png), [390](design-score/episode-390.png).
Reference and documented differences considered: `podsync-episode-v2.png`; P4-6c differences 1-11 and P5-6 trace/recovery.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.5 | Back link, title/meta, Play explanation, show notes, newer/older navigation, Release details and Diagnostics disclosure are easy to scan; 390 stacks. Decision trace and recovery preview were added by P5-6; -0.5 for the dense diagnostics disclosure. Screenshot: `docs/release/design-score/episode-1440.png` and `-390.png`; capture h1 `The morning briefing` at 1440 and `The morning briefing` at 390. |
| Visual (15) | 14.5 | Editorial episode header, copper accent rule and fact panel match `podsync-episode-v2.png`; the shell player replaces the reference listening desk/waveform (P4-6c difference 2) and episode thumbnails are not served (difference 9), accepted as intentional. -0.5. Screenshot comparison: `docs/release/design-score/episode-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 15.0 | Shared shell, episode hero, fact lists, `ps-status-label`, shell player and shared state renderer; capture measured only palette link colours. Shared shell present; nav current `Library`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Play hands off to the persistent shell player with the real title/feed title, source links are safe, diagnostics open on failure, Decision trace and recovery preview are admin-only, deep link `ep%201` reload reproduced; prior P4-6c/P5-6 browser runs. Deep-link reload reproduced path `/app/feeds/news%2Edaily/episodes/ep%201` and h1 `The morning briefing`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 19 keyboard stops, 8 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/feeds/news.daily/episodes/ep%201` renders The morning briefing, show notes and media metadata; no provider call. P8-2 readiness assertion for `/app/feeds/news%2Edaily/episodes/ep%201` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Add feed (`/app/feeds/new`)

**Total: 99.0 / 100.** Screenshots: [1440](design-score/add-feed-1440.png), [390](design-score/add-feed-390.png).
Reference and documented differences considered: `podsync-add-feed-v2.png` family; P4-6d differences 1-12.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.5 | Five ordered steps (Source, Metadata, Settings, Review, Processing), live publication preview, field help and Back/Continue are clear; 390 turns the step list horizontal and form into one column. Single path replaces Quick/Advanced setup (P4-6d difference 3), accepted; -0.5 for missing quick/advanced shortcut. Screenshot: `docs/release/design-score/add-feed-1440.png` and `-390.png`; capture h1 `Create a podcast` at 1440 and `Create a podcast` at 390. |
| Visual (15) | 14.5 | Three-column step/form/preview layout and serif heading follow `podsync-add-feed-v2.png`; placeholder initial artwork replaces discovery artwork and Back/Continue sit under the form (P4-6d differences 8-10), accepted as intentional. -0.5 for sparse preview art. Screenshot comparison: `docs/release/design-score/add-feed-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 15.0 | Shared shell, `ps-steps`, feed fields, revision form and shared state renderer; palette link colours only in capture. Shared shell present; nav current `Add feed`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Step is in the URL, source check, review validation, save/conflict/draft/leave guards and first-update operation are wired; deep-link reload reproduced; prior P4-6d browser run (49 checks). Deep-link reload reproduced path `/app/feeds/new` and h1 `Create a podcast`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 17 keyboard stops, 6 headings; keyboard cycle visible focus/no trap; banner, main, navigation and form landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/schema`, `/api/feed-url` and config APIs feed the form; readiness text Find your source loaded; no provider call. P8-2 readiness assertion for `/app/feeds/new` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Feed configuration (`/app/feeds/news%2Edaily/settings`)

**Total: 97.5 / 100.** Screenshots: [1440](design-score/feed-settings-1440.png), [390](design-score/feed-settings-390.png).
Reference and documented differences considered: `podsync-feed-config-v3.png` family; P4-6e differences 1-14.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.0 | Seven sections, effective configuration panel, field help, Check/Save changes and dangerous-change confirmations are present; 390 uses horizontal tabs and one-column fields. Dense long form; -1. Screenshot: `docs/release/design-score/feed-settings-1440.png` and `-390.png`; capture h1 `Morning News` at 1440 and `Morning News` at 390. |
| Visual (15) | 14.0 | Editorial header, vertical section rail, form and effective configuration panel follow `podsync-feed-config-v3.png`. The weekly schedule workshop, Inherit/Override buttons and revision history are not built (P4-6e differences 3 and 6), accepted as intentional; -1 for the plainer form rhythm. Screenshot comparison: `docs/release/design-score/feed-settings-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 15.0 | Shared shell, `ps-tabs`, feed fields, revision form, state renderer and tokens; palette link colours only. Shared shell present; nav current `Library`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Deep link reload with encoded ID and section query, environment read-only, masked secrets, Check validation, 422/409 comparison/rebase, dangerous-change dialogs and draft leave flow were verified in prior P4-6e browser run (35 checks); reload reproduced. Deep-link reload reproduced path `/app/feeds/news%2Edaily/settings` and h1 `Morning News`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 27 keyboard stops, 6 headings; keyboard cycle visible focus/no trap; banner, main, navigation and form landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 9.5 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. At 390 the section tabs scroll horizontally and later tabs are off-screen in the screenshot. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/config`, `/api/schema` and `/api/feeds/news.daily/signatures` load Morning News options; no provider call. P8-2 readiness assertion for `/app/feeds/news%2Edaily/settings` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### First-run setup (`/app/setup`)

**Total: 97.5 / 100.** Screenshots: [1440](design-score/setup-1440.png), [390](design-score/setup-390.png).
Reference and documented differences considered: `podsync-onboarding-v3.png` family; P4-6f differences, fixture is completed state.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.0 | Completed-state screen has a clear Setup is complete message and Go to the Library action; the fixture is an existing installation, so the first-run form is prior P4-6f evidence rather than reproduced here. -1 for limited default state. Screenshot: `docs/release/design-score/setup-1440.png` and `-390.png`; capture h1 `Set up your studio.` at 1440 and `Set up your studio.` at 390. |
| Visual (15) | 14.5 | Shell, serif heading and shared empty-state card are clean and consistent; the reference onboarding hero/rings and horizontal progress bars are intentionally replaced by the shell steps layout (P4-6f differences). Empty state is sparse; -0.5. Screenshot comparison: `docs/release/design-score/setup-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 15.0 | Shared shell, empty state and tokens; route is intentionally outside navigation after completion (only shown while pending), which leaves the narrow select blank. Shared shell present; nav current `none (route not in navigation)`; link colours measured: rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 14.5 | Setup complete state renders and deep link reloads; first-run Defaults/Secure/Review/Done flow was verified in prior P4-6f manual browser evidence (30 first-run checks, identical config outcome); not rerun here. -0.5 for fixture-state coverage. Deep-link reload reproduced path `/app/setup` and h1 `Set up your studio.`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 15 keyboard stops, 5 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 9.5 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. At 390 the Sections select is blank because the completed setup route is not in the navigation (only shown while pending). |
| Backend compatibility (10) | 10.0 | Real fixture `/api/me` reports setup complete; first-run setup endpoints were exercised in prior P4-6f evidence; no provider call. P8-2 readiness assertion for `/app/setup` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Publishing Studio (list) (`/app/publishing`)

**Total: 94.5 / 100.** Screenshots: [1440](design-score/publishing-1440.png), [390](design-score/publishing-390.png).
Reference and documented differences considered: `podsync-publishing-v3` family; P4-6g rack-as-own-page differences.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.5 | Each feed row shows its name, status label and failure message, and links to its studio; 390 keeps names and statuses readable. Plain list offers no schedule or episode context; -0.5. Screenshot: `docs/release/design-score/publishing-1440.png` and `-390.png`; capture h1 `Publishing Studio` at 1440 and `Publishing Studio` at 390. |
| Visual (15) | 12.5 | Shell, serif heading and status labels match the design system, but feed links render in the browser default blue `rgb(158, 158, 255)` instead of the copper palette, measured in both widths; the rack is intentionally its own simple page (P4-6g), but the default link colour and bare list leave a visual gap. -2.5. Screenshot comparison: `docs/release/design-score/publishing-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 12.5 | Default UA blue link colour is off-palette and unlike the copper links in Publication Inspector/Review and ink card links in Library; measured in both widths. -2.5. Shared shell present; nav current `Publishing Studio`; link colours measured: rgb(158, 158, 255), rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Choosing a feed opens its studio by stable ID; list renders from real library/operations data and deep-link reload works; prior P4-6g browser run (37 checks). Deep-link reload reproduced path `/app/publishing` and h1 `Publishing Studio`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 18 keyboard stops, 4 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/library` and `/api/v1/operations` render four feeds with Succeeded/New/Failed status and redacted failure text; no provider call. P8-2 readiness assertion for `/app/publishing` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Publishing Studio (feed) (`/app/publishing/news%2Edaily`)

**Total: 97.5 / 100.** Screenshots: [1440](design-score/publishing-feed-1440.png), [390](design-score/publishing-feed-390.png).
Reference and documented differences considered: `podsync-publishing-v3-workspace.png`; P4-6g differences.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.0 | Header identity, Update now, Preview reprocess, RSS link, publication status, Work on this feed panel, In production and recent episodes give a clear manager view; 390 stacks hero and panels. -1 for busy action cluster and long fact list. Screenshot: `docs/release/design-score/publishing-feed-1440.png` and `-390.png`; capture h1 `Morning News` at 1440 and `Morning News` at 390. |
| Visual (15) | 14.0 | Editorial hero, rule, side panel and status labels follow `podsync-publishing-v3-workspace.png`; the reference signal-path stages and inspector settings are intentionally replaced by real operation state and links (P4-6g differences), accepted. -1 for simpler visual density. Screenshot comparison: `docs/release/design-score/publishing-feed-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 14.5 | Shared shell, hero, side panel, `ps-episode-table`, `ps-status-label` and state renderer; one below-fold link All 5 episodes renders in default blue `rgb(158, 158, 255)` (measured), -0.5. Shared shell present; nav current `Publishing Studio`; link colours measured: rgb(158, 158, 255), rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Update now, reprocess preview, RSS link, configuration/episodes/processing links and recent episode play are wired; deep-link reload reproduced; prior P4-6g browser run (37 checks). Deep-link reload reproduced path `/app/publishing/news%2Edaily` and h1 `Morning News`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 29 keyboard stops, 8 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/library`, `/api/feeds/news.daily/episodes` and `/api/v1/operations` render Morning News and The morning briefing; no provider call. P8-2 readiness assertion for `/app/publishing/news%2Edaily` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Metadata Review (list) (`/app/metadata-review`)

**Total: 97.5 / 100.** Screenshots: [1440](design-score/metadata-review-1440.png), [390](design-score/metadata-review-390.png).
Reference and documented differences considered: `podsync-metadata-v4.png`; P5-2 Design limits.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.0 | Pending queue and feed chooser are readable, with the off-review explanation; 390 stacks queue above chooser. Choosing a feed requires a second click and the chooser is sparse; -1. Screenshot: `docs/release/design-score/metadata-review-1440.png` and `-390.png`; capture h1 `Metadata Review Studio` at 1440 and `Metadata Review Studio` at 390. |
| Visual (15) | 13.5 | Editorial header, panel and copper links match the token palette, but the page is much sparser than `podsync-metadata-v4.png`: candidate search, matching evidence and listener proof preview are not built because the archived data has no backing API (P5-2 Design limits), accepted; -1.5 for reduced hierarchy. Screenshot comparison: `docs/release/design-score/metadata-review-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 15.0 | Shared shell, panel, links and state renderer; capture measured only palette link colours and shared tokens. Shared shell present; nav current `Metadata Review`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Pending-field links and feed chooser use encoded IDs; review mode toggle and field decisions are covered by P5-1/P5-2 tests and prior browser run; deep-link reload reproduced. Deep-link reload reproduced path `/app/metadata-review` and h1 `Metadata Review Studio`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 20 keyboard stops, 6 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture review queue renders two pending fields for Morning News from the management API; no provider call. P8-2 readiness assertion for `/app/metadata-review` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Episode Ledger (chooser) (`/app/ledger`)

**Total: 92.0 / 100.** Screenshots: [1440](design-score/ledger-1440.png), [390](design-score/ledger-390.png).
Reference and documented differences considered: `podsync-ledger-v3.png`; P6-2 limits.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 18.5 | Chooser lists all four feeds and links to each ledger, but a loading skeleton remains visible below it and the chooser uses default bullet styling; -1.5. Screenshot: `docs/release/design-score/ledger-1440.png` and `-390.png`; capture h1 `Episode Ledger` at 1440 and `Episode Ledger` at 390. |
| Visual (15) | 12.5 | Shell and serif heading are consistent, but the stuck skeleton bars and default blue chooser links `rgb(158, 158, 255)` (measured both widths) make the default view look unfinished; -2.5. Screenshot comparison: `docs/release/design-score/ledger-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 12.5 | The shared loading state is not cleared after the chooser renders (content host keeps `loading`), and link colour falls outside the palette; both contradict shared patterns. -2.5. Shared shell present; nav current `Episode Ledger`; link colours measured: rgb(158, 158, 255), rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Chooser links reach feed ledgers by encoded ID; feed selection, filters and actions are covered by prior P6-2 browser checks; deep-link reload reproduced. Deep-link reload reproduced path `/app/ledger` and h1 `Episode Ledger`; P8-2 layout checks reproduced. |
| Accessibility (10) | 9.5 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 18 keyboard stops, 5 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. One visible `ps-skeleton` with `aria-busy="true"` remains in the accessibility tree after the chooser has loaded (capture: `visibleSkeletons: 1`), so a screen reader hears a stale loading placeholder beside the chooser; -0.5. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/library` renders the four-feed chooser; ledger actions and revisions are covered by prior P6-2 Go/JS tests; no provider call. P8-2 readiness assertion for `/app/ledger` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 4.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. Renderer finding: 1 visible `ps-skeleton` remains after load at both 1440 and 390 (capture `visibleSkeletons: 1`), a stuck loading placeholder; -1. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Media Archive (`/app/media-archive`)

**Total: 95.0 / 100.** Screenshots: [1440](design-score/media-archive-1440.png), [390](design-score/media-archive-390.png).
Reference and documented differences considered: `podsync-storage-v3.png`; P6-4/P6-7 limits.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 18.5 | Scan checksums, search, empty inventory explanation, cleanup preview and offline migration instructions are present and readable. Search appears before any inventory exists and the migration command block is text-heavy; -1.5. Screenshot: `docs/release/design-score/media-archive-1440.png` and `-390.png`; capture h1 `Media Archive` at 1440 and `Media Archive` at 390. |
| Visual (15) | 12.5 | Tokens, serif heading and primary button are consistent, but the page is a plain stack of sections without the inventory/overview surfaces of `podsync-storage-v3.png`; initial empty state dominates; -2.5. Screenshot comparison: `docs/release/design-score/media-archive-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 14.0 | Shared shell, buttons, empty state and tokens; raw section layout is plainer than other workspaces; -1. Shared shell present; nav current `Media Archive`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Checksum scan, cleanup dry-run with typed confirmation and migration guidance are wired to real endpoints; deep-link reload reproduced; prior P6-4/P6-7 browser and Go tests cover scan/cleanup actions. Deep-link reload reproduced path `/app/media-archive` and h1 `Media Archive`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 17 keyboard stops, 7 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/library` and `/api/v1/media-archive` render the cleanup selector and honest No completed inventory state; scan/cleanup routes are covered by prior Go tests; no provider call. P8-2 readiness assertion for `/app/media-archive` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Publication Inspector (list) (`/app/publication-inspector`)

**Total: 98.5 / 100.** Screenshots: [1440](design-score/publication-inspector-1440.png), [390](design-score/publication-inspector-390.png).
Reference and documented differences considered: `podsync-publication-v3.png`; P6-3 limits.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.5 | Publication chooser and Global OPML link are clear, with a one-line explanation of retained bytes; 390 stacks cleanly. Plain chooser is sparse; -0.5. Screenshot: `docs/release/design-score/publication-inspector-1440.png` and `-390.png`; capture h1 `Publication Inspector` at 1440 and `Publication Inspector` at 390. |
| Visual (15) | 14.0 | Copper links, serif heading and spacing follow the palette and design system; much simpler than the rich `podsync-publication-v3.png` inventory view (P6-3 limits focus on retained revisions); -1. Screenshot comparison: `docs/release/design-score/publication-inspector-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 15.0 | Shared shell, tokens, links and state renderer; capture measured only palette link colours. Shared shell present; nav current `Publication Inspector`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Chooser links reach per-feed RSS and OPML views by stable IDs; deep-link reload reproduced; prior P6-3 browser checks cover comparison/rebuild/probe. Deep-link reload reproduced path `/app/publication-inspector` and h1 `Publication Inspector`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 19 keyboard stops, 5 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/library` renders the four-feed chooser and Global OPML link; no provider call. P8-2 readiness assertion for `/app/publication-inspector` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Signal Desk (`/app/signals`)

**Total: 92.0 / 100.** Screenshots: [1440](design-score/signal-desk-1440.png), [390](design-score/signal-desk-390.png).
Reference and documented differences considered: `podsync-notifications-v3.png`; P7-1/P7-2/P7-3 scope and limits.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 17.5 | Rule creation/editing, rule removal, incident window and close, webhook destinations, delivery attempts and recent events are all reachable. The raw inline fieldset/checkbox row and unstyled bullet lists make scanning and editing harder, and Minimum severity wraps awkwardly at 390; -2.5. Screenshot: `docs/release/design-score/signal-desk-1440.png` and `-390.png`; capture h1 `Signal Desk` at 1440 and `Signal Desk` at 390. |
| Visual (15) | 12.0 | Warm palette, serif heading and buttons are present, but default list bullets and an unaligned raw form break the editorial hierarchy and fall far short of `podsync-notifications-v3.png`; -3. Screenshot comparison: `docs/release/design-score/signal-desk-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 13.0 | Shell/tokens/buttons are shared, but the raw form and bullet lists do not use the custom list/grid treatments used by other workspaces; -2. Shared shell present; nav current `Signal Desk`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Fixed catalogue rules, incident grouping/close, webhook destination CRUD, delivery attempts and event history all use real APIs; deep-link reload reproduced; covered by P7-1/P7-2/P7-3 tests. Deep-link reload reproduced path `/app/signals` and h1 `Signal Desk`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 41 keyboard stops, 11 headings; keyboard cycle visible focus/no trap; banner, main, navigation and form landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 9.5 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. At 390 the New rule form wraps tightly, with Minimum severity split across lines. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/signals`, `/api/v1/webhooks` and `/api/v1/library` render Feed update failures, rules and incidents; no provider call. P8-2 readiness assertion for `/app/signals` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Sunset Desk (`/app/sunset`)

**Total: 96.0 / 100.** Screenshots: [1440](design-score/sunset-desk-1440.png), [390](design-score/sunset-desk-390.png).
Reference and documented differences considered: `podsync-retirement-v3.png`; P7-4/P7-5 scope and limits.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.0 | Explanatory lead and one row per feed with Retire/Restore/Plan deletion actions are clear; 390 wraps buttons cleanly. Plain list gives no lifecycle summary; -1. Screenshot: `docs/release/design-score/sunset-desk-1440.png` and `-390.png`; capture h1 `Sunset Desk` at 1440 and `Sunset Desk` at 390. |
| Visual (15) | 13.0 | Tokens, serif heading and buttons are consistent, but the bullet-like feed list is much simpler than the rich `podsync-retirement-v3.png` lifecycle workspace; -2. Screenshot comparison: `docs/release/design-score/sunset-desk-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 14.0 | Shared shell, buttons, confirmation dialog and tokens; list treatment is minimal; -1. Shared shell present; nav current `Sunset Desk`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Retire/restore confirmation, deletion dry-run plan and typed feed-ID confirmation are wired, `?delete=retired-show` deep link reload reproduced; prior P7-4/P7-5 browser and Go tests. Deep-link reload reproduced path `/app/sunset` and h1 `Sunset Desk`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 19 keyboard stops, 5 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/retirement` renders news.daily, quiet, retired-show and talk with retirement state; no provider call. P8-2 readiness assertion for `/app/sunset` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Engine Room (`/app/engine-room`)

**Total: 95.5 / 100.** Screenshots: [1440](design-score/engine-room-1440.png), [390](design-score/engine-room-390.png).
Reference and documented differences considered: `podsync-engine-v3.png`; P6-6 scope and Not built.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 18.5 | Version states, self-update status, recent changes and allowed hooks are legible, with Pin/Roll back actions; dense plain rows; -1.5. Screenshot: `docs/release/design-score/engine-room-1440.png` and `-390.png`; capture h1 `Engine Room` at 1440 and `Engine Room` at 390. |
| Visual (15) | 13.0 | Custom grid rows, serif heading and tokens are cohesive, but tabs/inspector/metrics from `podsync-engine-v3.png` are absent by scope (P6-6); -2. Screenshot comparison: `docs/release/design-score/engine-room-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 14.0 | Shell, custom lists, buttons and tokens follow the design system; fewer shared components than top-level workspaces; -1. Shared shell present; nav current `Engine Room`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Pin/rollback/unpin confirmations, version history and hook allow-list state are wired; deep-link reload reproduced; prior P6-6 tests/binary run. Deep-link reload reproduced path `/app/engine-room` and h1 `Engine Room`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 15 keyboard stops, 8 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/engine` renders version 2026.06.01, deployment binary and history; no provider call. P8-2 readiness assertion for `/app/engine-room` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Recovery Vault (`/app/recovery-vault`)

**Total: 96.5 / 100.** Screenshots: [1440](design-score/recovery-vault-1440.png), [390](design-score/recovery-vault-390.png).
Reference and documented differences considered: `podsync-backup-v3.png`; P6-5/P6-7 limits.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 18.5 | Backup list, Create backup, Rehearse and Plan restore with rehearsal status are clear; long backup filename and plain row action layout; -1.5. Screenshot: `docs/release/design-score/recovery-vault-1440.png` and `-390.png`; capture h1 `Recovery Vault` at 1440 and `Recovery Vault` at 390. |
| Visual (15) | 13.5 | Custom grid rows, serif heading and tokens are cohesive; much simpler than the coverage/inspector layout of `podsync-backup-v3.png`; -1.5. Screenshot comparison: `docs/release/design-score/recovery-vault-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 14.5 | Shell, custom vault list, buttons, typed confirmation and tokens match the design system; -0.5 for sparse section treatment. Shared shell present; nav current `Recovery Vault`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Backup creation, rehearsal, restore plan with typed phrase and operation tracking are wired; deep-link reload reproduced; prior P6-5/P6-7 browser/Go checks. Deep-link reload reproduced path `/app/recovery-vault` and h1 `Recovery Vault`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 17 keyboard stops, 5 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/recovery` renders the backup with Rehearsal passed 2026-12-18; no provider call. P8-2 readiness assertion for `/app/recovery-vault` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Publication Inspector (feed RSS) (`/app/publication-inspector/news%2Edaily`)

**Total: 97.0 / 100.** Screenshots: [1440](design-score/publication-feed-1440.png), [390](design-score/publication-feed-390.png).
Reference and documented differences considered: `podsync-publication-v3.png`; P6-3 limits.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.5 | Revision selects, byte comparison, full XML disclosure, Rebuild and Probe URL tools are clear; at 390 the revision select labels clip visually; -0.5. Screenshot: `docs/release/design-score/publication-feed-1440.png` and `-390.png`; capture h1 `Publication Inspector · Morning News` at 1440 and `Publication Inspector · Morning News` at 390. |
| Visual (15) | 13.5 | Serif heading, copper links and pre blocks are consistent; simpler than publication-v3 inventory/ordering, and revision select labels truncate at 390; -1.5. Screenshot comparison: `docs/release/design-score/publication-feed-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 14.5 | Shared shell, tokens, links and state renderer; raw pre blocks use token colours; -0.5 for visual truncation of native selects at 390. Shared shell present; nav current `Publication Inspector`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Revision comparison updates URL query (`?before=2&after=3` after reload), full revision XML and checksum are inert text, rebuild confirmation and probe tools are wired; prior P6-3 browser run; reload reproduced. Deep-link reload reproduced path `/app/publication-inspector/news%2Edaily` and h1 `Publication Inspector · Morning News`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 20 keyboard stops, 8 headings; keyboard cycle visible focus/no trap; banner, main, navigation and form landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 9.5 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. At 390 the long revision labels in the two selects are visually clipped in the screenshot. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/publications` renders revisions #2/#3 with real XML bytes and feed RSS URL; no provider call. P8-2 readiness assertion for `/app/publication-inspector/news%2Edaily` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Publication Inspector (OPML) (`/app/publication-inspector/opml`)

**Total: 97.0 / 100.** Screenshots: [1440](design-score/publication-opml-1440.png), [390](design-score/publication-opml-390.png).
Reference and documented differences considered: `podsync-publication-v3.png`; P6-3 limits.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.5 | Same revision comparison and probe tools as RSS, with OPML revisions and no RSS rebuild; clear; 390 revision select labels clip; -0.5. Screenshot: `docs/release/design-score/publication-opml-1440.png` and `-390.png`; capture h1 `Publication Inspector · OPML` at 1440 and `Publication Inspector · OPML` at 390. |
| Visual (15) | 13.5 | Consistent editorial shell and pre blocks; simpler than reference; revision select labels truncate at 390; -1.5. Screenshot comparison: `docs/release/design-score/publication-opml-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 14.5 | Shared shell, tokens, links and state renderer; truncation at 390; -0.5. Shared shell present; nav current `Publication Inspector`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | OPML revision comparison updates URL query (`?before=4&after=5` after reload), full XML/checksum disclosure and probe form; prior P6-3 browser run; reload reproduced. Deep-link reload reproduced path `/app/publication-inspector/opml` and h1 `Publication Inspector · OPML`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 19 keyboard stops, 8 headings; keyboard cycle visible focus/no trap; banner, main, navigation and form landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 9.5 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. At 390 the long revision labels in the two selects are visually clipped in the screenshot. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/publications?kind=opml` renders revisions #4/#5 with real OPML bytes and OPML probe URL; no provider call. P8-2 readiness assertion for `/app/publication-inspector/opml` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Episode Ledger (feed) (`/app/ledger/news%2Edaily`)

**Total: 98.0 / 100.** Screenshots: [1440](design-score/ledger-feed-1440.png), [390](design-score/ledger-feed-390.png).
Reference and documented differences considered: `podsync-ledger-v3.png`; P6-2 limits.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.0 | Filters (search, lifecycle, ledger choice), episode rows with lifecycle, protection/publication status and actions are clear; 390 stacks rows. Dense action row; -1. Screenshot: `docs/release/design-score/ledger-feed-1440.png` and `-390.png`; capture h1 `Episode Ledger · Morning News` at 1440 and `Episode Ledger · Morning News` at 390. |
| Visual (15) | 14.0 | Custom ledger rows, status labels, buttons and copper links follow the design system; simpler than `podsync-ledger-v3.png` inspector/bulk treatment (P6-2 limits), accepted; -1. Screenshot comparison: `docs/release/design-score/ledger-feed-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 15.0 | Shared shell, tokens, status labels, buttons and list rows; capture measured only palette link colours. Shared shell present; nav current `Episode Ledger`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Filters keep URL state, confirmation asks before protect/unpublish/undo, stale revisions reload; deep-link reload reproduced; prior P6-2 browser checks. Deep-link reload reproduced path `/app/ledger/news%2Edaily` and h1 `Episode Ledger · Morning News`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 29 keyboard stops, 4 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/v1/feeds/news.daily/ledger` renders five episodes with statuses, reasons and protection state; no provider call. P8-2 readiness assertion for `/app/ledger/news%2Edaily` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Metadata Review (feed) (`/app/metadata-review/news%2Edaily`)

**Total: 98.5 / 100.** Screenshots: [1440](design-score/metadata-review-feed-1440.png), [390](design-score/metadata-review-feed-390.png).
Reference and documented differences considered: `podsync-metadata-v4.png`; P5-2 Design limits.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.5 | Field cards show source vs matched RSS values with independent Approve RSS/Keep source/Return to pending actions and review mode toggle; clear; -0.5 for instructional text that points to another screen. Screenshot: `docs/release/design-score/metadata-review-feed-1440.png` and `-390.png`; capture h1 `Metadata Review Studio` at 1440 and `Metadata Review Studio` at 390. |
| Visual (15) | 14.0 | Comparison panels, serif headings and copper links are clean and consistent; simpler than metadata-v4 proof/listener preview (P5-2 Design limits); -1. Screenshot comparison: `docs/release/design-score/metadata-review-feed-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 15.0 | Shared shell, review panel, buttons, links and state renderer; capture measured only palette link colours. Shared shell present; nav current `Metadata Review`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Independent field decisions with refresh, review toggle and queue links; deep-link reload reproduced; prior P5-2/P5-1/P5-3 tests. Deep-link reload reproduced path `/app/metadata-review/news%2Edaily` and h1 `Metadata Review Studio`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 26 keyboard stops, 8 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture renders source The morning briefing and matched RSS Morning Briefing (RSS) from the management API; no provider call. P8-2 readiness assertion for `/app/metadata-review/news%2Edaily` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Metadata Review (episode) (`/app/metadata-review/news%2Edaily/episodes/ep%201`)

**Total: 98.5 / 100.** Screenshots: [1440](design-score/metadata-review-episode-1440.png), [390](design-score/metadata-review-episode-390.png).
Reference and documented differences considered: `podsync-metadata-v4.png`; P5-2 Design limits.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.5 | Single-episode field review shows the pending title comparison and decisions; clear layout at 1440 and 390; -0.5 for sparse episode context. Screenshot: `docs/release/design-score/metadata-review-episode-1440.png` and `-390.png`; capture h1 `Metadata Review Studio` at 1440 and `Metadata Review Studio` at 390. |
| Visual (15) | 14.0 | Same clean review panel and palette as feed view; simpler than rich metadata reference; -1. Screenshot comparison: `docs/release/design-score/metadata-review-episode-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 15.0 | Shared shell, review panel, buttons and tokens; palette link colours only. Shared shell present; nav current `Metadata Review`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Episode-level review links and decisions work from the management API; deep-link reload reproduced; prior P5-2 tests. Deep-link reload reproduced path `/app/metadata-review/news%2Edaily/episodes/ep%201` and h1 `Metadata Review Studio`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 22 keyboard stops, 7 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture episode review renders source and matched RSS values for ep 1; no provider call. P8-2 readiness assertion for `/app/metadata-review/news%2Edaily/episodes/ep%201` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Account (`/app/account`)

**Total: 98.0 / 100.** Screenshots: [1440](design-score/account-1440.png), [390](design-score/account-390.png).
Reference and documented differences considered: `podsync-onboarding-v3-account.png`; P4-6f differences and Not built.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 19.0 | Signed-in facts, session times, Sign out and password form are clear; password change requires current password. Admin layout replaces the listener reference (P4-6f differences); -1. Screenshot: `docs/release/design-score/account-1440.png` and `-390.png`; capture h1 `Your account.` at 1440 and `Your account.` at 390. |
| Visual (15) | 14.0 | Editorial serif heading, fact list and fields are clean; listener sidebar/rings/tabs from `podsync-onboarding-v3-account.png` are intentionally not built; -1. Screenshot comparison: `docs/release/design-score/account-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 15.0 | Shared shell, fact list, fields and buttons; palette link colours only. Shared shell present; nav current `Account`; link colours measured: rgb(232, 170, 115), rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | Session facts, sign out and password change are wired; deep-link reload reproduced; prior P4-6f browser run (37 account checks, 2 sign-out checks) and Go tests. Deep-link reload reproduced path `/app/account` and h1 `Your account.`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 19 keyboard stops, 7 headings; keyboard cycle visible focus/no trap; banner, main, navigation and form landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 10.0 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. |
| Backend compatibility (10) | 10.0 | Real fixture `/api/me` and `/api/v1/session` render Signed in, admin, method and session times; no provider call. P8-2 readiness assertion for `/app/account` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

### Shared states (`/app/states`)

**Total: 97.0 / 100.** Screenshots: [1440](design-score/states-1440.png), [390](design-score/states-390.png).
Reference and documented differences considered: `podsync-states-v4.png`; P4-3 contract and limits.

| Criterion | Points | Evidence |
|---|---:|---|
| Usability (20) | 18.5 | Catalogue lists all 16 states by group with the contract beside the preview, but the default view shows no example until a state is chosen; -1.5. Screenshot: `docs/release/design-score/states-1440.png` and `-390.png`; capture h1 `Shared states` at 1440 and `Shared states` at 390. |
| Visual (15) | 14.0 | Clean button catalogue and serif heading follow the shell; much sparser than the default example in `podsync-states-v4.png`; -1. Screenshot comparison: `docs/release/design-score/states-1440.png`, `-390.png`; capture tokens `#181614`, `#211c18`, `#e8aa73`, `#f4e9da`. |
| Consistency (15) | 15.0 | Shared components, tokens and state renderer; contains no custom state drawing; links and tokens match. Shared shell present; nav current `none (route not in navigation)`; link colours measured: rgb(24, 22, 20), rgb(244, 233, 218) at 1440. |
| Workflow (15) | 15.0 | All 16 shared states render in their placements, dialogs close on Escape and restore focus; 32 state axe scans and prior P4-3 browser checks; deep-link reload reproduced. Deep-link reload reproduced path `/app/states` and h1 `Shared states`; P8-2 layout checks reproduced. |
| Accessibility (10) | 10.0 | P8-3 reproduced: axe 0 WCAG 2.2 AA violations on this route at all four widths and capture 0 at 1440/390; 30 keyboard stops, 10 headings; keyboard cycle visible focus/no trap; banner, main, navigation landmarks; one h1; 0 unnamed controls; polite live region; contrast tokens >=6.27:1; reduced motion 0 running; reflow clean. |
| Responsive (10) | 9.5 | P8-2 reproduced: 390/768/1024/1440 no horizontal overflow, body width within viewport, one visible h1 and one shell header; P8-3 reflow 640/320 no overflow; capture: 1440/390 screenshots and layout records show body width 1440/390 with no overflow. At 390 the Sections select is blank because the route is not in the navigation (P4-3 Not done item 6). |
| Backend compatibility (10) | 10.0 | Page intentionally calls no API (P4-3 contract), while the shell and auth use the real server; no provider call. P8-2 readiness assertion for `/app/states` passed: expected fixture text loaded and no error panel. |
| Rendering (5) | 5.0 | Capture and reproduced suites: 0 page errors, 0 console errors, 0 CSP violations and 0 failed requests at 1440 and 390; tokens loaded as --bg #181614, --panel #211c18, --accent #e8aa73, --ink #f4e9da; no duplicate header. |

Notes: The score above keeps documented intentional differences separate from defects as recorded in
the owning tickets. Missing or rough items in the table are the deductions; no undisclosed change
was made to the rubric or weights.

## Limitations and not verified

- Screenshots are viewport captures at 1440×900 and 390×844, not full-page captures; lower sections
  of long routes (for example feed configuration, Signal Desk webhook sections and Publishing Studio
  recent episodes) are covered by the measurements and the rendered-DOM/text checks, not visible in
  the two PNGs.
- The P8-2/P8-3 suites were rerun in full. Interactive workflow browser evidence from earlier
  tickets was not all rerun; those rows are labelled prior reported evidence where used.
- No real screen reader binary is available, so audible speech and announcement timing were not
  verified. Contrast, keyboard, accessibility tree, reduced motion, reflow and dialogs were.
- The deterministic fixture is an existing installation; `/app/setup` is the completed state. The
  first-run setup form relies on the P4-6f manual browser evidence.
- Listener variants are still the phase 6 listener-server open item; this scoring run signs in as
  an administrator, as P8-2 and P8-3 do.
- No live provider, S3, notification receiver or external service was contacted. All fixture values
  are synthetic and no developer configuration, database or media directory was read or changed.
- The scores are a rubric judgment from reproduced evidence and screenshots; there is no automated
  pixel-diff or visual-regression oracle in the repository.

## Gate results

Recorded with this ticket on branch `p8-4-design-scoring` based on `admin-ui` `6cf3fad`:

- `npm test`: 222 passed (full Playwright suite, including P8-2 workspace and P8-3 accessibility suites).
- `go fmt ./...`: no diff.
- `golangci-lint run`: 0 issues.
- `make test`: passed.
- `node --test services/webui`: 514 passed.
- `node --test services/admin/ui`: 7 passed.
- `go test -race`: no Go package was touched; not needed for this ticket.

