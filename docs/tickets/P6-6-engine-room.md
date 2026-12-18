---
id: P6-6
title: Engine Room version history, pin and rollback, and hook allow-list
phase: 6
status: closed
assignee: unassigned
depends_on: P2-1
source: docs/wayfinder/PLAN.md, Phase 6, work package 6.6
---

## Goal

Make downloader changes reversible and hooks restricted, as decided in `0017` and `0008`.

## Acceptance criteria

- The last three downloader binaries are kept, with pin and rollback.
- Self-update is off by default, and stays off until an administrator enables it in management settings.
- A hook not on the allow-list cannot be selected in the UI, and the server rejects it too.

## Result

- **Store.** Migration `0016_engine_versions.sql` adds `engine_versions`, a one-row `engine_state` (`active`, `pinned`) and `engine_history`. `active` is a foreign key to a kept version, or `NULL` for the deployment's binary, so the database itself refuses to remove the version that runs. Engine history follows the 90-day history retention.
- **`pkg/engine`.** The Engine Room keeps up to three downloaded yt-dlp binaries in `engines/` beside the management database, plus the deployment's own binary (`system`: `downloader.custom_binary`, or `yt-dlp` then `youtube-dl` on `PATH`), which is always available and not counted. The rules are pure plan functions (`planInstall`, `planRollback`, `planPin`, `planUnpin`) over the stored state. Keep-three keeps the active version and the newest others. A pin holds the running binary: never pruned, never replaced; new releases are still kept for rollback. Rollback or pin to another binary while one is pinned is refused. Rollback or pin to a binary missing from disk is refused. Every change writes history with its actor. Changes are serialized by one mutex; a self-update downloads outside it, then re-reads the state before installing, so a pin made during a download wins.
- **Self-update.** Off by default, and while off it fetches nothing (`Update` returns `ErrDisabled` before building a request; `Run` returns at once). When `downloader.self_update` is on, it runs at start and every 24 hours: it reads the latest release's `SHA2-256SUMS` from GitHub, skips a release it already keeps, downloads the binary with a size cap, checks its SHA-256, runs `--version`, and keeps it under that version. A kept version whose binary went missing is restored by the next matching release. `downloader.custom_binary` turns self-update off and refuses rollback and pin, as before.
- **Downloader.** `ytdl` no longer runs `--update` in place. It runs whatever path the Engine Room hands to `UseBinary`, an atomic swap: a running download keeps its binary, the next call runs the new one, and no call waits for a switch. The old update lock and its test were removed.
- **Admin API**, administrators only: `GET /api/v1/engine`, `POST /api/v1/engine/versions/{version}/rollback`, `POST /api/v1/engine/versions/{version}/pin`, `DELETE /api/v1/engine/pin`. An unknown version is `404`. A missing binary, a pin on another version, or a custom binary is a typed `409`.
- **Hooks.** A feed hook can now name a `[[hooks.allow]]` entry (`name = "notify"`), and the loader fills its command, shell and timeout from that entry. A name not on the list stops the configuration from loading. On the admin write path (`PUT /api/config`, which the editor's import also uses), a hook must name an allowed entry. A new or changed literal command is refused with `422`, and nothing is stored. The served schema's hook `name` is an enum of the allowed names. The allow-list is the deployment's `[[hooks.allow]]` in the configuration file, parsed and validated in `cmd/podsync/hooks_allow.go`. The configuration file stays trusted: hooks with literal commands written there still run.
- **Interface.** A new Engine Room workspace (`/app/engine-room`) lists the versions with their state, Roll back and Pin (each behind a plain `ps-confirm`), Unpin, self-update on or off with how to change it, recent changes, and the allowed hooks. In Feed configuration, a hook offers only the allow-list's names. A hook command from the file is shown read-only and can be moved or removed. With an empty list, there is nothing to add. The new-command confirmation and `newCommands` were removed, because the interface can no longer add a command. No new component was needed.
- **Default off, new and upgraded.** `config.toml.example` now sets `self_update = false`. Tests cover a new install (fixture, first-run file and example), an upgraded store migrated from schema 15 with its imported settings unchanged, a later file edit that is ignored, and an administrator's save that turns it on.
- **Tests.** `pkg/engine`: keep-three pruning, pinned never pruned or replaced, rollback with history, missing-binary refusal, unknown version, custom binary, bad checksum and bad `--version` not kept, stray-file cleanup, restore of a missing binary, a pin during a download, a race of updates against rollbacks, pins and unpins, and self-update off with a transport that fails the test on any request. `services/admin`: the routes, the typed `404` and `409`, listener `403`, and `TestEveryAdminRouteIsAuthorized` (the full server now has an Engine Room). `cmd/podsync`: every allowed hook saved through the HTTP API, five kinds of refusal with `422` and the stored feed unchanged, file hooks, and the served schema. `pkg/ytdl`: the switch does not wait for a running download. Node: the Engine Room workspace and the hook selector. `go test -race` passes on every touched package.
- **Built binary.** Checked in a scratch install with a fake `yt-dlp` on `PATH`. The first start ran the deployment binary with self-update off, and `GET /api/v1/engine` showed no versions. A disallowed name and a new command were refused with `422`, the stored hooks unchanged; both allowed names saved. Turning self-update on in the editor and restarting fetched the real yt-dlp `2026.12.12` from GitHub. curl then rolled back to `system`, pinned, got `409` rolling back while pinned, unpinned, got `409` for a binary moved off disk, `404` for an unknown version, and `401` without sign-in. The history recorded each change with its actor. Deleting the active binary and restarting fell back to the deployment binary with a warning, and self-update restored it. That run found the bug fixed by the restore path above. In headless Brave at 1440 and 390: no horizontal scroll, pin and rollback through the dialog, keyboard reach to the actions, and the hook selector offering exactly `notify` and `archive`, with the file's command read-only. There were no console errors other than the missing favicon (`404`).

## Decisions

- **The allow-list is the deployment's `[[hooks.allow]]`**, not a list compiled into Podsync. Decision `0008` says "a deployment-defined allow-list", and P2-1 already built and validated that section. The code that parses it is the source of truth; the interface reads it from the configuration document and the schema.
- **Configuration file hooks stay allowed.** The file is operator-controlled, so literal commands there (and `podsync --reimport`) still work. The admin interface keeps them only unchanged. Refusing them outright would break existing installs and make every feed with a hook uneditable.
- **An explicit `self_update = true` already imported stays on.** That was an administrator's setting, and turning it off silently would let yt-dlp go stale. Only the default changed. The shipped example no longer turns it on.
- **Self-update fetches from GitHub directly**, not through the `[outbound]` probe policy. That policy governs user-supplied probe and webhook targets. This destination is fixed in code.
- **Rollback is also how to move forward.** With a pin released, Roll back can pick a newer kept version. A pin is on the running binary, so pinning another version switches to it.
- **Engine files live beside the management database** (`engines/`), with no new setting, so the parity goldens changed only by the hook's new `name` field.

## Not built

- Self-update is not applied live. `downloader.*` still needs a restart, as before.
- The legacy editor at `/` still shows a free-text hook command field. Its `name` is a select from the allow-list. The server refuses anything typed into the command field.
- No manual "check for updates now" action, and no download of a specific older release: rollback uses kept versions only.
- In the real binary a listener cannot sign in to the admin listener at all, so the listener `403` per route is shown by the Go tests, not by curl.

## Follow-up

### P8-1 HOOK-01: hook execution policy

- `pkg/feed/hooks.go` now builds hook environments from a fixed safe process allow-list (`PATH`, `HOME`/`USERPROFILE`, temp variables, locale variables, `TZ` and Windows essentials) plus the documented hook variables (`EPISODE_FILE`, `FEED_NAME`, `EPISODE_TITLE`, `ERROR_MESSAGE`). `PODSYNC_*` secrets and every other process variable are withheld. The policy is documented in `hooks.go` and `docs/admin.md`.
- Direct/shell policy is shared through `feed.ValidateHookCommand`: multi-argument direct commands cannot name a shell, unsupported shells are refused, and both the configuration loader and the `[[hooks.allow]]` validator enforce it. The admin API keeps refusing literal commands and unknown allow-list names.
- A hook timeout now stops the process promptly (including a `WaitDelay` bound for child pipes) and returns `hook timed out after N seconds`. Both post-download and download-error hooks run sequentially in configuration order and record per-hook evidence and failures in the Decision Trace.
- Tests: `TestExecuteHook_WithholdsProcessSecretsAndKeepsSafePath`, `TestExecuteHook_TimeoutStopsLongHook`, `TestHookModeAndCommandPolicy`, `TestLoadConfigRejectsMultiArgumentHookWithShell`, `TestValidateAllowedHooks` multi-argument case, `TestHooksRunSequentiallyInConfigurationOrder`, and the hook failure/redaction update tests. All pass; see the branch report for gate results.

## Security review follow-up (P8-5)

- SEC-05: `shell = "none"` is preserved as an explicit force-direct value instead of normalizing to unset. `Mode()` reports `direct`, `buildCommand` executes directly (so a single-string shell-like command fails without invoking `sh`/`cmd`), multi-argument direct commands stay valid, and `ValidateHookCommand`, `checkHookShell` and configuration validation accept `none`.
- SEC-04 and SEC-06: the shared admin configuration validation path still enforces the hook allow-list and now also rejects unsafe feed IDs and `custom_format.extension` values; provider errors and URLs logged during updates are redacted before they reach the log buffer or status payloads.
- Tests: `TestHookShellNoneNeverRunsAShell`, `TestHookModeAndCommandPolicy` (none cases), `TestLoadConfigAcceptsHookShellNone` and `TestValidateAllowedHooks` (`none` entries). `docs/admin.md` states `none` forces direct execution without a shell.
