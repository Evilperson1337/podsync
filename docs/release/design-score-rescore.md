# Design score re-score after the P8-4 follow-up polish

This is an independent re-score of all 23 routes in `services/webui/routes.js` against the fixed rubric in
`docs/design/rubric.md`, after the P8-4 follow-up commits `247bb55` (ledger skeleton, palette links) and
`7b4c2fe` (polish of the plainer workspaces). It is a separate record. `docs/release/design-score.md`
(the pre-polish record at `6cf3fad`) is unchanged and is the source of the "Previous" columns.

The weights and the threshold are unchanged: usability 20, visual 15, consistency 15, workflow 15,
accessibility 10, responsive 10, backend compatibility 10, rendering 5; total 100; threshold 90. Scores are
recorded as measured; none was raised to reach 90. The reviewer did not build this UI and changed no product code.

## Result

All 23 routes score at least 90. The lowest is **95.5** (Publishing Studio list, Episode Ledger chooser, Signal
Desk and Publication Inspector list). Mean total: **96.96 before, 97.39 after**. The mean rises by only 0.43
because the polish lifted the previously low routes (Ledger +3.5, Signal Desk +3.5, Media Archive +2.0,
Publishing +1.0) while Publication Inspector, which the polish did not bring in line with its siblings, is
scored lower than before (list -3.0, RSS and OPML views -0.5 each).

No route is below 90. Several routes are well short of the approved references in visual fidelity; that cost
is recorded per route and is the largest remaining loss.

## Method

- Commands reproduced by me on 2026-12-19 in the worktree at base `13d92d4` (branch `p8-4-rescore`):
  - `npm ci` (the worktree had no `node_modules`).
  - `node scripts/capture-design-score.mjs`. It built the current binary, started the deterministic fixture
    (`e2e/global-setup.mjs`), signed in through `/login.html`, loaded all 23 routes at 1440x900 and 390x844,
    reloaded each deep link, and ran axe (WCAG 2.0/2.1/2.2 A and AA tags). It exited 0 and its own failure
    check (overflow, body width, h1 count, page errors, CSP errors, axe, reload path) printed nothing.
  - The script writes to `docs/release/design-score/` with no directory option. I copied its 46 PNGs and
    `measurements.json` to the scratch directory `/tmp/p84-rescore.lPQqs4/`, then ran
    `git checkout -- docs/release/design-score` so the committed evidence is untouched. This record cites
    the scratch files by name. They are not committed.
- Not run: `npm test` (the full Playwright suite). The accessibility, keyboard, contrast, reduced-motion and
  reflow checks of P8-2 and P8-3 were not reproduced in this pass. Where a score depends on them
  (workflow, backend compatibility, the non-axe part of accessibility, the four-width part of responsive),
  it is read from `design-score.md` and the existing tests, not reproduced.
- Scoring method: start from full points per criterion, deduct for what I observed in the screenshots and
  `measurements.json`, in half points. I viewed 1440 screenshots for 19 routes and 390 screenshots for 11
  routes (listed per route as "Inspected by me"). A route or width I did not inspect keeps the previous
  deduction and is marked as carried.

## Reproduced measurements (all 23 routes, both widths)

From `measurements.json` in the scratch directory; identical for all 46 route and width pairs unless noted:

- `visibleSkeletons: 0` (it was 1 on `/app/ledger` before the fix).
- `linkColors.offPalette: []` (default blue `rgb(158, 158, 255)` is gone from Ledger and Publishing Studio).
- `layout.overflow: []`, `layout.bodyWidth` equals the viewport (1440 or 390), `layout.visibleH1` has one entry,
  `layout.visibleTopHeaders: 1`.
- `axeViolations: []`, `pageErrors`, `consoleErrors`, `cspErrors` and `failedRequests` all empty.
- `reloadUrl` pathname equals the route path, and `reloadH1` is the workspace heading, on every route.
- `layout.visiblePageHeaders` is 0 on the Publication Inspector list, RSS and OPML views and on Shared states,
  and 1 on every other route. The three Publication Inspector routes are the only workspace pages that
  render without the eyebrow, header and rule used by the rest (seen in the screenshots), which is the
  basis for their consistency deduction.
- `layout.currentNav` is empty on `/app/setup` and `/app/states`, which have no section in the navigation.

