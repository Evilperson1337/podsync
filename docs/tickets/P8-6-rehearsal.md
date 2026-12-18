---
id: P8-6
title: End-to-end migration and recovery rehearsal on fixtures
phase: 8
status: closed
assignee: unassigned
depends_on: P2-3, P6-4, P6-5
source: docs/wayfinder/PLAN.md, Phase 8, work package 8.6
---

## Goal

Prove the migration and recovery paths work together before release.

## Acceptance criteria

- The run covers: configuration import, the store migration with rollback, a backup restore into an isolated directory, and a storage migration.
- Everything runs on fixtures.
- The rollback is performed and recorded.

## Result

`scripts/rehearsal.sh` builds the current binary and an older base revision, creates a throwaway fixture in `mktemp -d`, runs the four steps in order, checks each result, and writes a log. `scripts/rehearsal/agetool` provides throwaway age key generation and decryption using the version Podsync already depends on. The run is recorded in `docs/release/rehearsal.md` with its log at `docs/release/rehearsal-2026-12-17.log`.

The recorded run at `15e3c93` passed all 61 checks on synthetic fixtures:

- **Configuration import:** three feeds imported into a new store at schema 21 with one import run, custom settings kept, and a re-import preview reporting three unchanged feeds, nothing to apply, and an untouched configuration file.
- **Store migration with rollback:** base revision `31fd03a` (schema 14) imported the fixture, the current binary migrated it to schema 21 with seven pre-migration backups, and the base binary refused the newer schema. With Podsync stopped, the pre-migration backup was restored, returning the store to schema 14 with an identical full dump and passing integrity and foreign-key checks; the base binary then opened it and matched the fixture. The current binary migrated it again to schema 21 with the same rows.
- **Backup rehearsal and isolated restore:** `--backup` wrote an encrypted backup; `--rehearse-backup` passed in a separate directory and checked all four media objects; the documented stopped-Podsync restore decrypted it into another directory, matched the manifest and database checksum, and opened the restored store. Live files were unchanged by hash.
- **Storage migration:** preview uploaded nothing and left the configuration on local storage; `--apply` copied four objects (an empty file and a name with a space included), verified read-back checksums and four checkpoints, switched the configuration to S3 with a backup, kept the source files unchanged, and validated the switched configuration.

The rollback record is `ROLLBACK RECORD: migrated v14 -> v21, restored management.sqlite.pre-v0015.20261218T022629.733132600Z.bak, store back at v14 with an identical dump; the migrated files were kept in /tmp/podsync-rehearsal.EPDh6B/upgrade/db/rolled-back`.

One fix was made during the run: the fixture server no longer starts with `--no-banner`, which forced initial updates for feeds with explicit `cron_schedule` and made provider requests with synthetic keys. The recorded log has no initial updates or provider requests.

## Limits

- The rehearsal is offline and covers the management store migration rollback. It does not exercise the manual storage-configuration rollback after a switch, or the live restore cutover; those are covered by the migration and P6-5/P6-7 tests.
- The S3 step needs Docker and pulls the RustFS image if absent. The script also needs `yt-dlp`, `sqlite3`, `curl` and `jq`.
- Nothing is deleted by the rehearsal; the source media remains after the storage switch.
