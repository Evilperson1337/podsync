# Podsync configuration and backend parity audit

Design consolidation / source snapshot audit / 2026-12-01

## Scope and evidence
Source: supplied `podsync-main.zip` and `config(1).toml`. Configuration values and credentials intentionally omitted. Reviewed Go configuration structs, defaulting/validation, scheduling, episode state, matching, cleanup, signatures and HTTP server; inspected relevant approved HTML control definitions (Feed Configuration V3, Control Room V3, Add Feed V2, Engine Room V3, Cutting Room V3, Media Archive V3, Metadata V4 and Onboarding V3). This is a static audit, not execution of the Go application or a complete browser control test. Status describes design representation, not working backend integration. `Control` = explicit prototype field or editor; `Partial` = related design but completeness unverified; `Gap` = no explicit control found in inspected editors; `Alias` = compatibility/import handling required, not separate everyday UI. All mappings are intended destinations; aliases count as distinct accepted paths, not additional unique settings.

## Matrix

| Configuration path | Intended owner | Status | Contract / caveat | Present in supplied TOML (any feed) |
|---|---|---|---|---|
| `server.hostname` | Control Room / Service identity | Control | Deployment change; verify external URL and restart requirements. | Yes |
| `server.port` | Control Room / Service identity | Control | Deployment change; verify external URL and restart requirements. | Yes |
| `server.bind_address` | Control Room / Deployment details | Gap | Read-only effective values or deployment-managed editor; no secret key contents. | No |
| `server.tls` | Control Room / Deployment details | Gap | Read-only effective values or deployment-managed editor; no secret key contents. | No |
| `server.certificate_path` | Control Room / Deployment details | Gap | Read-only effective values or deployment-managed editor; no secret key contents. | No |
| `server.key_file_path` | Control Room / Deployment details | Gap | Read-only effective values or deployment-managed editor; no secret key contents. | No |
| `server.path` | Control Room / Deployment details | Gap | Read-only effective values or deployment-managed editor; no secret key contents. | No |
| `server.web_ui` | Control Room / Deployment details | Gap | Read-only effective values or deployment-managed editor; no secret key contents. | Yes |
| `server.debug_endpoints` | Control Room / Deployment details | Gap | Read-only effective values or deployment-managed editor; no secret key contents. | No |
| `server.data_dir` | Onboarding / Migration | Alias | Deprecated; use storage.local.data_dir if unset. | No |
| `storage.type` | Control Room / Media storage | Control | Migration, not ordinary save. | Yes |
| `storage.local.data_dir` | Control Room / Media storage | Control | Mount path and migration validation. | Yes |
| `storage.s3.endpoint_url` | Media Archive / Migration | Partial | Destination fields not an authoritative active configuration editor. | No |
| `storage.s3.region` | Media Archive / Migration | Partial | Destination fields not an authoritative active configuration editor. | No |
| `storage.s3.bucket` | Media Archive / Migration | Partial | Ensure independent fields and preserve prefix exactly. | No |
| `storage.s3.prefix` | Media Archive / Migration | Partial | Ensure independent fields and preserve prefix exactly. | No |
| `database.dir` | Control Room / Database | Gap | Deployment-owned; restart and coordinated backup. | No |
| `database.badger.truncate` | Control Room / Database | Gap | Advanced startup configuration; truncate is not routine repair. | Yes |
| `database.badger.file_io` | Control Room / Database | Gap | Advanced startup configuration; truncate is not routine repair. | Yes |
| `log.filename` | Control Room / Application logs | Control | Rotation defaults apply when filename supplied. | No |
| `log.max_size` | Control Room / Application logs | Control | Rotation defaults apply when filename supplied. | No |
| `log.max_backups` | Control Room / Application logs | Control | Rotation defaults apply when filename supplied. | No |
| `log.max_age` | Control Room / Application logs | Control | Rotation defaults apply when filename supplied. | No |
| `log.compress` | Control Room / Application logs | Control | Rotation defaults apply when filename supplied. | No |
| `log.debug` | Control Room / Application logs | Control | Rotation defaults apply when filename supplied. | Yes |
| `downloader.self_update` | Engine Room / Dependencies | Control | Timeout minutes; custom binary disables built-in update. | Yes |
| `downloader.timeout` | Engine Room / Dependencies | Control | Timeout minutes; custom binary disables built-in update. | Yes |
| `downloader.custom_binary` | Engine Room / Dependencies | Control | Timeout minutes; custom binary disables built-in update. | No |
| `signatures.root_dir` | Control Room / Audio assets | Control | Environment fallback PODSYNC_SIGNATURES_DIR when root unset. | No |
| `cleanup.keep_last` | Control Room / Publication defaults | Control | Inherited only if feed clean is nil; zero disables cleanup. | Yes |
| `tokens.youtube` | Control Room / Vault | Partial | Support string or list and environment override; verify each provider slot and rotation. | Yes |
| `tokens.vimeo` | Control Room / Vault | Partial | Support string or list and environment override; verify each provider slot and rotation. | No |
| `tokens.soundcloud` | Control Room / Vault | Partial | Support string or list and environment override; verify each provider slot and rotation. | No |
| `tokens.twitch` | Control Room / Vault | Partial | Support string or list and environment override; verify each provider slot and rotation. | No |
| `tokens.rumble` | Control Room / Vault | Partial | Support string or list and environment override; verify each provider slot and rotation. | No |
| `feeds.<id>.url` | Feed Configuration / Source & output | Control | Preserve ID as map key; page_size also caps downloads per run. | Yes |
| `feeds.<id>.page_size` | Feed Configuration / Source & output | Control | Preserve ID as map key; page_size also caps downloads per run. | Yes |
| `feeds.<id>.quality` | Feed Configuration / Source & output | Control | Preserve ID as map key; page_size also caps downloads per run. | Yes |
| `feeds.<id>.max_height` | Feed Configuration / Source & output | Control | Preserve ID as map key; page_size also caps downloads per run. | Yes |
| `feeds.<id>.format` | Feed Configuration / Source & output | Control | Preserve ID as map key; page_size also caps downloads per run. | Yes |
| `feeds.<id>.playlist_sort` | Feed Configuration / Source & output | Control | Preserve ID as map key; page_size also caps downloads per run. | Yes |
| `feeds.<id>.custom_format.youtube_dl_format` | Feed Configuration / Source & output | Control | Both required when format=custom. | No |
| `feeds.<id>.custom_format.extension` | Feed Configuration / Source & output | Control | Both required when format=custom. | No |
| `feeds.<id>.update_period` | Feed Configuration / Schedule & retention | Control | Nonempty cron takes precedence; otherwise @every duration. | Yes |
| `feeds.<id>.cron_schedule` | Feed Configuration / Schedule & retention | Control | Nonempty cron takes precedence; otherwise @every duration. | Yes |
| `feeds.<id>.clean.keep_last` | Feed Configuration / Schedule & retention | Control | Distinguish missing table, zero and positive limit. | Yes |
| `feeds.<id>.filters.title` | Feed Configuration / Filters | Control | Duration seconds; age days; preserve matching semantics. | No |
| `feeds.<id>.filters.not_title` | Feed Configuration / Filters | Control | Duration seconds; age days; preserve matching semantics. | No |
| `feeds.<id>.filters.description` | Feed Configuration / Filters | Control | Duration seconds; age days; preserve matching semantics. | No |
| `feeds.<id>.filters.not_description` | Feed Configuration / Filters | Control | Duration seconds; age days; preserve matching semantics. | No |
| `feeds.<id>.filters.min_duration` | Feed Configuration / Filters | Control | Duration seconds; age days; preserve matching semantics. | Yes |
| `feeds.<id>.filters.max_duration` | Feed Configuration / Filters | Control | Duration seconds; age days; preserve matching semantics. | No |
| `feeds.<id>.filters.min_age` | Feed Configuration / Filters | Control | Duration seconds; age days; preserve matching semantics. | No |
| `feeds.<id>.filters.max_age` | Feed Configuration / Filters | Control | Duration seconds; age days; preserve matching semantics. | No |
| `feeds.<id>.custom.title` | Feed Configuration / Metadata | Control | Preserve casing; validate RSS URL HTTP(S). | Yes |
| `feeds.<id>.custom.author` | Feed Configuration / Metadata | Control | Preserve casing; validate RSS URL HTTP(S). | Yes |
| `feeds.<id>.custom.description` | Feed Configuration / Metadata | Control | Preserve casing; validate RSS URL HTTP(S). | Yes |
| `feeds.<id>.custom.cover_art` | Feed Configuration / Metadata | Control | Preserve casing; validate RSS URL HTTP(S). | Yes |
| `feeds.<id>.custom.cover_art_quality` | Feed Configuration / Metadata | Control | Preserve casing; validate RSS URL HTTP(S). | Yes |
| `feeds.<id>.custom.category` | Feed Configuration / Metadata | Control | Preserve casing; validate RSS URL HTTP(S). | Yes |
| `feeds.<id>.custom.subcategories` | Feed Configuration / Metadata | Control | Preserve casing; validate RSS URL HTTP(S). | Yes |
| `feeds.<id>.custom.lang` | Feed Configuration / Metadata | Control | Preserve casing; validate RSS URL HTTP(S). | Yes |
| `feeds.<id>.custom.explicit` | Feed Configuration / Metadata | Control | Preserve casing; validate RSS URL HTTP(S). | Yes |
| `feeds.<id>.custom.ownerName` | Feed Configuration / Metadata | Control | Preserve casing; validate RSS URL HTTP(S). | Yes |
| `feeds.<id>.custom.ownerEmail` | Feed Configuration / Metadata | Control | Preserve casing; validate RSS URL HTTP(S). | No |
| `feeds.<id>.custom.link` | Feed Configuration / Metadata | Control | Preserve casing; validate RSS URL HTTP(S). | No |
| `feeds.<id>.custom.rss_metadata_url` | Feed Configuration / Metadata | Control | Preserve casing; validate RSS URL HTTP(S). | Yes |
| `feeds.<id>.custom.sponsorBlockEnabled` | Feed Configuration / Processing; Cutting Room | Control | Legacy flat syntax; normalize carefully. | Yes |
| `feeds.<id>.custom.sponsorBlockCategories` | Feed Configuration / Processing; Cutting Room | Control | Legacy flat syntax; normalize carefully. | Yes |
| `feeds.<id>.custom.sponsorblock.enabled` | Feed Configuration / Processing | Alias | Nested precedence if enabled true or categories non-nil. | No |
| `feeds.<id>.custom.sponsorblock.categories` | Feed Configuration / Processing | Alias | Nested precedence if enabled true or categories non-nil. | No |
| `feeds.<id>.feed_custom.title` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.author` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.description` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.cover_art` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.cover_art_quality` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.category` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.subcategories` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.lang` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.explicit` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.ownerName` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.ownerEmail` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.link` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.rss_metadata_url` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.sponsorBlockEnabled` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.sponsorBlockCategories` | Onboarding / Import normalization | Alias | Alias merges non-zero fields, not presence; explicit false risk. | No |
| `feeds.<id>.feed_custom.sponsorblock.enabled` | Onboarding / Import normalization | Alias | Normalize preserving effective legacy behavior and raw source. | No |
| `feeds.<id>.feed_custom.sponsorblock.categories` | Onboarding / Import normalization | Alias | Normalize preserving effective legacy behavior and raw source. | No |
| `feeds.<id>.opml` | Feed Configuration / Publishing & access | Control | Indexing and OPML are not authentication. | Yes |
| `feeds.<id>.private_feed` | Feed Configuration / Publishing & access | Control | Indexing and OPML are not authentication. | Yes |
| `feeds.<id>.youtube_dl_args` | Engine Room / Arguments | Control | Ordered token array, not shell string. | No |
| `feeds.<id>.post_episode_download[].command` | Engine Room / Hooks | Control | Ordered hooks, restricted execution; timeout seconds. | No |
| `feeds.<id>.post_episode_download[].shell` | Engine Room / Hooks | Control | Ordered hooks, restricted execution; timeout seconds. | No |
| `feeds.<id>.post_episode_download[].timeout` | Engine Room / Hooks | Control | Ordered hooks, restricted execution; timeout seconds. | No |
| `feeds.<id>.on_episode_download_error[].command` | Engine Room / Hooks | Control | Ordered hooks, restricted execution; timeout seconds. | No |
| `feeds.<id>.on_episode_download_error[].shell` | Engine Room / Hooks | Control | Ordered hooks, restricted execution; timeout seconds. | No |
| `feeds.<id>.on_episode_download_error[].timeout` | Engine Room / Hooks | Control | Ordered hooks, restricted execution; timeout seconds. | No |

