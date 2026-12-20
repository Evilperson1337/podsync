---
label: wayfinder:map
---

# Podsync UI redesign: implementation plan

## Destination

A phased implementation plan, kept in this repo, that a coding agent can execute to incorporate the Unified V6 redesign (`design/ui-redesign/`) into the Podsync Go fork. The plan (`docs/wayfinder/PLAN.md`) is detailed for all eight phases. No production code, migrations, data changes, or deployment happen in this effort.

## Notes

- Domain: Podsync converts YouTube, Vimeo, and SoundCloud sources into podcast feeds.
- Reference material: `design/ui-redesign/README.md`, `specifications/implementation-roadmap.md`, `specifications/configuration-parity-audit.md`, `specifications/architecture-and-api.md`.
- Baseline: branch `admin-ui`, working tree as it stands. Record the revision when phase 1 starts, and flag any step that depends on the uncommitted paths.
- Preserve feed IDs, episode GUIDs, subscriber feed URLs, existing media, and effective configuration defaults.
- Skills: `grilling` and `domain-modeling` for HITL tickets. `GLOSSARY.md` holds the settled configuration, access, and storage terms.
- Tickets are local markdown files under `docs/wayfinder/tickets/`.
- The design rubric is copied to `docs/design/rubric.md`.

## Decisions so far

Foundations

- [0001 Destination](tickets/0001-destination.md): plan, not build
- [0002 Plan scope](tickets/0002-plan-scope.md): detailed phase by phase; later extended to all eight phases
- [0003 Map location](tickets/0003-map-location.md): local markdown under `docs/wayfinder/`
- [0004 Baseline](tickets/0004-baseline.md): the `admin-ui` working tree as it stands
- [0005 Management database evidence](tickets/0005-management-database.md): Badger has no cross-store transactions or migrations; SQLite needs the pure-Go `modernc` driver because releases build with CGO off
- [0006 Frontend stack constraints](tickets/0006-frontend-stack.md): the admin UI is go:embed-served, with no JS toolchain and no frontend steps in the build or CI
- [0007 Parity audit reconciliation](tickets/0007-parity-audit-reconciliation.md): the audit's core paths still match the code, but at least 15 new path patterns are missing from it
- [0010 Parity second pass](tickets/0010-parity-second-pass.md): the Audiobookshelf keys are `podcast_root` and `directory`; audit findings F2–F9 checked
- [0008 Configuration state ownership](tickets/0008-configuration-ownership.md): three tiers with one owner each. Deployment settings are read-only in the UI, secrets are references only, and management settings live in the store after a one-time TOML seed
- [0011 Management database choice](tickets/0011-management-database-choice.md): SQLite via the pure-Go `modernc` driver for management state only, behind a durability gate on all release platforms. Episodes stay in Badger
- [0012 Frontend stack choice](tickets/0012-frontend-stack-choice.md): no build step, native ES modules and light-DOM custom elements, vendored libraries only, migration one workspace at a time
- [0009 Launch authentication](tickets/0009-launch-auth.md): local accounts and OIDC at launch, with a local recovery administrator. Installation-wide administrator and listener roles. Secure cookie sessions with timeouts

Phase 3 (access control)

- [0013 Phase 3 access control](tickets/0013-phase-3-access-control.md): feed, OPML, enclosure, and artwork reads are public. Changes need sign-in. No subscriber credentials. Enclosures redirect to presigned S3 URLs
- [0014 Phase 3 details](tickets/0014-phase-3-details.md): `go-oidc/v3`, local login limits of 5 failures per account and 20 per address in 15 minutes, and the trusted-proxy rule for client addresses

Phase 4 (frontend shell)

- [0015 Phase 4 decisions](tickets/0015-phase-4-decisions.md): workspace mapping, one shell and one state contract, the exact component list, history routes, the persistent player, the listener UI on the web server, shared sessions, and polling for operations

Phase 5 (editorial, audio, decision trace)

- [0016 Phase 5 decisions](tickets/0016-phase-5-decisions.md): manual overrides as a layer, per-field review, 90-day history, persisted signature jobs, explicit reprocessing, copied profiles, one-episode recovery, and local-only capture

Phase 6 (operations)

- [0017 Phase 6 decisions](tickets/0017-phase-6-decisions.md): backups with an operator-held key, typed confirmation for destructive actions, probe destinations restricted, three engine versions, rehearsed restores, protected episodes, copy-then-switch storage migration, and 90-day revision snapshots

Phase 7 (notifications and retirement)

- [0018 Phase 7 decisions](tickets/0018-phase-7-decisions.md): webhooks only, fixed event types, at-least-once delivery with 8 attempts, incidents grouped per hour, retire before delete, restore without backfill, and reconciliation at startup

Phase 8 (release gates)

- [0019 Phase 8 decisions](tickets/0019-phase-8-decisions.md): Playwright and axe-core at the gate, the handoff's rubric with a 90 threshold, sign-off by the repo owner, an independent security review of phases 3 and 6, and the 29 handoff scenarios as the gate list

Launch settlements

- [0020 Launch settlements](tickets/0020-launch-settlements.md): webhooks only at launch; rehearsal refused below twice the backup size; 19 workspaces is the scope; the repo owner signs off; webhook retries and incident window are management-setting defaults; the rubric is copied to `docs/design/rubric.md`

## Not yet specified

Nothing is open for the plan. The items below are work for the implementation stage.

- Phase 2 task: the `modernc` SQLite durability test on Linux, Windows, macOS, and arm. A failure triggers the Badger fallback.
- Test tooling: Playwright and axe-core run at the phase 8 gate, against fixtures and mocked providers.
- Real-world checks: the webhook retry count and incident window are defaults, not yet tested against real receiver outages.

## Out of scope

- Writing production code, SQL migrations, or changing deployed data or configuration. The plan stops before implementation.
- Deploying anything, or running hooks against real providers.
- Editing the handoff prototypes or creating a Figma source.
