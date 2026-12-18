---
id: P2-2
title: Build the management store with migrations and an outbox
phase: 2
status: closed
assignee: josh
depends_on: P2-1
source: docs/wayfinder/PLAN.md, Phase 2, work package 2.2
---

## Goal

Hold management state in SQLite through the pure-Go `modernc` driver, as decided in `0011`, behind a durability gate.

## Acceptance criteria

- A write-durability test passes on Linux, Windows, macOS, and arm. If it fails on any platform, the Badger fallback is taken and recorded before any other work in this ticket.
- Migrations are versioned and run at startup. A backup is written before each one.
- The binary refuses to start if the schema is newer than it understands.
- Management writes record a pending event. Startup reconciles pending events, and an unknown outcome is checked before any retry.

## Progress

### Durability gate (in progress, not yet passed on every platform)

- **Driver:** `modernc.org/sqlite` v1.59.0. Releases v1.60.0 and later require Go 1.26, but the repo and CI are on Go 1.25, so v1.59.0 is the newest usable release. `go.mod` stays at `go 1.25.0`. `golang.org/x/sys` moved from v0.41.0 to v0.47.0 as a result.
- **Store:** `pkg/mgmtstore/store.go` opens SQLite with write-ahead logging, `synchronous = FULL`, foreign keys, and a 5-second busy timeout.
- **Gate tests** (`pkg/mgmtstore/durability_test.go`):
  - `TestDurabilityCommittedWritesSurviveKill`: a child process commits rows and reports each one. The parent kills it three times. Every reported commit must still be there after reopening.
  - `TestDurabilityConcurrentWriters`: 8 goroutines commit 250 rows each. All 2,000 must be there after reopening.
  - `TestOpenAppliesDurablePragmas`: confirms the pragmas take effect.

| Platform | How run | Result |
|---|---|---|
| Linux amd64, tmpfs | `go test`, `CGO_ENABLED=0` | pass (but tmpfs makes syncs no-ops) |
| Linux amd64, btrfs disk | `TMPDIR` on disk | **pass**, with real syncs |
| Windows amd64 | cross-compiled, run under Wine | pass (code paths only; Wine maps syncs to Linux) |
| macOS (amd64, arm64) | cross-compiled | builds; **not run** |
| Linux arm64, arm; Windows arm64 | cross-compiled | builds; **not run** |

- What the gate checks: a killed process does not lose committed writes. It does not simulate power loss.
- **To finish the gate:** `.github/workflows/store-gate.yml` runs these tests on `ubuntu-latest`, `ubuntu-24.04-arm`, `windows-latest`, and `macos-latest` (Apple Silicon). It runs when `admin-ui` or `main` is pushed, so it needs a push to report.

### CI gate run 46939616983 (pushed `ebf52ef`)

| Runner | Result |
|---|---|
| `ubuntu-latest` (Linux amd64) | pass |
| `ubuntu-24.04-arm` (Linux arm64) | pass |
| `windows-latest` | kill test **passes**; `TestDurabilityConcurrentWriters` **fails**: `database is locked (5) (SQLITE_BUSY)` |
| `macos-latest` (Apple Silicon) | **did not run**: no runner was assigned before the 15-minute job timeout |

- On Windows, no committed write was lost. One of 8 concurrent writers was refused with `SQLITE_BUSY` after waiting past the 5-second busy timeout. The test then stopped before closing the database, which is why the temporary directory could not be removed.
- Proposed fix (local, not pushed): limit the store to one connection (`db.SetMaxOpenConns(1)`), so writers queue in Go instead of racing for SQLite's single write lock. It passes on Linux disk and under Wine (3 runs).
- **User decision:** the Windows result is a contention bug, not a gate failure. No committed write was lost, and the refused write was reported to the caller. The fix is the single connection, and the gate reruns with it. The job timeout is raised from 15 to 60 minutes so macOS has time to get a runner.

### CI gate run 46950865326 (pushed `2f4c830`, single connection)

| Runner | Result |
|---|---|
| `ubuntu-latest` (Linux amd64) | pass |
| `ubuntu-24.04-arm` (Linux arm64) | pass |
| `windows-latest` | **pass**, including `TestDurabilityConcurrentWriters` |
| `macos-latest` (Apple Silicon) | **did not run** |

