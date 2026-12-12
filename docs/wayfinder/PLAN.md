# Podsync UI redesign: implementation plan

Status: draft for review. All eight phases are planned in detail. Nothing is implemented yet.

Source material: `design/ui-redesign/` (Unified V6 handoff). Decisions are recorded in `docs/wayfinder/tickets/` and summarised in `docs/wayfinder/MAP.md`. Nothing here is implemented yet.

## Baseline and rules

- Baseline: branch `admin-ui`, working tree as it stands. Record the revision (`git rev-parse HEAD`) and the uncommitted-path count when phase 1 starts. Steps that depend on uncommitted changes are marked **[depends on working tree]**.
- Preserve feed IDs, episode GUIDs, subscriber feed URLs, existing media, and effective configuration defaults.
- No production writes, no deployment, and no hook execution against real providers during any phase. Tests use isolated fixtures and mocked providers.
- Commits follow Conventional Commits. Before each commit: `go fmt ./...`, `golangci-lint run`, `make test`. The two existing JS unit tests run under Node's built-in runner (`0012`).

## Phase 1: baseline

**Goal:** a verified starting point, with nothing changed in behaviour.

Tasks

1. Record the source revision and the working-tree state (paths, untracked files, `config.toml.bak.*` backups).
2. Run `make test`, `golangci-lint run`, and the two JS tests with Node. Record the results as they are, including failures.
3. Reconcile the audit against the checkout. The first and second passes are done (`0007`, `0010`). Keep the register as the source for the field list.
4. Build a fixture of the 15-feed configuration from the audit. Use synthetic values, not the real file. It must cover the cases in the audit's release gates: absent versus false or zero, aliases, nested SponsorBlock, cron precedence, global cleanup inheritance, hook arrays, and environment overrides.
5. Write the requirements-to-tests matrix. Each row links a decision in `docs/wayfinder/` to a test name.

Acceptance criteria

- The baseline test run is recorded, with the revision and the results. Any failures are listed, not fixed silently.
- The fixture loads with the current code, and every effective setting is recorded in a golden file.
- The requirements matrix covers every decision in `0008`, `0009`, `0011`, and `0012` that affects phases 2–3.

## Phase 2: configuration and persistence foundations

**Goal:** the three-tier configuration model (`0008`) and the management store (`0011`), with an empty-install path and an authorization model. No UI changes beyond read-only views.

Work packages

**2.1 Configuration tiers**

- Split loading into deployment settings, secret references, and management settings, using the field list in the audit register.
- Environment overrides keep today's precedence: environment over file, file over default (`0008`).
- Secret references: resolve `tokens.*` from environment variables or files, and warn on literal TOML values. Keep existing environment token names working.
- Named roots: validate that each feed's Audiobookshelf `directory` is relative and resolves under the configured `podcast_root`.
- Hook allow-list: define the deployment-owned list format. The UI can only select from it (`0008`, hooks decision).

**2.2 Management store**

- SQLite through the pure-Go `modernc` driver, for management state only (`0011`).
- Durability gate first: a write test on Linux, Windows, macOS, and arm. If it fails, the fallback is Badger with prefix-built indexes, and this package is rewritten before anything else.
- Versioned migrations applied at startup. A backup is written before each migration. The binary refuses to start if the schema is newer than it understands.
- Outbox: management writes record a pending event. Startup reconciles pending events, and an unknown outcome is checked before any retry.

**2.3 Import and export**

- Import a TOML file into the store once, on first run. Keep explicit `false`, zero, and empty values with their presence recorded (audit F4). Keep the original alias keys in an import record.
- Export writes canonical keys. An unchanged feed may be exported verbatim from its import record.
- Re-import is a deliberate action with a preview and an explicit apply. Later file edits to feeds are ignored, with a warning (`0008`).

**2.4 Empty installation and scheduling**

