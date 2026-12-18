# Release notes: admin UI redesign

**Candidate revision:** `247bb55e4343e1ff67a6c6caa82636be5115919e` (branch `admin-ui`, 282 commits
after tag `v3.0.1`). The release-package documentation follows in docs-only commits.
**Approval status:** pending written owner approval; see `docs/release/approval.md`.
**Version and tag:** to be assigned by the repo owner when the tag is cut. No tag or GitHub
release exists for this candidate.

## Provider calls were mocked

**No live provider calls were made during the release gates.** YouTube, Vimeo, SoundCloud, Twitch
and Rumble paths were tested with mocks, synthetic fixtures and synthetic tokens. No production
or developer configuration, database, media or credentials were read. The only external services
contacted were a disposable local RustFS container for the opt-in S3 tests and the rehearsal's
storage step, and none remains running. OIDC was verified with a fake provider; no real Keycloak
was used. SponsorBlock's public API and real webhook receivers were not contacted. Provider-facing
scenarios in `docs/release/traceability.md` therefore rely on mocks. See
`docs/release/limitations.md` for the full list.

## What is in this release

Phases 1 through 7 of the admin UI redesign, gated by phase 8:

- **Configuration and persistence.** Configuration tiers (`0008`): feeds and global downloader and
  cleanup settings live in a management SQLite store (schema 24); secrets stay in the
  configuration file as literal values or `env:`/`file:` references; deployment settings remain
  file or environment settings. Import/export, re-import preview/apply, optimistic conflict
  detection on saves, history backups, and configuration reload through the watcher or `SIGHUP`.
- **Sessions and access control.** Local accounts, OIDC sign-in, recovery administrator, hashed
  passwords with rate limits, 30-minute idle and 12-hour maximum sessions, secure cookies, route
  authorization for every admin route, public reads by design, and short-lived signed S3 episode
  redirects.
- **New admin interface at `/app/`.** A sidebar shell with 23 routes and 16 shared states:
  Library, Podcast details, Episode details, Add feed, Feed configuration, First-run setup,
  Publishing Studio, Metadata Review, Episode Ledger, Media Archive, Publication Inspector,
  Signal Desk, Sunset Desk, Engine Room, Recovery Vault, Account and Shared states. It sits
  beside the legacy editor at `/`. The P8-4 UI follow-up cleared the Ledger chooser's stuck
  loading skeleton and gave links the copper accent palette across the interface, including
  Publishing Studio.
- **Editorial, audio and decision trace.** Per-field metadata review with overrides, append-only
  override history, persistent signature jobs, waveform capture and cutting room tools,
  SponsorBlock and signature planning, and a per-episode Decision Trace with redacted historical
  download and hook evidence retained for 90 days.
- **Ledger, publication, storage, recovery and hooks.** Episode protect/unpublish with audit
  history, paged episode ledger, publication snapshots and RSS/OPML comparison, restricted
  outbound probes, storage archive inventory and findings, dry-run storage cleanup, encrypted
  Recovery Vault backups with isolated rehearsal and guarded live restore, kept downloader
  versions with pin/rollback in the Engine Room (self-update off by default), and an enforced
  hook allow-list with sandboxed environment variables.
- **Notifications and retirement.** Typed signal events, durable webhook outbox with retries,
  rule policy (immediate, aggregate, daily digest, suppress), quiet hours, grouping into
  incidents, Sunset Desk lifecycle actions (pause, archive, unpublish, retire, restore),
  permanent feed deletion behind retirement, a post-retirement backup, a dry-run plan and the
  typed feed ID, and startup reconciliation of schedules and update gates.
- **Security hardening from P8-5.** Config API responses mask write-only secrets; local storage
  path validation blocks traversal and cross-platform escapes; the public server refuses
  directory listings, staged files and unpublished-feed paths while keeping the legacy
  `web_ui` page; unsafe feed IDs and format extensions are rejected; `shell = "none"` never
  invokes a shell; logs and status redact URL queries and secrets; management database, WAL,
  snapshots and backups are owner-only; legacy `server.data_dir` is covered by recovery path
  checks; and account disable/password reset revocation is atomic.

## Verification results

All gates were run at the candidate revision on 2026-12-18. Results are recorded with the commands
and fixtures in the linked documents.

