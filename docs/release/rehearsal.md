# Migration and recovery rehearsal

`scripts/rehearsal.sh` runs configuration import, the store migration with rollback, a backup
rehearsal and isolated restore, and a local-to-S3 storage migration on synthetic fixtures. It
creates a new temporary directory, builds the current binary and an older base revision from git,
and removes the directory on a passing run unless `KEEP_WORK=1` is set.

## Recorded run

| Field | Value |
|---|---|
| Date | 2026-12-17 (UTC) |
| Revision | `15e3c9373bee315b8a6f0f40569d23e3eb327fad` |
| Base revision for the store migration | `31fd03a88939a7ccd8097c65b6ffa4a2e9b366d0` (schema 14) |
| Current schema | 21 |
| Result | All 61 checks passed |
| Log | `docs/release/rehearsal-2026-12-17.log` |

Run it with:

```sh
scripts/rehearsal.sh docs/release/rehearsal-2026-12-17.log
```

The script needs `go`, `git`, `sqlite3`, `curl`, `jq`, `docker` and `yt-dlp`. The S3 step uses a
disposable RustFS container (`rustfs/rustfs:latest`) and removes it on exit.

## Steps

1. **Configuration import.** A synthetic TOML fixture with three feeds starts the current binary
   against a new store. The store reaches schema 21, records one import run for three feeds, keeps
   the custom title and cleanup setting, and a re-import preview reports three unchanged feeds,
   nothing to apply, and leaves the configuration file byte-for-byte unchanged. The fixture uses
   explicit `cron_schedule` entries so no initial update or provider call is made.
2. **Store migration with rollback.** The base revision at schema 14 imports the same fixture.
   The current binary opens that store, migrating it to schema 21 and writing one pre-migration
   backup per migration (seven). The base binary then refuses the migrated store because it is
   newer than it understands. With Podsync stopped, the backup taken before migration 15 is
   restored: the schema is 14, integrity and foreign-key checks pass, no newer table remains, and
   the full SQL dump matches the pre-migration dump. The base binary opens the rolled-back store
   and matches the fixture. The current binary then migrates it again to schema 21 with the same
   imported rows.
3. **Backup restore into an isolated directory.** `--backup` writes an encrypted backup to the
   vault. `--rehearse-backup` passes in a separate private directory, checks schema 21 and all
   four media objects, keeps only `report.json`, and leaves `live/` unchanged by hash. The
   documented stopped-Podsync restore decrypts the backup into a separate directory, verifies the
   database checksum and manifest, and opens the restored store with Podsync; `live/` is still
   unchanged.
4. **Storage migration.** `--migrate-storage` previews the manifest without uploading or changing
   the active configuration. `--apply` copies four objects (including an empty file and a name
   with a space) to S3, verifies every read-back checksum, writes four verified checkpoints,
   switches the configuration to S3 with a backup file, keeps the source files unchanged, and
   validates the switched configuration.

## Rollback record

The rollback was performed in step 2: the migrated store v14 -> v21 was stopped, the
pre-migration backup `management.sqlite.pre-v0015.20261218T022629.733132600Z.bak` was restored,
and the store returned to schema 14 with a dump identical to the pre-migration dump. The migrated
database files were kept under `upgrade/db/rolled-back`, and the base binary then opened the
restored store. The migration was applied again afterwards so the rest of the run used the
current schema.

## Release-candidate rerun (P8-7)

The rehearsal was rerun at the release candidate after migrations 0022 to 0024, the P8-5
fixes and the P8-4 UI follow-up landed, so the end-to-end record matches the schema the release
ships.

| Field | Value |
|---|---|
| Date | 2026-12-18 (UTC) |
| Revision | `247bb55e4343e1ff67a6c6caa82636be5115919e` |
| Base revision for the store migration | `31fd03a88939a7ccd8097c65b6ffa4a2e9b366d0` (schema 14) |
| Current schema | 24 |
| Result | All 61 checks passed |
| Log | `docs/release/rehearsal-2026-12-18.log` |

Run it with:

```sh
scripts/rehearsal.sh docs/release/rehearsal-2026-12-18.log
```

The rerun imported the three-feed fixture, wrote ten pre-migration backups (v15 through v24),
migrated the base store to schema 24, restored the `pre-v0015` backup to schema 14 with an
identical dump, reopened it with the base binary, and migrated it again to schema 24 with the same
rows. The backup rehearsal and isolated restore checked schema 24 and all four media objects, and
the storage migration copied and verified all four objects before switching the configuration. The
rollback record is in the log: `migrated v14 -> v24, restored
management.sqlite.pre-v0015.20261218T142448.851916905Z.bak, store back at v14 with an identical
dump; the migrated files were kept in /tmp/podsync-rehearsal.cukvdU/upgrade/db/rolled-back`.

## Limits

- The rehearsal runs offline against synthetic data. It makes no provider calls and does not
  start Podsync on S3 after the storage switch; it validates the switched configuration with
  `--check-config` and compares uploaded S3 bytes.
- The rollback exercised is the management store migration rollback. Restoring the storage
  configuration backup after a switch is a documented manual rollback and is covered by the
  migration test suite, not by this script.
- The live restore cutover and the admin interface's Recovery Vault flow are exercised by the
  P6-5 and P6-7 tests, not by this offline rehearsal.
- The script needs Docker and pulls the RustFS image if it is not already present.
