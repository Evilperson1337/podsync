# Remaining limitations

This is the complete list of known limits and gaps for the release candidate at revision
`247bb55e4343e1ff67a6c6caa82636be5115919e`. It draws on every phase 8 gate record and on the
`Limits`, `Not built` and residual-observation sections of the implementation tickets. Each item
links to its source. A gate result is a statement about what was verified, not a product defect;
both are listed because a maintainer approving the release needs to know what was and was not
exercised.

## Verification coverage

- **No live provider calls were made anywhere in the release gates.** YouTube, Vimeo, SoundCloud,
  Twitch and Rumble paths were exercised with mocks, fixtures and synthetic tokens. Provider-facing
  scenarios in `docs/release/traceability.md` therefore rely on mocks. (`docs/wayfinder/PLAN.md`,
  phase 8 risks; `docs/release/traceability.md`.)
- **No production data, developer configuration, database or media was read.** Every gate used a
  temporary fixture. (`docs/release/browser-suite.md`, `docs/release/design-score.md`,
  `docs/release/security-review.md`.)
- **Real S3 coverage is a disposable RustFS container, not a cloud bucket or CDN.** The opt-in
  `PODSYNC_S3_TEST_ENDPOINT` tests were run against RustFS and removed afterwards.
  (`docs/tickets/P8-1-traceability.md`; `docs/release/rehearsal.md`.)
- **Real Keycloak was not run.** OIDC was verified with a fake provider and unit tests; the opt-in
  Keycloak tests were not exercised. (`docs/release/security-review.md`, areas not verified.)
- **SponsorBlock's public API was not contacted.** Audio and SponsorBlock decisions were checked
  with fake plan managers and fixture data. (`docs/tickets/P8-1-traceability.md`, AUDIO-01.)
- **No real webhook receiver or receiver outage was used.** Delivery, retry and grouping use a
  local fake receiver and a fake clock. The 8-attempt limit and the one-hour grouping window have
  not been tested against real outages. (`docs/wayfinder/PLAN.md`, phase 7 risks;
  `docs/tickets/P7-2-webhook-delivery.md`, `docs/tickets/P7-3-incidents.md`.)
- **No fuzzing, long soak or race run beyond the listed test runs was performed.** The security
  review ran `go test -race` on the touched packages, not a soak. (`docs/release/security-review.md`.)
- **The traceability table records 29 passed, 0 failed, 0 deferred at `53a6f84`.** The security
  fixes and the `web_ui` fix landed afterwards. The mapped tests are rerun by the P8-7 gates, but
  the table itself was not re-recorded at the candidate. (`docs/release/traceability.md`.)
- **The design score was recorded at `6cf3fad`, before the P8-5 fixes and the P8-4 UI follow-up.**
  The screenshots and `measurements.json` were regenerated after the follow-up fix at the
  candidate (0 visible skeletons, 0 off-palette links), but the scores in `design-score.md` were
  not re-judged. (`docs/release/design-score.md`.)
- **The rehearsal was rerun at the candidate** on 2026-12-18: 61 checks passed, migrating schema
  14 to 24 and rolling back. (`docs/release/rehearsal.md`, release-candidate rerun.)

## Listener experience

- **There is no listener server and no listener variant of the new interface.** The admin server
  mounts `/app/`; listener sign-in, `/api/v1/me/...` personal routes and a listener media route
  are not built. The listener variants of Library, Podcast details, Episode details and Onboarding
  are open. (`docs/tickets/P3-4-route-authorization.md`,
  `docs/tickets/P4-5-playback.md`, `docs/tickets/P4-6-phase4-workspaces.md`.)
- **Following, "Following (3)", "Preview as listener" and "Export following · OPML" are not built.**
  (`docs/tickets/P4-6a-library.md`, `docs/tickets/P4-6b-podcast-details.md`,
  `docs/tickets/P4-6f-onboarding-account.md`.)
- **Feed reads are public by design.** There are no RSS credentials or per-feed grants, and
  `private_feed` remains an indexing hint rather than access control. (Decision `0013`,
  `docs/wayfinder/tickets/0013-phase-3-details.md`.)
- **A listener cannot sign in to the admin listener at all**, so the listener `403` per route is
  shown by Go tests rather than a live listener session.
  (`docs/tickets/P6-6-engine-room.md`.)

## Interface and design

- **The legacy interface remains.** `/app/` sits beside the old editor at `/`; the old Activity,
  Configuration, Signatures and Logs tabs stay. (`docs/admin.md`.)
- **The legacy hook editor still shows a free-text command field.** Its `name` is a select from the
  allow-list, and the server refuses anything typed into the command field.
  (`docs/tickets/P6-6-engine-room.md`.)
