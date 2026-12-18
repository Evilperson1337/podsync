---
id: P6-5
title: Encrypted backups, restore rehearsal, and disk-space check
phase: 6
status: closed
assignee: unassigned
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 6, work package 6.5
---

## Goal

Make backups restorable and restores safe, as decided in `0017` and `0020`.

## Acceptance criteria

- Backups hold the management store, the import records, and a checksum manifest of media. They are encrypted with an operator key held outside the store.
- A backup decrypts only with the operator key.
- Every restore runs a rehearsal into a separate directory, verifies checksums and schema, and applies only after the rehearsal passes.
- A corrupted backup fails in the rehearsal, and the live data is unchanged.
- A restore with less than twice the backup's size in free space is refused, with a typed error that states the space needed.

## Result

- `pkg/recovery.Vault` owns one private (`0700`) directory set by the deployment-owned `[recovery]` section: `directory`, the operator's age X25519 `recipient`, and an optional `identity_file`. Configuration refuses a vault or identity inside media storage, an identity inside the vault, and a management database inside the vault. The private key is read only by a rehearsal and is never stored or accepted over HTTP.
- A backup is an age-encrypted, uncompressed tar of `manifest.json` and `management.sqlite`. The database is a `VACUUM INTO` snapshot of the management store, so import records, users, settings and history are included; the snapshot must pass `mgmtstore.ValidateSnapshot` before it is encrypted. The manifest records the database's size and SHA-256 and the name, size and SHA-256 of every media object. Media bytes and the episode database are not included.
- A rehearsal checks free space first and refuses with `recovery.SpaceError` when the vault has less than twice the backup's size free. It then decrypts into a new `rehearsal-*` directory and verifies the whole encrypted stream, the archive layout, the database checksum, SQLite integrity and foreign keys, the exact schema for the recorded version, and the media checksums against live storage. It writes no live data. A failure removes everything it decrypted; a pass keeps only `report.json`. `RemoveAbandoned` deletes what an interrupted backup or rehearsal left, at server start and before a CLI backup.
- `Vault.Restore` applies a backup only after its own fresh rehearsal passes, and keeps the replaced database and WAL files beside it with a `.pre-restore-<time>` suffix. **Decision:** nothing calls it yet. Decision `0017` puts a dry-run plan and the typed confirmation before every restore, and that flow is P6-7, so neither the CLI nor the API can apply a restore. P6-7 wires `Restore` behind its confirmation. `docs/admin.md` gives the manual restore steps until then. **Wired in P6-7:** `Restore` now takes a swap and is called by `POST /api/v1/recovery/backups/{id}/restore` behind the restore plan (the latest passing rehearsal), its token and `restore <backup ID>` typed; the running store is closed only while the file is swapped (`Store.Replace`).
- CLI: `--backup` (Podsync stopped; the episode database lock enforces it) and `--rehearse-backup <id>` (opens no database, so it may run beside a server). A space refusal is printed as the typed `insufficient_storage` JSON error with `required_bytes` and `available_bytes`.
- Admin API, administrator-only: `GET /api/v1/recovery`, `POST /api/v1/recovery/backups`, and `POST /api/v1/recovery/backups/{id}/rehearse`. Backups and rehearsals run as tracked operations, one at a time; a different vault request while one runs gets `409`. The space refusal is `507` with the new `apierror.KindInsufficientStorage`. There is no workspace in the new interface yet.
- Tests: `pkg/recovery` covers the round trip, wrong-key refusal (mismatched identity and a re-keyed vault), corrupted and truncated backups with a byte-for-byte check of the live database and media, whole-stream authentication, schema and checksum mismatches, the space refusal and its message, apply only after a passing rehearsal, and abandoned-file cleanup. `cmd/podsync` runs the CLI end to end; `services/admin` covers the routes, the typed `507`, the `409` and listener refusal, and `TestEveryAdminRouteIsAuthorized` runs with a vault configured. The built binary was checked with a scratch installation: backup, a passing rehearsal and a corrupted-backup rehearsal from the CLI, then backup and rehearsal through the API, with live files unchanged by hash.
- The parity goldens gained the empty `Recovery` section, the only change in them, because `Config` gained the field.
- `docs/implementation/P6-5-recovery-vault.md` was a working plan, not a repository doc. Its content is in this Result and in `docs/admin.md`, and it was not committed.

## Limits

The free-space check works on Linux, macOS, FreeBSD, DragonFly and Windows. On other systems a rehearsal is refused because free space cannot be measured. The admin API reports only rehearsals that passed; failed ones are in the operation's error and the server log. Backups are not scheduled or pruned. The Recovery Vault workspace (`/app/recovery-vault`) was built in P6-7 with the restore flow.

## Follow-up for P8-1 BACK-02

- `Vault.RestoreCutover` adds the post-cutover hook and automatic rollback, with `PreservedDatabase` recording the `.pre-restore-*` files so a failed cutover can move them back. The baseline `Vault.Restore` keeps its existing stopped/store swap contract for callers that need no runtime verification.
- `Vault.Restore` and `RestoreCutover` still rehearse before touching the live database, and `RestoreCutover` wraps the whole window in the runtime restore gate at the `cmd/podsync` boundary. A rehearsal through the admin API or workspace holds the same gate; the CLI rehearsal opens no database and has no running service to gate.
- The vault backup file is never modified by rollback. The restored database that was discarded by rollback is kept beside the live database with `.rolled-back-restore-*`; the preserved pre-restore files move back to the live path.

## Security review follow-up (P8-5)

- SEC-07: snapshot, restore and preserved-database copies stay owner-only: `Snapshot` chmods its `VACUUM INTO` target to `0600`, restore stages its copy with `0600` and tightens moved-aside `.pre-restore-*` files, and reopening the restored database tightens it again through the management store.
- SEC-08: `Config.validate` now resolves the deprecated `server.data_dir` fallback into the local storage root before calling `Recovery.Validate`, so a legacy configuration that sets only `server.data_dir` still refuses a vault or identity file inside media storage. Explicit `storage.local.data_dir` keeps the same refusal, and S3 storage has no local media root for this check.
- Tests: `TestSnapshotsArePrivate`, plus mode assertions in `TestRestoreAppliesOnlyAfterAPassingRehearsal` and `TestRapidRestoresPreserveEveryPreviousDatabase` (skip on Windows).