These measurements cover accessibility (axe), rendering and the deep-link part of workflow in full. Because
they are zero everywhere, they cannot separate one route from another; the differences below come from the
screenshots.

## Score summary

| # | Route | Usability /20 | Visual /15 | Consistency /15 | Workflow /15 | Accessibility /10 | Responsive /10 | Backend /10 | Rendering /5 | Total /100 | Previous | Change |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 1 | `/app/` | 19.5 | 14.5 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **99.0** | 99.0 | +0.0 |
| 2 | `/app/feeds/news%2Edaily` | 19.5 | 14.5 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **99.0** | 99.0 | +0.0 |
| 3 | `/app/feeds/news%2Edaily/episodes/ep%201` | 19.5 | 14.5 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **99.0** | 99.0 | +0.0 |
| 4 | `/app/feeds/new` | 19.5 | 14.5 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **99.0** | 99.0 | +0.0 |
| 5 | `/app/feeds/news%2Edaily/settings` | 19.0 | 14.0 | 15.0 | 15.0 | 10.0 | 9.5 | 10.0 | 5.0 | **97.5** | 97.5 | +0.0 |
| 6 | `/app/setup` | 19.0 | 14.5 | 15.0 | 14.5 | 10.0 | 9.5 | 10.0 | 5.0 | **97.5** | 97.5 | +0.0 |
| 7 | `/app/publishing` | 19.0 | 13.0 | 13.5 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **95.5** | 94.5 | +1.0 |
| 8 | `/app/publishing/news%2Edaily` | 19.0 | 14.0 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **98.0** | 97.5 | +0.5 |
| 9 | `/app/metadata-review` | 19.0 | 13.5 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **97.5** | 97.5 | +0.0 |
| 10 | `/app/ledger` | 19.0 | 13.0 | 13.5 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **95.5** | 92.0 | +3.5 |
| 11 | `/app/media-archive` | 19.0 | 13.5 | 14.5 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **97.0** | 95.0 | +2.0 |
| 12 | `/app/publication-inspector` | 19.0 | 13.0 | 13.5 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **95.5** | 98.5 | -3.0 |
| 13 | `/app/signals` | 18.5 | 13.0 | 14.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **95.5** | 92.0 | +3.5 |
| 14 | `/app/sunset` | 19.5 | 13.5 | 14.5 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **97.5** | 96.0 | +1.5 |
| 15 | `/app/engine-room` | 19.0 | 13.5 | 14.5 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **97.0** | 95.5 | +1.5 |
| 16 | `/app/recovery-vault` | 19.0 | 13.5 | 14.5 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **97.0** | 96.5 | +0.5 |
| 17 | `/app/publication-inspector/news%2Edaily` | 19.5 | 13.0 | 14.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **96.5** | 97.0 | -0.5 |
| 18 | `/app/publication-inspector/opml` | 19.5 | 13.0 | 14.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **96.5** | 97.0 | -0.5 |
| 19 | `/app/ledger/news%2Edaily` | 19.0 | 14.0 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **98.0** | 98.0 | +0.0 |
| 20 | `/app/metadata-review/news%2Edaily` | 19.5 | 14.0 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **98.5** | 98.5 | +0.0 |
| 21 | `/app/metadata-review/news%2Edaily/episodes/ep%201` | 19.5 | 14.0 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **98.5** | 98.5 | +0.0 |
| 22 | `/app/account` | 19.0 | 14.0 | 15.0 | 15.0 | 10.0 | 10.0 | 10.0 | 5.0 | **98.0** | 98.0 | +0.0 |
| 23 | `/app/states` | 18.5 | 14.0 | 15.0 | 15.0 | 10.0 | 9.5 | 10.0 | 5.0 | **97.0** | 97.0 | +0.0 |

## Where points are still lost

Total points lost across the 23 routes, by criterion (before is from `design-score.md`):

| Criterion | Weight | Points lost before (sum over 23) | Points lost now |
|---|---:|---:|---:|
| Usability | 20 | 22.0 | 19.5 |
| Visual | 15 | 31.0 | 29.0 |
| Consistency | 15 | 12.0 | 9.5 |
| Workflow | 15 | 0.5 | 0.5 |
| Accessibility | 10 | 0.5 | 0.0 |
| Responsive | 10 | 3.0 | 1.5 |
| Backend | 10 | 0.0 | 0.0 |
| Rendering | 5 | 1.0 | 0.0 |

