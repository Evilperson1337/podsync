# Workflow contracts

| Workspace | Required behavior and acceptance intent |
|---|---|
| Publishing Studio | Show actual feed health, schedule, last runs, queues; distinguish expected skip from failure; contextual links preserve IDs. |
| Library / podcast / episode | Authorized catalog, square art, search, episode inventory, persistent playback, progress, subscription center; never expose administrative evidence as show notes. |
| Add Feed | Source discovery/validation, settings, filters, schedule, metadata, processing, review; unique stable ID; empty inventory until discovery. |
| Feed Configuration | Effective/raw values, cron/interval precedence, format/quality/custom args, filtering, retention, metadata, SponsorBlock, hooks and inheritance; revision-aware save and dynamic scheduling. |
| Metadata Studio | Editorial Proof plus live listener preview; field-level provenance, manual override persistence, reset to automatic, stable GUID; propagate to RSS and listener views. |
| Cutting Room | SponsorBlock categories and outcome distinctions; signature capture/preview, ordered rules, profiles; targeted reprocessing; preserve published original until replacement verified. |
| Activity | Durable decision trace, execution IDs, reason codes, actual historical config and dependency versions; correlate retries, filters, hooks, processing and publication. |
| Control Room / onboarding | Empty installation/bootstrap, safe TOML migration, users/groups, local/OIDC auth, credential vault, deployment-owned settings and diagnostics, account/subscription workflows. |
| Episode Ledger | Persistent known inventory; separate publication/media/processing/retention dimensions; exclusions and missing media are findings, not existing lifecycle enums. Missing episode URL investigation, protection, targeted recovery, bulk impact preview. |
| Publication Inspector | RSS/OPML structured and raw inspection, ordering provenance, revision comparison, validation, scoped delivery probes; never infer client synchronization from server health. |
| Media Archive | Local/S3-aware reporting, references and integrity, existence/size vs checksum vs decode, cleanup dry run with atomic eligibility revalidation, copy/verify/switch migration and rollback. |
| Recovery Vault | Versioned manifests, scopes, encrypted destinations, independent failure domains, created vs integrity verified vs rehearsed vs validated; isolated restore disables hooks/downloads/notifications; explicit production cutover. |
| Engine Room | Binary ownership, version/update/pin/rollback, ordered token arguments and per-feed hooks; restricted execution, sanitized diagnostics, historical effective settings. |
| Signal Desk | Typed events, multiple conditions/destinations, feed-specific precedence, conflict detection before save, severity vs urgency, deduplication, aggregation, cooldown, quiet hours, incident recovery, retry queue independent of processing. Critical fallback policy required. |
| Sunset Desk | Pause/resume, archive, unpublish/republish independent; retire configuration without deleting history/media; restore paused and unpublished; deletion after reference/protection/active-job/recovery checks, typed confirmation and audit. Preserve feed identifiers and OPML preference. |
| Shared states | Centralized auth, capabilities, connection, revisions, draft policy, job tracking and feedback. |

## Lifecycle invariants
Existing episode statuses include new/planned/downloading/processing/stored/published/error/cleaned and legacy downloaded. Do not convert display findings into persisted statuses without migration. Preserve discovery history and original metadata during retention. Protect media until explicit eligible cleanup; no direct deletion of shared objects. Publication status and synchronization are independent. Retired feeds are restorable; permanent deletion is terminal in normal administration; preserve minimal audit record and reserve identity. Archive freezes automatic retention cleanup. Explicit cutover/rollback for migration and restore; original retained until separately approved retirement. Do not equate unpublish with deletion, or a queued operation with completion.

## Cross-workspace workflows
Create → configuration → studio → library; listener library → podcast → episode → persistent player; failed download → activity → engine room → retry; missing episode → ledger → publication → storage; metadata edit → RSS + listener; audio processing → feed settings → trace; signal rule → simulator → delivery history; recovery vault → storage → publication; retire → catalog + RSS + storage; conflict → rebase → save. Each route carries canonical resource identifiers and authoritative permission checks.