- **Recorded design findings.** The `/app/ledger` loading skeleton and default-blue chooser links
  and the Publishing Studio off-palette links recorded in P8-4 were fixed in the follow-up. Signal
  Desk, Sunset Desk, Media Archive, Engine Room, Recovery Vault, Ledger and Publication Inspector
  still use plainer native lists and forms than the rich references. All routes still scored at
  least 90. (`docs/release/design-score.md`.)
- **The scores are a rubric judgment, not an automated visual oracle.** There is no pixel-diff or
  visual-regression test. Screenshots are viewport captures at 1440×900 and 390×844, not full
  page. (`docs/release/design-score.md`, limitations.)
- **A full page reload stops playback.** In-app navigation keeps playing; a reload is a new page.
  (`docs/tickets/P4-5-playback.md`.)
- **Drafts are in memory only.** They survive in-app navigation, are held across session expiry,
  and are discarded on reload or for a different account. Draft restore after re-sign-in is proven
  in Node tests only; no workspace offers a draft yet. (`docs/tickets/P4-3-shared-state-contract.md`.)
- **`/app/setup` is checked in its "Setup is complete" state.** The first-run form relies on the
  P4-6f manual browser evidence, not the phase 8 fixtures.
  (`docs/tickets/P8-2-browser-suite.md`, `docs/tickets/P8-3-accessibility.md`.)
- **Metadata Review has no candidate search, matching-evidence or manual-entry flow.** It shows the
  matched RSS and source fields the updater recorded. (`docs/tickets/P5-2-per-field-review.md`.)

## Accessibility

- **No real screen reader was run.** `orca`, `speech-dispatcher` and `espeak` were absent. Checks
  used the Chromium accessibility tree, axe-core and scripted focus/keyboard checks; live speech
  output and announcement timing were not verified. (`docs/release/accessibility.md`.)
- **Keyboard and zoom checks are scripted Chromium measurements**, not a human usability study.
  (`docs/release/accessibility.md`.)
- **Listener variants and the pending first-run form were not accessibility-tested.** The fixture
  is an existing installation. (`docs/release/accessibility.md`.)

## Platforms

- **Windows runtime behavior for SEC-02 was not executed.** Path traversal and backslash handling
  were verified by code review, Linux HTTP tests and Windows cross-compilation (`go test -c` for
  `pkg/fs`, `services/web`, `pkg/feed`). No Windows host was available.
  (`docs/release/security-review.md`.)
- **Windows file-mode assertions are skipped.** The `0600` checks for the management database,
  migration backups, snapshots and restore copies are non-Windows tests; Windows mode bits are not
  asserted. (`docs/tickets/P8-5-security-review.md`.)
- **macOS is built by CI but was not a gate host.** CI builds on macOS and Windows; the phase 8
  browser, accessibility, security and rehearsal runs were on Linux. macOS runtime behavior was
  not separately verified. (`.github/workflows/ci.yml`; gate records.)
- **Restore free-space measurement is platform-limited.** It works on Linux, macOS, FreeBSD,
  DragonFly and Windows; on other systems a rehearsal is refused because free space cannot be
  measured. (`docs/tickets/P6-5-recovery-vault.md`.)

## Storage and media

- **Storage migration is local-to-S3 only, offline, and one-way.** It requires `serve = "podsync"`,
  refuses while Podsync holds the database lock, retains every source file, and has no
  source-deletion action. (`docs/s3.md`, `docs/tickets/P6-4-media-archive.md`.)
- **The default S3 `serve = "bucket"` mode still needs a public bucket.** `serve = "podsync"` is
  opt-in, signs episode redirects for one hour, and warns at startup if the bucket answers
  anonymous requests. (`docs/s3.md`, `docs/release/security-review.md`.)
- **Admin audio tools need local media storage.** Waveform editing, clip creation, signature
  checks/scans and per-episode skip-segment views read local files; the storage migration does not
  add S3 playback. (`docs/s3.md`, `docs/admin.md`.)
- **Large archive scans read every object.** They can take time and incur S3 read costs. The
  inventory is an in-memory point-in-time cache cleared on restart, rendered 50 objects at a time.
  (`docs/tickets/P6-4-media-archive.md`, `docs/admin.md`.)
- **Storage cleanup deletes files, not metadata.** Cleaned episodes keep title, description,
  discovery metadata and history, but the media is gone until a successful recovery re-download.
  (`docs/admin.md`, EP-02.)
- **Source files left by a storage migration are excluded from cleanup.** (`docs/admin.md`.)

## Backup and restore

- **Backups contain the management database, not media or the episode database.** A backup cannot
  restore deleted media. (`docs/admin.md`, `docs/tickets/P6-5-recovery-vault.md`.)