Matrix: 97 path patterns; 58 Control, 10 Gap, 20 Alias, 9 Partial. Supplied TOML: 15 feeds; 37 distinct normalized leaf paths; 0 unmatched: none.

## Separate JSON signature schema
`services/update/signature_rules.go`: `rules[].file`, `rules[].action`, `rules[].pre`, `rules[].post`. Actions `cut_before`, `cut_after`, `remove_segment`. Map to Cutting Room; retain asset files and ordered rule arrays. `services/update/signature_trim.go` reads `<root>/<feed ID>/signatures/rules.json`. Capture UI and reusable profiles are new features, not existing API capabilities.

## Backend parity and implementation register

| Approved area / related artifact | Existing substrate | Required additions or correction |
|---|---|---|
| Publishing Studio / publishing-v3 | Feed model, scheduler, run/publication summaries | Management API, dynamic schedules, job control and shared resource IDs |
| Library / library-v3; Details / details-v2; Episode / episode-v2 | RSS, stored media, feed/episode records | Authenticated catalog, listening history, playback progress, queue and permissions |
| Add Feed / add-feed-v2; Feed Configuration / feed-config-v3 | TOML loader, defaults, validation | Transactional configuration writes, validation parity, revision checks, dynamic activation |
| Metadata / metadata-v4 | RSS overlay, metadata and order provenance | Durable manual overrides and review decisions; prevent subsequent synchronization overwriting approved edits |
| Cutting Room / audio-v3 | Signature rules, FFmpeg, SponsorBlock | Capture, preview jobs, reusable profiles, explicit reprocessing |
| Activity / activity-v3 | Latest episode decisions, execution IDs, health summaries | Append-only execution timeline, historical config/dependency snapshots, durable diagnostic events |
| Control Room / admin-v3; Onboarding / onboarding-v3 | Static server and token config | Users, groups, OIDC/local login, secret vault, migration, scoped revocable RSS credentials; empty installation support |
| Episode Ledger / ledger-v3 | Lifecycle enum, latest decision fields | Durable discovery inventory, protection, recovery, manual unpublish, bulk checks |
| Publication Inspector / publication-v3 | RSS/OPML generation and publication summaries | Revision snapshots, authenticated HTTP probes, validation, targeted rebuilds |
| Media Archive / storage-v3 | Local/S3 storage, size and delete, staged publication | Inventory scans, checksums, safe cleanup and resumable migration |
| Recovery Vault / backup-v3 | Badger storage and external configuration/assets | Coordinated backups, manifests, encryption, isolated rehearsal, rollback |
| Engine Room / engine-v3 | Downloader arguments, binary settings, self-update, hooks | Version history, pin/rollback, restricted hooks and tests, sanitized evidence |
| Signal Desk / notifications-v3 | Structured observability | Typed events, rule engine, queues, delivery adapters and incident recovery |
| Sunset Desk / retirement-v3 | Retention, indexing, OPML settings | Independent lifecycle, scheduling and access policies, restoration, safe deletion |
| Shared states / states-v4 | Health HTTP response | Central auth/capability state, typed errors, revisions, operation status, accessible feedback |