| Gate | Result | Evidence |
|---|---|---|
| Acceptance scenarios (P8-1) | 29 passed, 0 failed, 0 deferred; no critical scenario deferred | `docs/release/traceability.md` |
| Browser suite (P8-2) | 222 Playwright tests passed, including all 23 routes at 390/768/1024/1440 px with no horizontal scroll, no duplicate header, no visible loading skeleton after load and palette link colours | `docs/release/browser-suite.md` |
| Accessibility (P8-3) | 0 axe-core WCAG 2.2 AA violations across 23 routes × 4 widths and 16 shared states × 2 widths; manual keyboard, accessibility-tree, contrast, reduced-motion, reflow and dialog records complete | `docs/release/accessibility.md` |
| Design score (P8-4) | 23 routes scored against the fixed rubric; all at least 90, lowest 92.0 (`/app/ledger`, `/app/signals`); recorded as measured. The later UI follow-up fixed the recorded Ledger skeleton and off-palette links; fresh capture has 0 visible skeletons and 0 off-palette links | `docs/release/design-score.md`, `docs/release/design-score/measurements.json` |
| Independent security review (P8-5) | 9 findings (2 High, 3 Medium, 4 Low) fixed and independently re-tested; 1 regression found during re-test (`web_ui` 404) fixed and re-tested; ticket closed | `docs/release/security-review.md` |
| Migration and recovery rehearsal (P8-6) | Rerun at the candidate: 61 checks passed, migrating schema 14 to 24, performing and recording the rollback, isolated backup restore, and local-to-S3 migration | `docs/release/rehearsal.md`, `docs/release/rehearsal-2026-12-18.log` |
| Go tests | `go test ./...` passed; `go test -race` passed on `services/web`, `pkg/fs`, `services/admin`, `cmd/podsync`, `pkg/mgmtstore`, `pkg/recovery`, `internal/logbuf`, `pkg/feed` | Candidate gate run |
| UI unit tests | 528 `services/webui` tests and 7 `services/admin/ui` tests passed | Candidate gate run |
| Formatting and lint | `gofmt -l .` clean; `golangci-lint run` 0 issues | Candidate gate run |

Caveats recorded in the limitations list: Windows runtime behavior for path confinement was
cross-compiled only, no real screen reader was run, the design score sheet was recorded at
`6cf3fad` and its scores were not re-judged after the later UI fix (the screenshots and
measurements were regenerated at the candidate), and the traceability table's recorded state
predates the P8-5 fixes. The mapped tests were rerun by the candidate gates.

## Upgrade notes

- **Management store migrations.** The binary migrates the management SQLite store to schema 24 on
  startup and writes a pre-migration backup before each migration of an existing database. Back up
  the configuration, management store and database directory before upgrading. Older binaries
  refuse a newer schema.
- **Re-import does not remove feeds.** Missing feeds are listed and kept. Permanent deletion is
  only through Sunset Desk with retirement, a backup, a plan and the typed feed ID.
- **Restore lands paused and unpublished.** A Sunset Desk restore returns a feed paused and
  unpublished with its saved OPML preference until explicitly resumed and republished.
- **Configuration tiers.** After the first start, `[feeds]`, `[cleanup]`, `downloader.self_update`
  and `downloader.timeout` are owned by the management store. Use the admin interface or
  `podsync --reimport` / `--reimport --apply`.
- **Secrets.** API tokens, `admin.password_hash` and `oidc.client_secret` are write-only in the
  admin API and masked in every response. Saving a secret rewrites the configuration file without
  hand-written comments; previous versions are kept in History.
- **Hook policy.** Hooks receive only a safe environment allow-list plus their documented
  variables. `shell = "none"` forces direct execution; multi-argument commands run directly.
- **Deployment settings need a restart.** `[admin]`, `[server]`, `[storage]`, `[database]`,
  `[downloader]`, `[log]`, `[signatures]`, `[audiobookshelf]` and `[outbound]` changes are not
  applied live.
- **Recovery Vault keys** are needed to rehearse and restore backups; keep the identity file off
  Podsync's volumes.

Deployment steps are in `docs/release/deployment.md`. Rollback steps and irreversible actions are
in `docs/release/rollback.md`.

## Approval

Nothing deploys without the written owner approval in `docs/release/approval.md`, enforced by
`scripts/check-release-approval.sh` and the release workflow. The record is pending until the
repo owner fills the approval date and status.