- **Backups are not scheduled or pruned.** Create them with `--backup` or the workspace.
  (`docs/tickets/P6-5-recovery-vault.md`.)
- **The admin API lists only passing rehearsals.** A failed rehearsal's reason is in the
  operation's error and the server log. (`docs/tickets/P6-5-recovery-vault.md`.)
- **A restore does not change media or the episode database.** It restores users, settings, feeds,
  import records and history, and restores sessions, so anyone signed in after the backup is
  signed out. (`docs/admin.md`.)
- **A failed rollback leaves Podsync in maintenance until restart.** Updates, downloads, hooks and
  webhook deliveries stay paused, and a swap that cannot reopen the store can have an uncertain
  outcome. (`docs/admin.md`, `docs/tickets/P6-7-destructive-safeguards.md`.)
- **The public listener is not gated during the restore swap.** A listener session check in that
  window fails like any store error. (`docs/tickets/P6-7-destructive-safeguards.md`.)
- **A restore through the API in the moment between the admin interface starting and the first
  schedule apply can queue an initial update.** Headless runs skip retired feeds and do not log
  the all-retired warning. (`docs/tickets/P7-6-startup-reconciliation.md`.)
- **The rehearsal covers the management store rollback, not the storage-configuration rollback or
  the live restore cutover.** Those are covered by tests, not by the offline script.
  (`docs/release/rehearsal.md`.)

## Feed lifecycle and deletion

- **Re-import never removes a feed.** Feeds missing from the configuration file are listed and
  kept. Permanent deletion is available only through Sunset Desk with retirement, a backup made
  after retirement, a dry-run plan and the typed feed ID. (Decision recorded in
  `docs/tickets/README.md`; `docs/tickets/P7-5-feed-deletion.md`; `docs/admin.md`.)
- **The configuration file is not changed by deletion.** If it still lists the feed, Podsync logs
  drift, and `--reimport --apply` adds it back as a new feed.
  (`docs/tickets/P7-5-feed-deletion.md`.)
- **Open incidents of a deleted feed stay open**, because no close reason fits.
  (`docs/tickets/P7-5-feed-deletion.md`.)
- **A signatures root outside storage is not cleaned** when a feed is deleted.
  (`docs/tickets/P7-5-feed-deletion.md`.)
- **A very large feed deletion can exceed the Badger transaction limit.** A retry does not help.
  (`docs/tickets/P7-5-feed-deletion.md`.)
- **Restore lands a feed paused and unpublished**, with its saved OPML preference, until it is
  explicitly resumed and republished. (`docs/tickets/P7-4-retirement-restore.md`.)
- **A retired feed keeps serving its last published bytes.** Restore does not backfill episodes.
  (`docs/tickets/P7-4-retirement-restore.md`.)
- **A lifecycle action whose runtime schedule update fails returns `202` with a restart warning.**
  (`docs/tickets/P7-4-retirement-restore.md`.)
- **Startup reconciliation cannot produce a correction event on restart.** The unit tests show the
  event for the running-process case. (`docs/tickets/P7-6-startup-reconciliation.md`.)
- **Cleaned-episode recovery needs a media URL and entitlement.** It re-downloads one episode,
  refuses cleaned episodes without a media address, has no bulk recovery, and Rumble Premium or
  unknown-access episodes must go through a normal update to verify entitlement.
  (`docs/admin.md`, EP-02.)
- **Cleanup dry runs and typed confirmations are the only path.** There are no bulk episode
  actions and no permanent episode deletion. (`docs/tickets/P6-2-ledger.md`.)

## Notifications and signals

- **Delivery is at-least-once.** A receiver may get the same event twice after a crash and should
  deduplicate by event ID. (`docs/tickets/P7-2-webhook-delivery.md`.)
- **A destination disabled while a request is in flight cannot cancel that request.**
  (`docs/tickets/P7-2-webhook-delivery.md`.)
- **Headless runs send due deliveries before exiting.** A failed delivery waits for a later
  headless run or a normal server run after its backoff.
  (`docs/tickets/P7-2-webhook-delivery.md`.)
- **Incidents are not aged out automatically.** An open incident stays open until a successful
  update resolves it or an administrator closes it. The event list returns the newest 100 records;
  incidents are paged 100 at a time. (`docs/tickets/P7-3-incidents.md`.)
- **Quiet hours are UTC, daily digest time is UTC, and destinations are global.** There are no
  per-feed destinations. (`docs/admin.md`.)
- **Email is deferred.** Only webhook destinations exist at launch, narrower than the handoff's
  destination list. (`docs/wayfinder/PLAN.md`, phase 7 risks.)