Visual fidelity to the approved references is the biggest loss (29.0 of 345 possible points), then usability
(19.5 of 460) and consistency (9.5 of 345). Visual is lost on every route that uses a letter-tile in place of
cover artwork (Library, Podcast and Episode details, Add feed, Publishing Studio feed) and on the plainer
administrative workspaces, which keep the shell and tokens but omit the reference's summary panels, charts and
tabs (Signal Desk, Sunset Desk, Engine Room, Recovery Vault, Media Archive, the Ledger chooser and the
Publication Inspector). Accessibility, backend compatibility and rendering are at full marks on every route
as measured; workflow loses only 0.5 on `/app/setup`.

## Routes that changed and why

- Ledger chooser: 92.0 to 95.5. The stuck skeleton and the default-blue links are gone (measured), recovering
  rendering 1.0, accessibility 0.5 and consistency 1.0, plus a half point each on usability and visual for the
  cleaner state. It stays the plainest route.
- Signal Desk: 92.0 to 95.5. New header, editor card and field grid; `Minimum severity` no longer wraps.
- Publishing Studio list and feed: +1.0 and +0.5 from the link colour fix.
- Media Archive +2.0, Sunset Desk +1.5, Engine Room +1.5, Recovery Vault +0.5 from the shared header, section
  rhythm, status chips and action rows.
- Publication Inspector: list 98.5 to 95.5, RSS and OPML 97.0 to 96.5. This is a re-judgment, not a regression:
  the previous record scored the list at 98.5 although it has no eyebrow, a smaller h1 and bold sans headings.
  After the polish, its siblings carry the shared header and the inspector does not, so the gap is clear.
  The RSS and OPML views gain 0.5 responsive (the 390 select labels now fit) and lose 1.5 across visual,
  consistency and usability.

## Routes below 90

None.

## Per-route scores and evidence

Evidence common to every route (reproduced): axe 0, no page, console, CSP or failed-request errors, no
horizontal overflow, one h1, deep-link reload path matches, `visibleSkeletons: 0`, `offPalette: []`, at 1440 and
390. These support full accessibility (axe part), backend and rendering marks, and the workflow mark where no
other deduction is listed. Tokens are the same on all routes (`tokenBg #181614`, `tokenPanel #211c18`,
`tokenAccent #e8aa73`, `tokenInk #f4e9da`, read from `layout` in `measurements.json`).

### Library (`/app/`)

**Total: 99.0 / 100** (previous 99.0, change +0.0). Screenshots: `library-1440.png`, `library-390.png` (scratch directory, see Method). Reference: `podsync-library-v3.png`. Inspected by me: 1440 viewed; 390 not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.5 | 19.5 |
| Visual /15 | 14.5 | 14.5 |
| Consistency /15 | 15.0 | 15.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Carried. Visual -0.5 and usability -0.5 as before: placeholder cover tiles (letter on flat panel) in place of artwork, and the collection grid is below the fold at 1440x900.

### Podcast details (`/app/feeds/news%2Edaily`)

**Total: 99.0 / 100** (previous 99.0, change +0.0). Screenshots: `feed-1440.png`, `feed-390.png` (scratch directory, see Method). Reference: `podsync-details-v2.png`. Inspected by me: 1440 viewed; 390 not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.5 | 19.5 |
| Visual /15 | 14.5 | 14.5 |
| Consistency /15 | 15.0 | 15.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Carried. Letter-tile cover instead of artwork (visual -0.5). Dense metadata line under the title (usability -0.5).

### Episode details (`/app/feeds/news%2Edaily/episodes/ep%201`)

**Total: 99.0 / 100** (previous 99.0, change +0.0). Screenshots: `episode-1440.png`, `episode-390.png` (scratch directory, see Method). Reference: `podsync-episode-v2.png`. Inspected by me: 1440 viewed; 390 not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.5 | 19.5 |
| Visual /15 | 14.5 | 14.5 |
| Consistency /15 | 15.0 | 15.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Carried. Letter-tile cover (visual -0.5); the Listen panel and decision trace are clear (usability -0.5 for the long trace below the fold).

