---
title: Management database evidence
label: wayfinder:research
mode: AFK
state: closed
blocked_by: none
assignee: josh
---

## Question

Which store should own management state (versioned config, users, operations, audit records)? Options are SQLite or keeping Badger. The handoff calls SQLite a candidate, not a decision. The answer needs evidence on:

- how Badger is used today (episode data, locking, migration path)
- transactions, outbox, or reconciliation support for cross-store writes
- migration and rollback for existing data
- deployment constraints (single binary, Docker, S3 storage)

## Resolution

The evidence does not pick a winner, but it does set hard constraints.

- **Badger today.** It is the only store, opened once in `cmd/podsync/main.go:180` behind the `db.Storage` interface (`pkg/db/storage.go:22`). Keys are JSON under `podsync/v1/...` (`pkg/db/badger.go:17-25`). Each call is its own transaction, so nothing spans several calls. The schema version is a single key with no migration code (`pkg/db/storage.go:13-15`). The module pins `badger v1.6.2` (`go.mod:9`). Config stays in TOML with `.bak` copies (`cmd/podsync/configstore.go:23-27`), not in Badger.
- **Cross-store writes.** No outbox or two-phase write exists. Recovery relies on a reconcile at the next run (`services/update/updater.go:1235-1260`). Any SQLite option needs an outbox or reconcile built.
- **Keep Badger.** No migration and no rollback risk. There are no queries or indexes, so audit and operations lists would be prefix scans in code.
- **SQLite for management state only.** Existing Badger data stays put. The cost is a two-store boundary plus the outbox. Rolling back to an older binary would strand any management state that exists only in SQLite.
- **Move episode data as well.** Needs a one-time Badger-to-SQLite migration with a backup. The spec keeps Badger "initially."
- **Build constraints.** GoReleaser sets `CGO_ENABLED=0` (`.goreleaser.yml:13`). `mattn/go-sqlite3` needs cgo, so SQLite would have to use the pure-Go `modernc.org/sqlite`. The database directory is local even with S3 storage (`cmd/podsync/config.go:444`), so either option needs a persistent local volume.

Not verified: whether Badger v1 takes an exclusive directory lock, how `modernc.org/sqlite` behaves on Alpine and arm builds (one report says it drops writes, unconfirmed), and whether the Docker binary is statically linked.