- Startup with no feeds is a supported state. The warning at `cmd/podsync/main.go:148-150` stays, and the message points to the admin UI.
- Schedules are reconciled on configuration reload (`cmd/podsync/reload.go`). Add a per-feed timezone only if the plan decides it is needed. Today there is none (`0010`, F2).

**2.5 Authorization model (design and types, not sessions)**

- Two installation-wide roles, administrator and listener (`0009`). A single authorization function that every route calls. Per-feed grants are not built.
- Recovery administrator created on first run. Group mapping read from deployment configuration. A user with no matching group has no role.
- Typed API errors: 401 and 403 are distinct, 409 and 412 carry revision conflicts, 503 carries maintenance state, and every failure carries a correlation ID (`design/ui-redesign/specifications/architecture-and-api.md`).

Acceptance criteria

- The fixture from phase 1 loads with the new tiers, and every effective setting matches the golden file. Any difference is listed and explained, not silently accepted.
- Round-trip test: import, then export, then import again, with no change in effective settings. Absent, false, zero, and empty are distinct in the test.
- Migration test: an empty store migrates to the current version. A backup exists before each migration. A store with a newer version than the binary is refused.
- Outbox test: a simulated crash between the management write and the Badger write is reconciled on restart. An unknown outcome is checked before retry.
- Durability gate: the write test passes on all four platforms, or the fallback path is taken and recorded.
- Environment precedence test: an environment value overrides the file, and the file overrides the default, for each deployment setting.
- Secret test: no secret value appears in logs, exports, or the management store. Literal TOML tokens load with a warning.
- Named-root test: an absolute or traversing `directory` is rejected.
- Hook allow-list test: a hook not on the allow-list cannot be selected, and the rejection is typed.
- Empty-install test: startup with no feeds succeeds, warns, and serves the admin interface.
- `make test`, `golangci-lint run`, and `go fmt ./...` pass.

Risks and open items

- The `modernc` durability gate may fail on a platform. The fallback is already decided, but it changes phase 2.2's scope.
- The Audiobookshelf sub-keys are checked (`0010`). Any new key found later is added to the register before 2.1 is finished.
- The admin UI in `services/admin/ui/` is untouched in phases 1–2 apart from read-only views of the tiers.

## Phase 3: sessions, access control, and feed authorization

Carries `0009` and `0013` into code.

Decisions (see `0013`)

- Reads are public: feed XML, OPML, enclosures, artwork, and health. No subscriber credentials and no legacy URL transition.
- Enclosures are Podsync URLs that redirect to short-lived presigned S3 URLs. The bucket stays private.
- Changes need sign-in: administration, and a listener's own playback and subscription list. Subscribing by URL needs no account.
- OIDC accepts any compliant issuer. Keycloak is the only one tested.

Work packages

**3.1 Sessions:** secure, HTTP-only, SameSite=Strict cookies. Idle timeout 30 minutes, absolute timeout 12 hours. Login rate-limited per account and per source address. Logout invalidates the session server-side. Each session records its audience, `admin` or `listener`, and each server refuses the other audience's sessions (phase 4).

**3.2 Credentials:** local accounts with hashed passwords. The recovery administrator is created on first run. Basic auth stays only for scripts, and it's marked deprecated in the UI.

**3.3 OIDC:** validate issuer, audience, signature, nonce, and state. Group claims map to roles through deployment configuration. No matching group means no role.

**3.4 Route authorization:** a single authorization function. Every write route calls it. Read routes are public by design.

**3.5 Enclosure redirects:** enclosure URLs redirect to presigned S3 URLs with a short expiry. Local storage serves the file directly. The bucket is private. Startup warns if the bucket is public.

**3.6 User and group screens:** administrators create, disable, and reset local accounts, and see which OIDC groups map to which roles. The group mapping is shown read-only, because it is deployment configuration (`0008`). These screens are built in the current admin UI (`services/admin/ui/`), so they exist before launch sign-in is usable. They are rebuilt in the phase 4 shell when Control Room migrates in phase 6.

