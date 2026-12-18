# Proposed production architecture and API

## Boundaries and persistence
Retain Go scheduler, downloader, media processing, RSS/OPML publisher, Badger episode data and local/S3 storage initially. Add an authenticated management service, versioned management state (SQLite candidate, not final decision), typed job/event system, and production-native frontend components. Do not use embedded prototype iframes as the production architecture. Validate the repo's existing frontend stack and deployment constraints before choosing dependencies. One authoritative owner per field; TOML becomes deployment/bootstrap/import-export input, not a competing live writer. Preserve raw presence/aliases and effective settings. Use coordinated transaction/outbox or reconciliation across database boundaries; avoid pretending separate stores share ACID transactions.

Proposed entities: Feed(id, source, lifecycle, sync policy, retention policy, publication policy, revision); Episode(feedID, stable ID, GUID, source/imported metadata, manual overrides, order provenance, lifecycle, protection); MediaObject(storage ID, object key, size, checksum, references, verification); PublicationRevision(feedID, revision, membership, document hash, created time); Execution(id, feedID, episodeID, config/dependency revisions, decisions); Operation(id, kind, subject, status, progress, idempotency key, attempts, result); User, Group, Membership, ResourceGrant, SubscriptionCredential(hash/revocation/scope), PlaybackState, SecretReference, BackupManifest, Destination, EventRule, Event, Incident, DeliveryAttempt, AuditRecord. These are candidate schema contracts, not SQL migrations. Use existing provider IDs and episode GUID semantics; never rekey existing subscribers casually. Preserve historical records even when media is cleaned.

## Proposed API surface (names illustrative)
| Method/path | Contract |
|---|---|
| GET /api/v1/session | Identity and effective capabilities; never return secrets |
| GET /api/v1/health | Typed capability health and maintenance state; restrict detail |
| GET /api/v1/feeds | Permission-filtered catalog, stable IDs, paging |
| POST /api/v1/feeds | Validate and create; idempotency; optional discovery job |
| GET/PATCH /api/v1/feeds/{id}/config | Raw/effective/provenance, revision precondition, validation |
| POST /api/v1/feeds/{id}/lifecycle-actions | Validated transition and impact preview |
| GET /api/v1/feeds/{id}/episodes | Filterable inventory with lifecycle and independent evidence |
| PATCH /api/v1/episodes/{id}/metadata | Field-level override, revision precondition |
| POST /api/v1/episodes/{id}/actions | Targeted recovery, verify, protection, publication management |
| GET /api/v1/executions/{id} | Sanitized historical decision trace |
| GET /api/v1/feeds/{id}/publications | Revisions, GUID membership, validation evidence |
| POST /api/v1/publication-checks | Safe scoped HTTP/metadata diagnostics |
| POST /api/v1/storage/scans | Verification scope/depth, operation ID |
| POST /api/v1/storage/cleanup-plans | Candidate impact and revision; confirm with revalidation |
| POST /api/v1/storage/migrations | Preflight, staged copy, verification, cutover, rollback |
| GET/POST /api/v1/backups | Manifest inventory and backup requests |
| POST /api/v1/restores | Compatibility, isolated rehearsal, explicit cutover |
| GET/PATCH /api/v1/dependencies | Effective binaries, ownership, policy |
| GET/PATCH /api/v1/feeds/{id}/hooks | Ordered authorized hooks, revisions |
| GET/POST/PATCH /api/v1/notification-rules | Typed rules, validation and conflict checks |
| POST /api/v1/notification-simulations | Explain matching and suppression, no delivery |
| GET /api/v1/operations | Scoped job status/history; polling or event stream |
| POST /api/v1/operations/{id}/cancel | Only when safe, acknowledge cancellation request |
| POST /api/v1/operations/{id}/retry | New attempt linked to original |
| GET/PATCH /api/v1/me/playback | User-specific progress, queue |
| POST /api/v1/me/subscriptions | Scoped revocable RSS credentials |

Use explicit response schemas; 202 accepted with operation ID, not completion; 409/412 revision conflict with authorized comparison; 401/403 distinct; 503 typed unavailable or maintenance; validation errors field-level; correlation ID on failures. Use idempotency keys for writes/retries and reconcile unknown write outcomes. Do not log credentials or raw sensitive arguments. Paginate inventories. Verify resource IDs and permissions on every request, including server-sent events.

## Authentication and deployment
Local login and OIDC/Keycloak support; validate issuer/audience/signature/nonce/state and secure cookie sessions, CSRF protection on writes, rate limiting, bootstrap/recovery admin, explicit group mappings with least privilege. Proposed roles administrator and listener with resource-scoped permissions; refine delegated editing if needed, never imply frontend hiding is security. Access control must cover RSS, OPML, enclosures, artwork, diagnostics and storage/proxy paths. Revocable scoped RSS credentials must support podcast clients and avoid log/referrer leaks. Prevent S3 bypass. Preserve existing feed URLs and GUIDs where possible; explicitly plan any access migration. Treat `private_feed` as indexing preference, not authorization. Reverse proxy compatibility and deployment ownership are required; do not expose unrestricted executable settings or diagnostic URLs. Use SSRF protection and network policy for probes/webhooks; restrict hook executable/shell mode and inherited environment. Store secrets outside ordinary configuration exports.