- **A destination disabled or removed after selection stops its queued incident delivery**, and
  later repeats do not create a replacement alert. (`docs/tickets/P7-3-incidents.md`.)
- **Delivery policy and grouping are tested with a fake clock and receiver**, not against real
  outages. (`docs/tickets/P7-2-webhook-delivery.md`, `docs/tickets/P7-3-incidents.md`.)

## Security residual observations

- **Artwork fetch allows loopback and private destinations by design**, for LAN cover art. If feed
  metadata is ever attacker-influenced, consider the `[outbound]` policy or an explicit exception
  list. (`docs/release/security-review.md`, residual observations.)
- **HTTP Basic keeps using `admin.password_hash` after an Account-page password change.** The
  configured Basic credential is not revoked until the hash is changed and Podsync restarts.
  (`docs/admin.md`, ADR 0001.)
- **OIDC issuer URLs may use HTTP.** Deployments should use HTTPS so client secrets and codes are
  not sent in clear text. (`docs/release/security-review.md`.)
- **The log buffer holds the newest 10,000 entries in memory** and starts empty after a restart.
  The log file or terminal keeps full history. (`docs/admin.md`.)
- **Generic logrus file/terminal call sites were not exhaustively audited for secret redaction.**
  The log buffer, `/api/logs`, `/api/logs/download`, `/api/status` and the explicit updater and
  yt-dlp paths were verified. (`docs/release/security-review.md`, areas not verified.)
- **HTTP Basic is deprecated for browsers.** It remains for scripts; browsers use the sign-in page.
  (`docs/admin.md`.)

## Operations and configuration

- **The management store schema is forward-only.** A binary refuses a database written by a newer
  Podsync. Rolling back needs a pre-migration backup, which Podsync writes before each migration of
  an existing database. The current schema is 24. (`pkg/mgmtstore/migrate.go`, `docs/admin.md`.)
- **A configuration file written by a newer binary may contain keys an older binary rejects.**
  Rolling back the binary may also require restoring an older configuration file.
  (`docs/admin.md`, `docs/release/rollback.md`.)
- **A single-file bind-mounted configuration cannot be atomically renamed.** Podsync rewrites it in
  place; mount the containing directory for atomic saves. (`docs/admin.md`, `docs/s3.md`.)
- **Saving a secret rewrites the configuration file and drops hand-written comments.** The previous
  file is kept in History, last 10 versions. (`docs/admin.md`.)
- **Re-import applies additions and changes only.** Removals are listed and kept; a restart or
  `SIGHUP` applies the result. (`docs/admin.md`.)
- **Deployment settings need a restart.** `[server]`, `[storage]`, `[database]`, `[downloader]`,
  `[log]`, `[signatures]`, `[audiobookshelf]`, `[admin]` and `[outbound]` changes are not applied
  live; `downloader.self_update` applies after restart. (`docs/admin.md`, `docs/config` behavior.)
- **Self-update is not applied live.** Rollback uses kept versions only; there is no manual
  "check now" action and no download of an older release. (`docs/tickets/P6-6-engine-room.md`.)
- **Hooks are a deployment allow-list.** The admin interface can only choose from `[[hooks.allow]]`
  by name; commands typed into the legacy command field are refused.
  (`docs/tickets/P6-6-engine-room.md`.)
- **`--check-config` validates and exits; `--reimport` previews and writes nothing.** Applying
  requires `--reimport --apply`. (`cmd/podsync --help`.)
- **Headless mode runs one update of every feed and exits.** There is no web server, and failed
  webhook deliveries wait. (`cmd/podsync --help`, `docs/tickets/P7-2-webhook-delivery.md`.)
- **Debug metrics need the admin interface.** `/debug/vars` is served by the admin server behind
  sign-in; with the admin interface off, the metrics are unreachable and Podsync logs a warning.
  (`docs/observability.md`.)
- **There is no deployment automation.** The release workflow publishes artifacts when a `v*` tag
  is pushed; it does not deploy a host. (`docs/release/deployment.md`.)

## Delivery and release process

- **No release tag or GitHub release exists for this candidate.** The owner assigns the version and
  cuts the tag after approving. (Current latest tag: `v3.0.1`.)
- **The approval check is a manual script plus a release-workflow gate.** `make release-check` and
  `.github/workflows/release.yml` refuse a release without an approved
  `docs/release/approval.md`; they cannot stop someone deploying an artifact by hand.
  (`scripts/check-release-approval.sh`.)
- **The Playwright suite is not run by the release workflow.** The committed suite is run by the
  phase 8 gates and by a maintainer; CI runs Go, Node unit tests and lint only.
  (`.github/workflows/ci.yml`.)