### Add feed (`/app/feeds/new`)

**Total: 99.0 / 100** (previous 99.0, change +0.0). Screenshots: `add-feed-1440.png`, `add-feed-390.png` (scratch directory, see Method). Reference: `podsync-add-feed-v2.png`. Inspected by me: 1440 viewed; 390 not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.5 | 19.5 |
| Visual /15 | 14.5 | 14.5 |
| Consistency /15 | 15.0 | 15.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Carried. Stepper, preview rail and primary action match the reference. Placeholder cover tile (visual -0.5); the Feed ID field leaves a gap under the Source URL hint (usability -0.5).

### Feed configuration (`/app/feeds/news%2Edaily/settings`)

**Total: 97.5 / 100** (previous 97.5, change +0.0). Screenshots: `feed-settings-1440.png`, `feed-settings-390.png` (scratch directory, see Method). Reference: `podsync-feed-config-v3.png`. Inspected by me: 390 viewed; 1440 not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.0 | 19.0 |
| Visual /15 | 14.0 | 14.0 |
| Consistency /15 | 15.0 | 15.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 9.5 | 9.5 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Carried. At 390 the section tab strip clips the third tab (`Filters`) at the right edge and relies on horizontal scroll inside the strip (responsive -0.5, observed in feed-settings-390.png). Long form (usability -1, visual -1) as recorded before.

### First-run setup (`/app/setup`)

**Total: 97.5 / 100** (previous 97.5, change +0.0). Screenshots: `setup-1440.png`, `setup-390.png` (scratch directory, see Method). Reference: `podsync-onboarding-v3.png family`. Inspected by me: 390 viewed; 1440 not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.0 | 19.0 |
| Visual /15 | 14.5 | 14.5 |
| Consistency /15 | 15.0 | 15.0 |
| Workflow /15 | 14.5 | 14.5 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 9.5 | 9.5 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Carried. The fixture is the completed state, so the wizard itself is not reproduced here (workflow -0.5, relies on the P4-6f record). At 390 the `Sections` selector renders with no selected label (setup-390.png), kept as the responsive deduction (-0.5).

### Publishing Studio list (`/app/publishing`)

**Total: 95.5 / 100** (previous 94.5, change +1.0). Screenshots: `publishing-1440.png`, `publishing-390.png` (scratch directory, see Method). Reference: `podsync-publishing-v3 family`. Inspected by me: 1440 and 390 viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.5 | 19.0 |
| Visual /15 | 12.5 | 13.0 |
| Consistency /15 | 12.5 | 13.5 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Changed. Off-palette links fixed (`offPalette: []`; links are now copper or ink), so consistency recovers 1.0. Still short of the reference: no page description and an empty band below the header rule (visual -2.0), raw cron in the row text `On a custom schedule: 0 0 1 1 *` (usability -1.0), and the page is 1416 px wide where the other admin pages are 1407 px, a small shell mismatch (consistency -1.5).

### Publishing Studio feed (`/app/publishing/news%2Edaily`)

**Total: 98.0 / 100** (previous 97.5, change +0.5). Screenshots: `publishing-feed-1440.png`, `publishing-feed-390.png` (scratch directory, see Method). Reference: `podsync-publishing-v3-workspace.png`. Inspected by me: 1440 viewed; 390 not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.0 | 19.0 |
| Visual /15 | 14.0 | 14.0 |
| Consistency /15 | 14.5 | 15.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Changed. The `All 5 episodes` link is now in the palette (`offPalette: []`), so consistency recovers 0.5. Usability -1 (raw cron schedule text, work-on-this-feed links are plain underlined text) and visual -1 (letter cover tile, no artwork) stay.

### Metadata Review list (`/app/metadata-review`)

**Total: 97.5 / 100** (previous 97.5, change +0.0). Screenshots: `metadata-review-1440.png`, `metadata-review-390.png` (scratch directory, see Method). Reference: `podsync-metadata-v4.png`. Inspected by me: 1440 viewed; 390 not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.0 | 19.0 |
| Visual /15 | 13.5 | 13.5 |
| Consistency /15 | 15.0 | 15.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Carried. The chooser is a plain underlined link list beside the pending queue (usability -1, visual -1.5).

### Episode Ledger chooser (`/app/ledger`)