Acceptance criteria

- Every write route rejects requests without a valid session, and every rejection is typed (401 or 403).
- Public read routes return the same response with or without a session. Personal read routes (`/api/v1/me/...`, and operation status for the caller's own account) require one.
- Session cookies carry `Secure`, `HttpOnly`, and `SameSite=Strict`. An expired session cannot write.
- Login rate limiting trips after the configured number of attempts, per account and per address.
- OIDC test against Keycloak: valid token accepted; wrong issuer, audience, signature, nonce, or state rejected; no group means no role.
- The recovery administrator signs in while the identity provider is unreachable.
- Enclosure request returns a redirect to a presigned URL; the presigned URL expires.
- An administrator can create a local account, disable it, and reset its password from the user screen. A disabled account cannot sign in, and an existing session for it ends.
- The group mapping screen shows the configured mapping and does not allow edits.
- `private_feed` does not change any access check.

Settled details

- OIDC verifier: `github.com/coreos/go-oidc/v3`, with the existing `golang.org/x/oauth2` for the flow. Keycloak is the test target.
- Local login limits: 5 failed attempts per account in 15 minutes locks that account for 15 minutes. 20 attempts per source address in 15 minutes. Counters are in memory and reset on restart. The recovery administrator follows the same limits, and its lockout always clears within 15 minutes.
- Client address: forwarded addresses are used only when the request comes from a proxy listed in `admin.trusted_proxies`. Otherwise the connecting address is used.

## Phase 4: native frontend shell

Carries `0012` into code, and the phase 4 decisions into the shell.

Decisions

- **Workspace mapping.** The handoff catalog lists 19 workspaces, not the 21 the README mentions. Phase 4 covers Library, Podcast details, Episode details, Onboarding / account, Add feed, Feed configuration, Publishing Studio, and Shared states. Phase 5 covers Metadata Review Studio, Cutting Room, and Activity / Decision Trace. Phase 6 covers Episode Ledger, Publication Inspector, Media Archive, Recovery Vault, Engine Room, and Control Room. Phase 7 covers Signal Desk and Sunset Desk.
- **One shell.** One app shell, with navigation generated from the signed-in role. The server enforces the same boundary for every route (`0013`).
- **One state contract.** The 16 shared states come from the handoff's Shared States workspace. Every screen renders from one typed contract.
- **Exact component list.** Build only the components the handoff lists, documented in a component catalogue. Anything else needs a catalogue entry before it is built.
- **Browser history routes.** The Go server returns the app shell for app paths only. It never does so for `/api/`, RSS, OPML, enclosure, or artwork paths.
- **Persistent player.** Part of the shell. It persists across every screen for any signed-in user.
- **Styling and components.** Light-DOM custom elements sharing the handoff's CSS tokens, with no build step (`0012`).
- **Which server.** The public web server (`server.port`) serves the listener app and its `/api/v1/me/...` routes. The admin app stays on the admin port, which is not published. The sign-in code must run even when the admin server is disabled.
- **Operation progress.** Polling, not server-sent events, at launch. The browser polls `GET /api/v1/operations/{id}`, starting at 1 second, backing off to 10 seconds, and stopping at a terminal state or when the tab is hidden. Until a fresh read succeeds after a reconnect or reload, the state shows as "unconfirmed", never as success. Administrators see every operation. Listeners see only operations on their own account, and the server checks this on every read.
- **Shared sessions.** One session store for both servers. Each session records its audience, `admin` or `listener`, and each server refuses sessions for the other audience. Cookie names differ per server.

Work packages

**4.1 Shell and routing:** app shell, role-based navigation, history router, and the server-side fallback. Deep links use stable feed and episode IDs, never array positions. Back and forward work, and draft continuity is kept.

**4.2 Design system:** the component catalogue, the light-DOM custom elements for the handoff list, and Node unit tests for each one.

**4.3 Shared state contract:** the typed state model and a central renderer for the 16 states. Expired sessions clear protected content, and a draft is kept only when it is eligible and non-sensitive.

**4.4 Operations:** a `202` response means accepted, not complete. Operation progress, with its status and retry, is shown in the operation center.

**4.5 Playback:** the shell-level player. It pauses and clears protected presentation on session expiry.

**4.6 Workspaces:** Library, Podcast details, and Episode details for listeners. Onboarding, Add feed, Feed configuration, and Publishing Studio for setup and management. Migrate one workspace at a time, and remove the old screen only after its replacement passes the gates.

Acceptance criteria

- Every workspace renders from the real API, not from prototype data. No iframes.
- Deep links to feed and episode IDs resolve after a reload. Back and forward work.
- The player keeps playing across navigation, and it pauses on session expiry.
- All 16 shared states are reachable and render from the contract.
- Each workspace is checked at 390, 768, 1024, and 1440 px, with no horizontal scroll at 390.
- Keyboard access, focus restore after dialogs, reduced motion, and announced async results are checked.
- A route the signed-in role cannot use returns 401 or 403 from the server. Hidden navigation is not treated as the check.
- Screenshots of each workspace are compared to the approved HTML, and any difference is recorded.
- Node unit tests pass for every component, and `make test` and `golangci-lint run` pass.

Open items

- The handoff prototypes use nine sample episodes across two feeds. Real fixtures must replace them.

## Phase 5: editorial, audio, and decision trace

Covers the handoff's Metadata Review Studio, Cutting Room, and Activity / Decision Trace. Depends on phase 2's management store and phase 4's shell and state contract.

Decisions

- **Overrides are a layer.** Manual edits to title, description, artwork, author, and order are stored per field, with source and time, in the management store. Sync writes only the synced layer. Clearing an override restores the synced value (audit F6).
- **Review is per field.** Each of title, description, artwork, and author takes approve, reject, or pending. Approved values become overrides.
- **History is append-only.** Each run and each episode decision is appended with its execution ID. Details are kept 90 days by default, as a management setting.
- **Signature jobs persist.** Finished jobs are stored with the same 90-day retention. They no longer live only in memory.
- **Reprocessing is explicit.** New episodes use the current settings. Existing episodes change only when an administrator starts a reprocess, for a feed or a single episode, after a preview.
- **Profiles are copied.** A profile is copied into a feed when attached. A feed can be updated from its profile only by an explicit action, and the preview shows the difference first.
- **Recovery is one episode at a time.** A preview is shown before anything changes. Bulk recovery waits for phase 6.
- **Capture is local.** The Cutting Room works only on downloaded media. A capture for an episode that isn't downloaded is refused with a typed error.

Work packages

**5.1 Override layer:** the per-field override table in the management store, the sync change that writes only the synced layer, and the clear-to-synced action.

**5.2 Review:** the per-field review decision, the approve action that writes an override, and the pending queue in the Metadata Review Studio.

**5.3 History:** the append-only execution and decision records, with execution IDs, and the 90-day retention job. Retention is a management setting.

**5.4 Signature jobs:** persist finished jobs to the management store, and keep the existing in-memory job for active work only.

**5.5 Cutting Room:** capture from downloaded media, preview jobs, copy-on-attach profiles, and explicit reprocessing with preview.

**5.6 Decision Trace and recovery:** the timeline view over the history, and single-episode recovery with a preview.

Acceptance criteria

- A manual title survives a sync run. Clearing the override restores the synced title.
- A sync run that changes the synced title leaves the override in place, and the override wins in every read.
- Per-field review: approving the title does not approve the description.
- Every execution writes a history record with its execution ID, and the record survives a restart.
- History older than 90 days is removed by the retention job, and nothing newer is removed.
- A signature job finished before a restart is still listed after it.
- Editing a signature rule does not change any downloaded episode until a reprocess is started.
- A reprocess shows a preview of every episode it would change, before anything is written.
- A profile edit does not change a feed that copied it, until that feed is updated from the profile.
- Recovery of one episode shows a preview, and applying it changes only that episode.
- A capture for an episode that is not downloaded returns a typed error, and no download starts.
- `make test`, `golangci-lint run`, and `go fmt ./...` pass.

Risks and open items

- Sync overwrites metadata in one place (`services/update/updater.go:492-510`). Changing it must not alter the synced layer's values, or existing feeds' output changes.
- The 90-day retention applies to history and signature jobs. It does not apply to episode records, which stay as they are.
- Audio capture and preview use FFmpeg. Tests use fixtures, not real provider media.

## Phase 6: ledger, publication, storage, and recovery

Covers the handoff's Episode Ledger, Publication Inspector, Media Archive, Recovery Vault, Engine Room, and the operations parts of Control Room. Depends on phases 2 (store and tiers), 3 (sign-in), and 5 (history).

Decisions

- **Backups** hold the management store, the import records, and a checksum manifest of media. They are encrypted with an operator key held outside the store. Media files stay with the storage layer.
- **Destructive actions** (permanent deletion, storage cleanup, restore) show a dry-run plan first and require the feed ID typed before they run. Other consequential actions use a plain confirmation.
- **Probes and webhooks** go only to the configured hostname and the deployment's list. Private, loopback, and link-local addresses are blocked unless the deployment allows them.
- **Engine versions:** the last three downloader binaries are kept, with pin and rollback. Self-update is off by default.
- **Restores rehearse first** into a separate directory, verify checksums and schema, and apply only after the rehearsal passes. They still need the typed confirmation. A restore is refused unless free space is at least twice the backup's size.
- **Protection:** protected episodes are never removed by cleanup. An unpublish can be undone from the ledger.
- **Storage migration** copies first, verifies each file, and switches the backend only at the end. The source stays until an administrator confirms.
- **Revision snapshots** are kept 90 days, the same as history, so the Publication Inspector can compare any two.

Work packages

**6.1 Reason codes:** add a reason code for `page_size` exclusions, so the Ledger can show them (audit F5).

**6.2 Ledger:** the episode inventory with lifecycle and protection, the protect and unprotect actions, and manual unpublish with undo.

**6.3 Publication Inspector:** revision snapshots, comparison between any two, and targeted rebuilds. Authenticated probes run only to the allowed destinations.

**6.4 Media Archive:** storage inventory with checksums, cleanup with a dry-run plan, and the resumable local-to-S3 migration with verification.

**6.5 Recovery Vault:** encrypted management-state backups with manifests, the restore rehearsal, and the typed confirmation.

**6.6 Engine Room:** downloader version history, pin and rollback, self-update off by default, and the hook allow-list enforced in the UI and on the server.

**6.7 Destructive-action safeguards:** one shared dry-run and typed-confirmation flow, used by every destructive action in this phase.

Acceptance criteria

- A `page_size` exclusion appears in the Ledger with its reason code.
- A protected episode survives a cleanup run that would otherwise remove it. Unprotecting it restores normal cleanup.
- An unpublish removes the episode from the feed, and undo returns it, with its history intact.
- Two revisions can be compared, and a revision older than 90 days is removed by retention.
- A probe to a private address is refused with a typed error, unless the deployment allows it.
- A hook not on the allow-list cannot be selected in the UI, and the server rejects it too.
- A downloader version can be pinned and rolled back, and self-update stays off until enabled.
- A restore with a corrupted backup fails in the rehearsal, and the live data is unchanged.
- A restore with less than twice the backup's size in free space is refused, with a typed error that states the space needed.
- Storage migration resumes after an interruption, and the source is kept until confirmation.
- Each destructive action refuses to run without the dry-run plan and the typed feed ID.
- Backup encryption round-trip: a backup decrypts only with the operator key.
- `make test`, `golangci-lint run`, and `go fmt ./...` pass.

Risks and open items

- Storage migration needs real S3 or a compatible fixture. Tests use a mocked provider, so the resume behaviour is verified only against the mock.
- The user and group management screens are built in phase 3 (work package 3.6), in the current admin UI. Phase 6 moves them into the new shell with the rest of Control Room.

## Phase 7: notifications and feed retirement

Covers the handoff's Signal Desk and Sunset Desk. Depends on phase 2 (store, outbox), phase 3 (sign-in), phase 4 (shell), and phase 6 (destination restriction, Recovery Vault, typed confirmation).

Decisions

- **Webhooks only at launch.** Gotify, ntfy, Discord, email, and in-app are deferred, each as its own adapter ticket. Webhook destinations use the phase 6 restriction.
- **Fixed event types.** Rules pick from a fixed list, such as update failed, feed retired, or storage nearly full. Each rule filters by feed and severity. No expressions.
- **At-least-once delivery.** Up to 8 attempts with exponential backoff. Each attempt is recorded for 90 days. Every event carries a stable ID, so receivers can drop duplicates. The attempt count is a management setting with this default.
- **Incidents group events.** Repeated events for the same feed and type within one hour form one incident. The window is a management setting with this default. It closes on the next successful update, or when an administrator closes it.
- **Retire before delete.** Retirement stops updates and keeps the feed URL serving its last published state. Restore is possible. Deletion is a separate step that requires a Recovery Vault backup and typed confirmation.
- **Retiring the last feed** leaves the installation in the empty-install state from phase 2.
- **Retirement and in-flight runs.** Queued runs are cancelled. The active run finishes, then the feed's schedule is removed. Startup reconciles any feed whose state and schedule disagree.
- **Restore resumes, without backfill.** The schedule resumes with normal page-size limits. Nothing backfills automatically.

Work packages

**7.1 Events and rules:** the typed event catalogue, the event writer through the outbox, and the rule store with feed and severity filters. The rule builder in the Signal Desk uses the fixed list.

**7.2 Delivery:** the webhook adapter, retries with backoff, and per-attempt records with 90-day retention. Delivery uses the phase 6 destination check on every attempt.

**7.3 Incidents:** grouping by feed and type within one hour, automatic close on a successful update, and manual close.

**7.4 Retirement and restore:** the retired state, the cancellation of queued runs, schedule removal after the active run, and restore that resumes the schedule without backfill. The feed URL keeps serving its last published state.

**7.5 Deletion:** a Recovery Vault backup, a dry-run plan, and the typed feed ID, following phase 6's safeguards. Deletion is refused for a feed that is not retired.

**7.6 Reconciliation:** at startup, compare each feed's state with its schedule and fix any mismatch. Log each correction as an event.

Acceptance criteria

- An event of each fixed type reaches a configured webhook, with the same event ID on every retry.
- A receiver that fails is retried up to 8 times with growing gaps, and each attempt is recorded.
- A webhook to a private address is refused on every attempt, with a typed error.
- A rule filtered to one feed does not fire for another feed.
- Five update failures for one feed within an hour produce one incident. A successful update closes it.
- Retiring a feed cancels its queued runs, lets its active run finish, and removes its schedule. The feed URL still returns the last published state.
- Restoring a retired feed resumes its schedule and does not download a backlog in one run.
- Deleting a feed that is not retired is refused.
- Deleting a retired feed requires a backup, a dry-run plan, and the typed feed ID.
- After a crash mid-retirement, startup restores agreement between the feed's state and its schedule.
- Retiring the last feed leaves an installation that starts, warns, and serves the admin interface.
- `make test`, `golangci-lint run`, and `go fmt ./...` pass.

Risks and open items

- Delivery tests use a mocked receiver. No real third-party webhook service is called.
- The 8-attempt limit and the one-hour grouping window are defaults. They are not yet tested against real receiver outages.
- Email is deferred, so the Signal Desk shows webhook destinations only at launch. The handoff's destination list is wider and must be trimmed to match.

## Phase 8: release gates

The release gate. It checks the 29 scenarios in the handoff's `validation/acceptance-tests.md`, the design rubric, and sign-off. The handoff's scenarios were specified but not executed, so every one is run here for the first time.

Decisions

- **Browser tests use Playwright,** with axe-core for automated accessibility checks. Both run only at this gate. Manual keyboard and screen-reader checks are recorded alongside them.
- **The design score gate** uses the handoff's rubric: usability 20, visual 15, consistency 15, workflow 15, accessibility 10, responsive 10, backend compatibility 10, rendering 5. The threshold is 90. A passing score does not waive a critical security or data-integrity gate. The rubric is copied to `docs/design/rubric.md`, unchanged, and each release records its evidence per criterion.
- **Sign-off:** a written approval from the repo owner, recorded with name and date, and an independent security review of phases 3 and 6, before release. Nothing deploys without both.

The 29 scenarios, mapped to the phase that delivers each one

- Configuration: CFG-01 to CFG-04, SCH-01 (phase 2)
- Access: AUTH-01 to AUTH-03 (phase 3)
- Listener and catalogue: FEED-01, EP-01, EP-02, META-01, AUDIO-01, TRACE-01 (phases 4–5)
- Publication: PUB-01 (phase 6)
- Storage, backup, hooks: STORE-01, STORE-02, BACK-01, BACK-02, HOOK-01 (phase 6)
- Notifications and retirement: NOTIF-01, NOTIF-02, RET-01, RET-02 (phase 7)
- Operations, network, and UI: OPS-01, NET-01, UI-01, UI-02, A11Y-01 (phases 4 and 8)

Work packages

**8.1 Traceability:** a table that maps each of the 29 scenario IDs to its test name, its fixture, and its result. Each scenario is marked passed, failed, or deferred with a written reason.

**8.2 Browser suite:** Playwright tests for every workspace at 390, 768, 1024, and 1440 px, with no horizontal scroll at 390 and no duplicated headers.

**8.3 Accessibility:** axe-core on every workspace and every shared state, plus manual keyboard, screen-reader, contrast, reduced-motion, and zoom checks, recorded per workspace.

**8.4 Design scoring:** each workspace is scored against the rubric, with screenshots and the evidence for each criterion. Scores are recorded as they are. They are never raised to pass.

**8.5 Security review:** an independent review of phases 3 and 6, covering sign-in, sessions, route authorization, backups, probes, and hooks. Findings are fixed and re-tested.

**8.6 Migration and recovery rehearsal:** an end-to-end run of the configuration import, the store migration with rollback, a backup restore into an isolated directory, and a storage migration, all on fixtures.

**8.7 Release package:** release notes, deployment instructions, rollback instructions, the approval record, and the list of remaining limitations.

Acceptance criteria

- All 29 scenarios are mapped, and each is passed or deferred with a written reason. No critical scenario is deferred.
- Every workspace scores at least 90 against the rubric, with the evidence recorded.
- Every workspace passes axe-core with no violations, and the manual checks are recorded.
- The security review's findings are all fixed and re-tested, or accepted in writing by the repo owner.
- The rehearsal runs end to end on fixtures, and the rollback has been performed.
- The approval record names the maintainer, the date, and the revision released.
- `make test`, `golangci-lint run`, and `go fmt ./...` pass.

Risks and open items

- Real provider calls are not made, so provider-facing scenarios rely on mocks. The release notes must say so.
- The handoff's scenario list was not executed by its authors, so some scenarios may be harder to pass than the specification suggests. Deferrals are allowed only in writing, approved by the repo owner, and they cannot cover a critical scenario.
- The rubric weights come from the handoff. The repo copy is a commitment, and changing it later requires its own decision.

## Out of scope for this plan

- Production code outside the phases above.
- Deployment, production data changes, and live provider calls.
- Editing the handoff prototypes or creating a Figma source.
