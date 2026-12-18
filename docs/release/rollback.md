# Rollback instructions

How to return the release candidate at `7ebee442824f99229100e3d6b1351adaf707b0eb` to the previous
release, and what cannot be rolled back. The release ships schema 24 of the management store and
the new admin interface at `/app/`. Read the whole section for the part you are rolling back;
some steps depend on backups taken before the upgrade.

For details of each mechanism see `docs/admin.md`, `docs/s3.md` and `docs/release/rehearsal.md`.

## 1. Decide the rollback scope

| What changed | How to roll back | Needs a backup? |
|---|---|---|
| Binary or container image only, no store or config change | Redeploy the previous image tag or archive | No |
| Configuration file rewritten by the new version | Restore a `<config>.bak.<time>` file from History | Yes, the file backup |
| Management store migrated to schema 24 | Restore the pre-migration SQLite backup and start the previous binary | Yes, `management.sqlite.pre-vNNNN.*.bak` |
| Storage switched from local to S3 | Restore `<config>.bak.storage-<hash>` and restart on local storage | Yes, the config backup; source files are retained |
| Data lost or corrupted in the management store | Restore a Recovery Vault backup | Yes, a rehearsed vault backup and identity file |
| Feed permanently deleted, media cleaned, notifications sent | Not reversible; see [What cannot be rolled back](#7-what-cannot-be-rolled-back) | No |

Record the currently deployed revision, the target revision and the reason before changing
anything. Take a fresh copy of the configuration file, the management database (including any
`-wal`/`-shm` files), the Badger database directory and the vault if you are not already covered.
Stop Podsync cleanly before any file or database replacement; a running server holds the SQLite
and Badger databases open.

## 2. Application binary or container rollback

The release workflow publishes versioned images and archives. To roll back:

1. Stop Podsync.
2. Reinstall the previous binary or pull the previous image tag (for example
   `ghcr.io/mxpv/podsync:<previous-tag>`). Pinning by digest or archive plus `checksums.txt` avoids
   tag drift.
3. Make sure the configuration file matches the older version, and the management store schema is
   not newer than the older binary understands. An older binary refuses a newer schema with
   `management store schema is newer than this version of Podsync understands`.
4. Start Podsync and verify `/health`, feed XML and admin sign-in.

A newer configuration file may contain options or sections the older binary rejects, because
unknown keys are rejected with the line number. If the old binary refuses the file, restore the
pre-upgrade configuration file (section 4) or remove the newer keys before starting.

## 3. Management store schema rollback

Podsync migrates the management SQLite store forward at startup. It cannot downgrade it, and an
older binary refuses a newer schema. Before each migration of an existing database it writes a
self-contained backup with SQLite `VACUUM INTO`:

```text
<management.db>.pre-vNNNN.<UTC timestamp>.bak
```

`NNNN` is the schema version the migration would apply, so the backup holds the database at
`NNNN - 1`. A fresh database at version 0 writes no backups. Backups are owner-only (`0600`).

To return to the schema the previous binary understands:

1. Stop Podsync.
2. Find the backup taken before the first migration you want to undo. For a database upgraded from
   schema 21 to 24, Podsync wrote `pre-v0022`, `pre-v0023` and `pre-v0024`; use `pre-v0022` to
   return to schema 21. The paths and versions are also printed in the startup log alongside
   `Backed up the management database to ... before migrating it`.
3. Move the current `<management.db>` and its `-wal` and `-shm` files aside (keep them for
   inspection).
4. Copy the chosen `.pre-vNNNN.*.bak` to the `[database] management_file` path (or
   `management.db` beside `[database] dir`), keep it owner-only, and remove any leftover
   `-wal`/`-shm` files at that path.
5. Optionally verify the copy:
   ```sh
   sqlite3 management.db 'PRAGMA user_version; PRAGMA integrity_check; PRAGMA foreign_key_check;'
   ```
   The version should match the older binary, and integrity should return `ok`.
6. Start the previous binary and verify the feeds, users and settings it expects.

The P8-6 rehearsal performed this rollback on a fixture: it migrated schema 14 to 24, restored
`management.sqlite.pre-v0015...bak` to schema 14 with an identical SQL dump, opened it with the
base binary, and migrated it again. See `docs/release/rehearsal.md`.

If no pre-migration backup exists, or it is older than you need, restore from a Recovery Vault
backup instead (section 6). Media and the Badger episode database are not part of the management
store and are not rolled back by this step.

## 4. Configuration file rollback

Every save that rewrites the configuration file keeps the replaced file as
`<config>.bak.<UTC time>` (last 10 versions, owner-only, because they may contain secrets). The
admin History tab lists them; restoring one from the editor is not offered.

1. Stop Podsync if the change concerns deployment settings or secrets.
2. Copy the chosen `<config>.bak.<time>` over the active configuration file. Keep the same format
   and permissions.
3. Validate with `podsync --config <path> --check-config`.
4. Start Podsync.

Saving a secret rewrites the file in a standard format and does not keep hand-written comments;
the backup is the way to recover them.

Feeds and global settings live in the management store, not the file. Editing or restoring the
file does not change them. To re-import additions and changes from the file, run
`podsync --config <path> --reimport` (preview), then `--reimport --apply`, then reload. Re-import
never removes a feed; a feed removed from the file is listed and kept.

## 5. Storage migration rollback

The local-to-S3 migration switches the active configuration only after every object's read-back
checksum verifies. It writes a private `<config>.bak.storage-<hash>` copy of the previous
configuration and always retains the local source files. There is no runtime backend switch.

To roll back to local storage:

1. Stop Podsync and any external writers.
2. Replace the active configuration file with `<config>.bak.storage-<hash>`, or change `[storage]`
   back to `type = "local"` with the original `storage.local.data_dir`. Keep `[signatures]
   root_dir` on the retained local media root if signature files live there.
3. Run `podsync --config <path> --check-config`.
4. Start Podsync. It reads and writes local storage again. Episodes downloaded to S3 after the
   switch and any feed XML/OPML written only to S3 exist only in the bucket; copy them back
   manually if you need them locally.
5. The bucket and its objects are not deleted by the rollback. Source files from before the
   switch were already retained.

The rehearsal script does not exercise this manual configuration rollback; it is covered by the
migration test suite (`TestStorageMigrationRollbackRestoresLocalConfiguration`) and documented in
`docs/s3.md`. The switch itself is forward-only while Podsync runs; the rollback is an offline
configuration change.

## 6. Recovery Vault restore

Use this when the management store is lost, corrupted or needs to go to a point in time. A vault
backup holds the management database and a checksum manifest of media, not media or the Badger
episode database. A backup can only be restored through Podsync with the identity key.

1. Ensure `[recovery] identity_file` points at the age identity that matches the backup's
   recipient and is outside media storage and the vault.
2. Rehearse the backup first:
   ```sh
   podsync --config config.toml --rehearse-backup <backup-id>
   ```
   The command verifies decryption, the archive contents, database size and SHA-256, SQLite
   integrity and foreign keys, exact schema version against the running binary, and that every
   referenced media object still has its recorded size and checksum. It changes no live data.
   If the backup's schema is newer than the binary you are running, run the matching or newer
   Podsync for the rehearsal and restore.
3. Restore in one of two ways:
   - **While Podsync runs:** open `/app/recovery-vault`, rehearse, **Plan restore**, type
     `restore <backup ID>`, and confirm. Only one operation may be unfinished. The restore holds
     the runtime gate (scheduled updates, downloads, hooks and webhook deliveries pause), swaps the
     management database, validates and reconciles restored feeds, and rolls back automatically if
     reload, reconciliation or verification fails. A failed rollback stays in maintenance mode
     until restart.
   - **With Podsync stopped**, after a passing rehearsal:
     1. Stop Podsync.
     2. `age -d -i podsync-recovery.txt backup-....age | tar -x management.sqlite`
     3. Move the current management database and any `-wal`/`-shm` files aside.
     4. Copy `management.sqlite` to the `[database] management_file` path and start Podsync.

Sessions come from the backup, so anyone signed in after it is signed out. Media and the episode
database are unchanged. Preserved `.pre-restore-*` and `.rolled-back-restore-*` copies remain beside
the database for inspection; keep them owner-only and remove them only once you are satisfied.

The P8-6 rehearsal verified the isolated stopped-Podsync restore from a passing rehearsal against
schema 24. The live cutover, gate and automatic rollback are covered by the P6-5/P6-7 test suites,
not by the offline rehearsal script.

## 7. What cannot be rolled back

- **Permanently deleted feeds.** Sunset Desk deletion removes the feed's management rows, Badger
  episode records and media. Vault backups hold the management database but not media, so deleted
  media cannot be restored from a backup. The configuration file is not changed by deletion; a
  later `--reimport --apply` re-adds a listed feed as a new feed, not the deleted one.
- **Cleaned episode media.** Cleanup deletes the media files and keeps metadata so a later
  recovery can re-download the episode. If the source or entitlement is gone, the media cannot be
  brought back.
- **Delivered notifications and webhooks.** Events already sent to a receiver cannot be recalled;
  receivers should deduplicate by event ID.
- **A schema rollback without a backup.** To undo a migration you need the pre-migration backup or
  a vault backup. The current database cannot be downgraded in place.
- **Changes made after a vault backup.** A restore returns the management store to the backup's
  point in time; feeds, settings, users and history added afterwards are lost unless captured in a
  newer backup.

## 8. Verify after rollback

1. `podsync --config <path> --check-config` passes.
2. Startup logs show no schema error and no unknown-key error.
3. `curl -f http://<host>:8080/health` is healthy, a feed XML loads, and a known episode plays.
4. Admin sign-in works at `/app/`; users, feeds, settings and histories match the target backup or
   configuration.
5. For a Recovery Vault restore, confirm the operation completed (not maintenance mode) and that
   the server log shows validation and reconciliation passed.
6. Keep the set-aside database and configuration copies until you have confirmed the rollback.