**Total: 95.5 / 100** (previous 92.0, change +3.5). Screenshots: `ledger-1440.png`, `ledger-390.png` (scratch directory, see Method). Reference: `podsync-ledger-v3.png`. Inspected by me: 1440 viewed; 390 not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 18.5 | 19.0 |
| Visual /15 | 12.5 | 13.0 |
| Consistency /15 | 12.5 | 13.5 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 9.5 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 4.0 | 5.0 |

Changed. The stuck skeleton is gone (`visibleSkeletons: 0` at both widths) so rendering recovers 1.0 and accessibility 0.5 (no stuck placeholder, axe 0). Chooser links no longer blue. Remaining: bare chooser of four name-only cards on an otherwise empty page, no counts or status, far from the ledger reference (usability -1, visual -2); the `Choose a podcast` heading is bold sans where sibling workspaces use a serif section heading, and the eyebrow sits 12 px lower than on Media Archive or Signal Desk (consistency -1.5).

### Media Archive (`/app/media-archive`)

**Total: 97.0 / 100** (previous 95.0, change +2.0). Screenshots: `media-archive-1440.png`, `media-archive-390.png` (scratch directory, see Method). Reference: `podsync-storage-v3.png`. Inspected by me: 1440 and 390 viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 18.5 | 19.0 |
| Visual /15 | 12.5 | 13.5 |
| Consistency /15 | 14.0 | 14.5 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Changed. The polish adds the shared page header with the primary `Scan checksums` action, serif section headings with dividers, a dashed empty-state card and a code block with a copper rule. Remaining: the inventory is empty in the fixture and shown as prose, no summary cards or tables as in the reference (visual -1.5, usability -1); the `Findings` section repeats the empty-state sentence (consistency -0.5).

### Publication Inspector list (`/app/publication-inspector`)

**Total: 95.5 / 100** (previous 98.5, change -3.0). Screenshots: `publication-inspector-1440.png`, `publication-inspector-390.png` (scratch directory, see Method). Reference: `podsync-publication-v3.png`. Inspected by me: 1440 viewed; 390 not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.5 | 19.0 |
| Visual /15 | 14.0 | 13.0 |
| Consistency /15 | 15.0 | 13.5 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Re-judged lower. No behaviour changed here, but the sibling workspaces were polished and this one now stands out: no eyebrow, a smaller h1, no header rule (`visiblePageHeaders: 0`), bold sans `Choose a publication` heading, and a `Global OPML` button below the chooser list. Visual -2 and consistency -1.5 against the polished siblings and the reference; usability -1 for name-only chooser cards.

### Signal Desk (`/app/signals`)

**Total: 95.5 / 100** (previous 92.0, change +3.5). Screenshots: `signal-desk-1440.png`, `signal-desk-390.png` (scratch directory, see Method). Reference: `podsync-notifications-v3.png`. Inspected by me: 1440 and 390 viewed (top of page only); rules list below the fold not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 17.5 | 18.5 |
| Visual /15 | 12.0 | 13.0 |
| Consistency /15 | 13.0 | 14.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 9.5 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Changed. The polish adds the shared header, a copper-ruled editor card, a responsive field grid and a grouped Events fieldset. `Minimum severity` no longer wraps (it sits on one line at 1440 in signal-desk-1440.png). The 390 form is a single column in the screenshot, and `app.css` fields use `repeat(auto-fit, minmax(min(100%, 14rem), 1fr))`; the lower fields at 390 were read in CSS, not seen. Still far short of the reference, which has an activity visual, headline stats, tabs, a rule pipeline and a selected-rule panel: visual -2, usability -1.5 (the editor form comes before the existing rules), consistency -1 (form-first layout unlike the other workspaces).

### Sunset Desk (`/app/sunset`)

**Total: 97.5 / 100** (previous 96.0, change +1.5). Screenshots: `sunset-desk-1440.png`, `sunset-desk-390.png` (scratch directory, see Method). Reference: `podsync-retirement-v3.png`. Inspected by me: 1440 and 390 viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.0 | 19.5 |
| Visual /15 | 13.0 | 13.5 |
| Consistency /15 | 14.0 | 14.5 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Changed. Feed rows are now cards with status chips (`Updating`, `Retired`) and wrapped action buttons at 390 (sunset-desk-390.png); the count line `4 feeds · 1 retired` gives a basic summary. Remaining: no lifecycle timeline or retirement-readiness panel as in the reference, and every action is repeated per row (`Pause news.daily`, `Archive news.daily`, ...), which is noisy (visual -1.5, usability -0.5, consistency -0.5 for the full-brightness three-line lead paragraph, brighter than the muted ledes elsewhere).