## Critical findings and decisions required for implementation
1. `cmd/podsync/config.go`: initial validation requires at least one feed. Empty onboarding and last-feed retirement need an explicit bootstrap/empty mode.
2. `cmd/podsync/main.go`: schedules registered at startup, explicit cron overrides interval. Dynamic registration/removal must be synchronized with in-flight work; timezone is not an existing per-feed configuration field.
3. `cmd/podsync/config.go`: default format video, quality high, page size 50, update interval 6h, playlist asc. Do not silently change defaults to audio when importing. Preserve original field presence separately from effective values.
4. `mergeFeedCustom` and `SponsorBlockConfig`: nonzero alias merge and nested precedence can lose explicit false or empty overrides. Import raw and effective state, canonicalize only with preview, test round trips.
5. `services/update/updater.go`: cleanup sorts publishable episodes by date and deletes media beyond keep_last; sets status cleaned and blanks title/description. Preserve history separately before introducing durable ledger and retention protection. Discovery also removes absent pending cache records; page-size exclusions currently log rather than persist a dedicated reason. Do not promise complete historic inventory from current database.
6. `services/update/updater.go`: filter decisions update latest decision fields, not separate excluded lifecycle enum. Missing media integrity is a separate observation. Metadata sync overwrites several current fields, so manual overrides need a distinct persistence layer.
7. `services/web/server.go`: file server plus /health and optional /debug/vars; no management or authorization routes in inspected server. `private_feed` only controls indexing. Access control must include RSS, OPML, enclosures and storage/proxy routes; S3 direct access must not bypass policy. Preserve URLs/GUIDs on migration.
8. `pkg/feed/hooks.go`: executable command configuration is privileged; direct/shell semantics and environment inheritance require server policy. No arbitrary executable path or flags from unprivileged UI. Argument previews do not prove safety.
9. Deployment settings (listen/TLS/path/storage/DB/log ownership) need effective configuration provenance, restart or migration semantics, and read-only presentation when externally owned. Environment token variables replace TOML token lists; never copy credentials into prototype fixtures or diagnostic exports.
10. Proposed architecture: retain Badger episode data initially, introduce versioned management state (SQLite candidate), define one authoritative owner per field and coordinated migration/rollback. Avoid concurrent TOML and database writers.

## Release gates
- Import fixture: all 15 feeds preserved, effective settings compared field-by-field, original aliases and unknown keys retained or explicitly rejected; secrets redacted; no writes to production.
- Configuration tests: absent vs false/zero/empty, aliases, nested SponsorBlock, cron precedence, global cleanup inheritance, all format/provider options, hook arrays, environment overrides.
- Backend tests: dynamic scheduler, atomic publication, authorization across all media routes, lifecycle transitions, cleanup safety, idempotent operations, revision conflicts and recovery.
- Unified UI: canonical feed/episode IDs, single settings owner, links between workspaces, session and playback continuity, accessibility, mobile, and all 16 shared states.
- Scope limitation: no Go tests, live provider calls, browser regression, independent agent reviews or deployed configuration changes were performed during this audit. Exact UI control coverage outside the inspected configuration editors remains to be verified during integration; this report is not certification of complete functionality.