- macOS was cancelled after 15 minutes again, despite the 60-minute timeout. GitHub's annotation: "The job was not acquired by Runner of type hosted even after multiple attempts", with a notice that macOS arm64 runners have capacity constraints. This is GitHub's runner shortage, not a test result.
- Gate status: Linux amd64, Linux arm64, and Windows pass. macOS is still unproven.
- **User decision:** the gate is accepted with macOS unproven. SQLite is kept, and the Badger fallback is not taken. If a later macOS run fails, this decision should be revisited.

### Closing note

Closed by user decision on the gate. Status of each criterion:

- Durability gate: passed on Linux amd64, Linux arm64, and Windows; macOS accepted as unproven.
- Versioned migrations with a backup before each, and refusal of a newer schema: done and tested.
- Outbox with startup reconciliation that checks before retrying: done and tested.
- Migrations running at startup: **moved to P2-3**. `Open` runs them, but nothing opens the store until P2-3 adds the first consumer.
- Backup pruning: not decided. Each migration keeps one full copy.
- Changed later (with P3-2, by the user's choice): a brand-new database skips backups on its first run, because it holds nothing. Upgrades still back up before each migration.

### Rest of the store (built before the gate finished, by the user's choice)

The user accepted the risk of building the rest before the gate passed everywhere. If the gate fails on macOS or arm, this work is replaced by the Badger fallback.

- **Migrations** (`pkg/mgmtstore/migrate.go`, `migrations/`): SQL files embedded in the binary, named `NNNN_description.sql` and numbered from 1 with no gaps. The schema version is SQLite's `user_version`. `Open` applies pending migrations in order. Before each one it writes a backup with `VACUUM INTO` to `<db>.pre-vNNNN.<timestamp>.bak`. Each migration and its version bump run in one transaction. A database newer than the binary is refused with `ErrSchemaNewer`, and nothing is written.
- **Outbox** (`pkg/mgmtstore/outbox.go`, migration `0001_outbox.sql`): `Write` commits a management change and its events in one transaction. `Reconcile` works through pending events in order, and always asks the handler whether the effect already happened before applying it. An unknown outcome or a failed check leaves the event pending, never retried blindly. The attempt is recorded before `Apply` runs.

Tests (18 in the package, all passing on a real disk and under Wine):

- Migrations: an empty store migrates to the latest version with one backup per migration; reopening writes no new backup; a newer schema is refused without a backup; the backup taken before migration 2 holds migration 1's table only; a failing migration rolls back and leaves the version unchanged; the numbering rule rejects gaps and repeats.
- Outbox: change and event commit together, or neither; a crash before the Badger write is finished on restart, and applied once; an already-applied event is not applied again; unknown outcomes and failed checks stay pending; the attempt is on disk before `Apply` runs.

`make test` passes with 19 packages. `golangci-lint run` reports 0 issues.

Not done:

1. **The gate is unfinished** on macOS and arm, as above. This ticket stays open until it passes.
2. **Nothing opens the store at startup yet.** The first consumer (P2-3) will open it, and migrations will then run at startup. Opening it now would create a new database file in every deployment, for no use.
3. **Backups are never pruned.** Each migration adds one full copy. A retention rule is not decided.
4. **Backups copy the whole database.** That is fine at management-store size, but it should be checked once real data exists.

## Security review follow-up (P8-5)

- SEC-07: `pkg/mgmtstore` now pre-creates the management database owner-only (`0600`) before SQLite opens it, tightens an existing database on open where possible, and tightens the SQLite `-wal` and `-shm` sidecars when present. Migration backups created by `VACUUM INTO` are chmodded to `0600` before they are returned; failure to restrict a backup removes it and fails the migration. Windows ignores Unix mode-bit errors.
- Tests: `TestManagementDatabaseIsPrivate`, `TestMigrationBackupsArePrivate` and `TestSnapshotsArePrivate` in `pkg/mgmtstore/permissions_test.go` (mode assertions skip on Windows).