### Engine Room (`/app/engine-room`)

**Total: 97.0 / 100** (previous 95.5, change +1.5). Screenshots: `engine-room-1440.png`, `engine-room-390.png` (scratch directory, see Method). Reference: `podsync-engine-v3.png`. Inspected by me: 1440 and 390 viewed (top of page only).

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 18.5 | 19.0 |
| Visual /15 | 13.0 | 13.5 |
| Consistency /15 | 14.0 | 14.5 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Changed. Serif section headings with dividers, a copper-ruled notice for self-update, version cards with state chips and a visible `Pin Deployment binary` action, and a dated change list (engine-room-1440.png). Remaining: no hook or argument panels or history charts as in the reference; the version list is two rows (visual -1.5, usability -1, consistency -0.5 for the lead sentence set in muted text while its section text below is full ink).

### Recovery Vault (`/app/recovery-vault`)

**Total: 97.0 / 100** (previous 96.5, change +0.5). Screenshots: `recovery-vault-1440.png`, `recovery-vault-390.png` (scratch directory, see Method). Reference: `podsync-backup-v3.png`. Inspected by me: 1440 and 390 viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 18.5 | 19.0 |
| Visual /15 | 13.5 | 13.5 |
| Consistency /15 | 14.5 | 14.5 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Changed slightly. The primary `Create backup` action now sits in the header and the backup row has a chip and row actions that wrap cleanly at 390 (recovery-vault-390.png), so usability recovers 0.5. The screen is a single backup row on an empty page, without the reference's destinations, maintenance and restore panels (visual -1.5, consistency -0.5 for the unlabelled chip and wide row spacing).

### Publication Inspector RSS (`/app/publication-inspector/news%2Edaily`)

**Total: 96.5 / 100** (previous 97.0, change -0.5). Screenshots: `publication-feed-1440.png`, `publication-feed-390.png` (scratch directory, see Method). Reference: `podsync-publication-v3.png`. Inspected by me: 1440 and 390 viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.5 | 19.5 |
| Visual /15 | 13.5 | 13.0 |
| Consistency /15 | 14.5 | 14.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 9.5 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Changed. The 390 select labels that were clipped in the prior record now fit (publication-feed-390.png; the selects show the full `#2 · Confirmed published · 12/19/2026, 8:23:16 PM`), so responsive recovers 0.5. Against the polished siblings it is now the plainer view: no eyebrow, h1 only, bold sans h2 headings, no header rule (visual -2, consistency -1, usability -0.5 for the long revision strings in the selects).

### Publication Inspector OPML (`/app/publication-inspector/opml`)

**Total: 96.5 / 100** (previous 97.0, change -0.5). Screenshots: `publication-opml-1440.png`, `publication-opml-390.png` (scratch directory, see Method). Reference: `podsync-publication-v3.png`. Inspected by me: 390 viewed; 1440 not viewed (same layout as RSS view).

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.5 | 19.5 |
| Visual /15 | 13.5 | 13.0 |
| Consistency /15 | 14.5 | 14.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 9.5 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Same as the RSS view. Select labels fit at 390 in publication-opml-390.png. Visual and consistency as for the RSS view.

### Episode Ledger feed (`/app/ledger/news%2Edaily`)

**Total: 98.0 / 100** (previous 98.0, change +0.0). Screenshots: `ledger-feed-1440.png`, `ledger-feed-390.png` (scratch directory, see Method). Reference: `podsync-ledger-v3.png`. Inspected by me: 1440 viewed; 390 not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.0 | 19.0 |
| Visual /15 | 14.0 | 14.0 |
| Consistency /15 | 15.0 | 15.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Carried. Filters, lifecycle chips and row actions work as in the reference; the rows are text-heavy with no episode artwork (visual -1) and filter labels sit at different baselines (usability -1).

### Metadata Review feed (`/app/metadata-review/news%2Edaily`)

