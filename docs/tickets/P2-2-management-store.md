---
id: P2-2
title: Build the management store with migrations and an outbox
phase: 2
status: open
assignee: unassigned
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
- **To finish the gate:** `.github/workflows/store-gate.yml` runs these tests on `ubuntu-latest`, `ubuntu-24.04-arm`, `windows-latest`, and `macos-latest` (Apple Silicon). It runs when `admin-ui` or `main` is pushed, so it needs a push to report. Until it passes on all four, the rest of this ticket should not start.