**Total: 98.5 / 100** (previous 98.5, change +0.0). Screenshots: `metadata-review-feed-1440.png`, `metadata-review-feed-390.png` (scratch directory, see Method). Reference: `podsync-metadata-v4.png`. Inspected by me: not viewed (measurements only).

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.5 | 19.5 |
| Visual /15 | 14.0 | 14.0 |
| Consistency /15 | 15.0 | 15.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Carried from the prior record. Capture measurements are clean (axe 0, no overflow, reload path matches) but I did not inspect this screenshot.

### Metadata Review episode (`/app/metadata-review/news%2Edaily/episodes/ep%201`)

**Total: 98.5 / 100** (previous 98.5, change +0.0). Screenshots: `metadata-review-episode-1440.png`, `metadata-review-episode-390.png` (scratch directory, see Method). Reference: `podsync-metadata-v4.png`. Inspected by me: 1440 viewed; 390 not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.5 | 19.5 |
| Visual /15 | 14.0 | 14.0 |
| Consistency /15 | 15.0 | 15.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Carried. Source and matched RSS values side by side with per-field actions (metadata-review-episode-1440.png). The explanatory paragraph and two links between the toggle and the comparison add spacing (usability -0.5), and the layout is plainer than the proof view (visual -1).

### Account (`/app/account`)

**Total: 98.0 / 100** (previous 98.0, change +0.0). Screenshots: `account-1440.png`, `account-390.png` (scratch directory, see Method). Reference: `podsync-onboarding-v3-account.png`. Inspected by me: 1440 viewed; 390 not viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 19.0 | 19.0 |
| Visual /15 | 14.0 | 14.0 |
| Consistency /15 | 15.0 | 15.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 10.0 | 10.0 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Carried. The account lists are clear; bold sans section headings and a form column narrower than the page leave the right third empty (visual -1, usability -1).

### Shared states (`/app/states`)

**Total: 97.0 / 100** (previous 97.0, change +0.0). Screenshots: `states-1440.png`, `states-390.png` (scratch directory, see Method). Reference: `podsync-states-v4.png`. Inspected by me: 1440 and 390 viewed.

| Criterion | Previous | Now |
|---|---:|---:|
| Usability /20 | 18.5 | 18.5 |
| Visual /15 | 14.0 | 14.0 |
| Consistency /15 | 15.0 | 15.0 |
| Workflow /15 | 15.0 | 15.0 |
| Accessibility /10 | 10.0 | 10.0 |
| Responsive /10 | 9.5 | 9.5 |
| Backend /10 | 10.0 | 10.0 |
| Rendering /5 | 5.0 | 5.0 |

Carried. On first load the right pane shows `Choose a state to see its example.` and an empty `Contract` heading at 1440, so the page shows no example until a click (usability -1.5). I could not reproduce the cause of the prior responsive -0.5: the 390 tiles fit and no overflow is measured. The deduction is carried without a visible cause (not raised, since I did not re-derive it).

## What I could not verify

- `npm test` was not run, so the P8-2 four-width tests and the P8-3 keyboard, accessibility-tree, contrast,
  reduced-motion, reflow and dialog checks are not reproduced here. Their results are read from
  `docs/release/design-score.md`.
- Screenshots are viewport captures (1440x900 and 390x844). I did not see content below the first screen on
  long pages (for example the Signal Desk rule list, the lower half of Engine Room and Media Archive, the
  Account password form). The 390 views of Library, Podcast and Episode details, Add feed, Metadata Review,
  Ledger, Publication Inspector list, Account and the 1440 views of Feed configuration, First-run setup,
  Metadata Review feed and the Publication Inspector OPML view were not inspected; their scores are carried
  from the previous record and, where the polish touched shared CSS, checked only through `measurements.json`.
- Signal Desk at 390: the field wrapping below the Events list is read from `services/webui/app.css`, not seen.
- First-run setup is the completed-state fixture, so the setup wizard is not exercised. Its workflow mark relies
  on the P4-6f record.
- The cause of the prior Shared states responsive deduction could not be reproduced; the deduction is carried.
- No screen reader was run. No pixel-diff oracle exists, so visual fidelity to the references is a human
  judgment. Fixture data is synthetic and no provider, S3 or external service was contacted.
