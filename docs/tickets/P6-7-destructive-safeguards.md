---
id: P6-7
title: Shared dry-run and typed confirmation for destructive actions
phase: 6
status: closed
assignee: unassigned
depends_on: P6-5
source: docs/wayfinder/PLAN.md, Phase 6, work package 6.7
---

## Goal

Use one safeguard flow for every destructive action, as decided in `0017`.

## Acceptance criteria

- Permanent deletion, storage cleanup, and restore each show a dry-run plan first.
- Each of those three requires the feed ID to be typed before it runs.
- Other consequential actions use a plain confirmation.
- Each destructive action refuses to run without its dry-run plan and typed ID.
- Re-import can remove feeds the configuration file no longer has, behind this safeguard. P4-7 left this out: today a re-import (`podsync --reimport --apply`) only adds and updates, and its preview lists the feeds it keeps. Adding removal means filling `mgmtstore.ReimportChanges` with the removed feeds again (P2-3 had this) and exposing it only through the typed confirmation.

## Handoff from P6-5

- `recovery.Vault.Restore` rehearses a backup and applies it only if that rehearsal passes. Nothing calls it yet: wire it behind this ticket's dry-run plan and typed confirmation, with Podsync's management store closed while it runs.
- P6-5 built the Recovery Vault API but no workspace in the new interface. Build that workspace here, with the restore flow.

## Result

Every acceptance criterion is met, with permanent feed deletion recorded as P7-5's below.

- **Shared flow** (`pkg/safeguard`). A dry-run plan embeds a `Seal`: `token` is the SHA-256 of the plan's JSON contents, and `confirm` is the text to type. `Seal.Check` refuses a missing token (`ErrNoPlan`), typed text that is not exactly `confirm` (`ErrNotTyped`, compared in constant time, case and spaces included), a missing confirm flag for a plain seal (`ErrNotConfirmed`), and a token from a plan that has since changed (`ErrStale`). Each action recomputes its plan when it runs, as the P5-5b and P5-6 previews do, so nothing is stored between plan and apply. `services/admin/safeguard.go` maps the refusals to `422` naming `token`, `confirm` or `confirmed`, and a stale token to `409`. All routes go through `authorize`; `TestEveryAdminRouteIsAuthorized` passes with the new routes.
- **Storage cleanup.** `GET /api/v1/feeds/{id}/archive/cleanup-preview` is now a sealed plan with `confirm` set to the feed ID. `POST .../archive/cleanup` calls `update.Manager.ArchiveCleanup`, which recomputes the plan under the feed's lock, runs the check there, and deletes exactly those candidates with the scheduled-retention code (Audiobookshelf link first, then the file, then the cleaned state), then rebuilds the feed. An empty plan changes nothing. The Media Archive draws the plan and the typed confirmation.
- **Restore.** `GET /api/v1/recovery/backups/{id}/restore-plan` is the backup with its latest passing rehearsal and what a restore changes; a backup without a passing rehearsal has no plan (`422`). `POST .../restore` needs the token and the typed phrase, checks free space (`507`), and starts with `operation.Registry.StartAlone`, which starts it only when no operation at all is unfinished, atomically, so a restore is refused with `409` while any feed update, scan, backup or rehearsal runs. `recovery.Vault.Restore` now takes a `Swap`; `cmd/podsync` passes `mgmtstore.Store.Replace` and then reloads feeds and settings as `SIGHUP` does.
- **Re-import removal: superseded.** The removal path described here was built, then removed by P7-5. Re-import never removes a feed: the preview lists feeds the file no longer has and keeps them. The only removal path is permanent deletion in Sunset Desk (P7-5), which uses this same safeguard with the feed ID typed. Decision recorded on the P8 open items: one destructive path is easier to audit than two. The `--removal-token` and `--confirm-removal` flags do not exist.
- **Plain confirmation.** Engine Room rollback, pin and unpin need `{"confirmed": true, "token"}` with the token from `GET /api/v1/engine` (a seal over the snapshot), and an RSS rebuild needs the token from `GET /api/v1/publications?feed_id=` (a seal over the retained revision IDs and checksums). The Episode Ledger already sent `confirmed` with the episode's `revision`, which is its token, and is unchanged. Unpin now asks first in the Engine Room.
- **UI.** `typed-confirm.js` builds the typed step from native elements (no new component): the text to type, a labelled field, and a button enabled only on an exact match. The **Recovery Vault** workspace (`/app/recovery-vault`, administrators only) lists backups with their passing rehearsals, creates and rehearses them as tracked operations, shows the restore plan (kept in `?restore=` across a reload) and restores behind the typed phrase. A `409`, `422` or `507` is shown in the server's words.
- **Docs.** `docs/admin.md` has "Destructive actions" (the flow, the table of typed texts, the plain confirmations), "Storage cleanup", "Re-import removal", the restore flow in "Recovery Vault", and the new API rows. `docs/ui/workspaces.md` says how a workspace uses the typed step. `GLOSSARY.md` gained a Safeguards section.

### Decisions

- **Restore's typed text is `restore <backup ID>`.** A restore has no feed ID. The backup ID names exactly what is applied, and the verb makes the phrase differ from a copied ID.
- **Re-import removal's typed text (superseded).** Recorded when re-import removal existed; it no longer does. See "Re-import removal: superseded" above.
- **How the server stops using the store for a restore.** Podsync keeps running. Every user of the management store holds the same `*mgmtstore.Store`, whose `*sql.DB` is now behind an atomic pointer. `Store.Replace` closes the database, waits until it has no open connection (SQLite deletes its WAL by name when the last connection closes, so the file is swapped only after that), calls the swap, and opens the file again, migrating it if older; it reopens even when the swap fails, since the swap puts the old file back. The rehearsal runs with the store open; only the file swap runs closed, a few seconds. While `Replacing` is true, the admin server answers every request, sign-in included, with `503` and the maintenance flag. A restart-based restore was rejected because it needs an external supervisor to come back.
- **Removal and media (superseded).** Recorded when re-import removal existed. The rule carried into P7-5: deletion never removes media or episode records without the storage cleanup safeguard. Permanent deletion (P7-5) removes the feed's files under its own sealed plan, and the cleanup safeguard still governs episodes that are kept.
- **Permanent feed deletion is P7-5's.** No path deletes a feed's media and episode records (`db.DeleteFeed` has no caller). Removing a feed in the old settings editor drops only its management record and keeps media, as before; P7-5 replaces that with retire, back up, then delete behind this safeguard.
- **Consequential actions that exist:** Engine Room rollback, pin and unpin; RSS rebuild; Episode Ledger protect, unprotect, unpublish and undo. User disable, profile deletion and signature-job cancel are ordinary edits: reversible or without effect on what listeners receive. They keep their existing UI confirmation and no server token.

### Tests

Per action: `TestStorageCleanupRunsOnlyThroughItsPlanAndTheTypedFeedID` and `TestRestoreRefusesWithoutItsPlanAndTypedPhrase` run `assertTypedRefusals` (no token, no text, five near misses, a confirm flag instead of text, a stale token; nothing runs), plus another feed's token and ID, and a plan changed by new data. `TestRunReimportRemovesMissingFeedsOnlyWithTheTypedCount` does the same for the CLI, including a feed edited after the preview, and `TestRunReimportPreviewsThenAppliesWithoutRemovingUnconfirmed` keeps add and update. `TestRestoreRefusesWhileAnyOperationRuns`, `TestEveryRequestWaitsWhileTheStoreIsClosedForRestore` and `TestRestorePlanComesFromAPassingRehearsal` cover the restore's conditions; `TestEngineRoomChangesNeedThePlainConfirmation` and `TestPublicationComparisonAndRestrictedProbeAPI` run `assertPlainRefusals`. Races (`-race`): `TestConcurrentRestoresRunOnce`, `TestConcurrentCleanupsOfOnePlanRunOnce`, the concurrent applies in the re-import test, `TestReplaceRacesWithReaders` and `TestStartAloneRacesWithJoin`. `TestRestoreSwapsTheOpenStore` and `TestRunningVaultRestoresUnderTheOpenStoreAndReloads` restore under an open store. Listener refusals: `TestRecoveryRoutesAreForAdministratorsOnly`, `TestStorageCleanupIsForAdministratorsOnly`, `TestEveryAdminRouteIsAuthorized`. Node: `recovery-vault_test.js`, `media-archive_test.js`, `engine-room_test.js`, `publication-inspector_test.js`.

**Binary and browser run** (built binary, scratch directory from `mktemp -d`, headless Brave over CDP). Over curl: backup, a restore plan refused before rehearsal (`422`), rehearsal, the plan, then restore refused without a token (`422`), with the bare backup ID (`422`) and with a stale token (`409`); cleanup plan and refusals (`422`, `422`, `409`); an engine unpin without the flag (`422`). The cleanup of a never-fetched feed first answered `404` because the empty plan still rebuilt the feed; fixed so an empty plan changes nothing. In the browser at 390 and 1440 px: the Recovery Vault list and the restore plan without horizontal overflow, the button disabled for an empty field, the bare ID and `RESTORE ...`, enabled for the exact phrase; at 1440 the restore ran, the operation succeeded, a user created after the backup was gone, `management.db.pre-restore-*` was kept, the log showed the reload, and the session (in the backup) stayed signed in. No console errors except the existing favicon 404. The CLI removal ran against the same data: refused with a token and no count, refused with a wrong count, applied with the right count.

## Limits

- Feed updates the schedule starts while a restore rehearses keep running; a management write that lands in the seconds the store is closed fails and is logged. The `503` window was not observed in the binary run because it lasted under a poll interval; it is covered by `TestEveryRequestWaitsWhileTheStoreIsClosedForRestore`.
- The public listener is not gated during the swap; a listener session check in that window fails like any store error.
- Preserved databases use a timestamp and random suffix, so rapid restores cannot overwrite an earlier copy. Reopening ignores cancellation after the swap; if it still fails, the admin API remains in maintenance mode and reports an uncertain outcome. A restored database whose settings fail to reload also stays in maintenance mode and requires a restart. Operation errors never send raw server errors to the browser.
- Restore rechecks the encrypted backup's checksum against the rehearsal in the confirmed plan after decrypting it. A backup replaced after the plan was shown is refused before the database swap.
- Plain-confirmation tokens are checked just before the change, not under the Engine Room's own lock, so a change landing between check and change is not ruled out.
- The browser pass covered the Recovery Vault and the restore flow. The Media Archive typed cleanup was checked with Node tests and curl, not in the browser, because the scratch feed had no downloaded episodes.

## Follow-up for P8-1 STORE-01 and RET-02

- Storage cleanup's sealed dry-run plan now includes `findings` and `finding_counts` from the shared archive classification, so a change in findings, shared/staged objects, protection, candidates or bytes makes the previously viewed plan stale (`409`). Cleanup never deletes shared or staged objects; protected media stays retained and missing media is reported as a finding.
- Permanent deletion uses the same classification: shared, protected, staged and unknown objects under the feed's namespace are blockers, alongside active jobs and Recovery Vault operations. A blocker appearing after the plan makes its token stale (`409`), and a fresh blocked plan is refused without creating a backup or changing files, records or the `feed_deleted` audit event.

## Follow-up for P8-1 BACK-02

- **Restore gate.** An explicit `pkg/restoregate.Gate` is held for the whole restore or rehearsal window: scheduler workers hold queued items without dropping them and refuse new enqueues; cron ticks during the gate do not queue catch-up runs; webhook workers skip claims and sends; hooks are skipped and downloads/signature jobs stop at their next boundary; admin update-now and signature-job requests get `409`; state-changing admin requests get `409` while reads and operation polling stay available; the admin store swap/reload still answers `503` maintenance. The gate releases after success or a completed rollback and stays held only when rollback or the swap outcome is uncertain.
- **Functional verification.** After the swap, `mgmtstore.Store.Validate` checks SQLite integrity, foreign keys, exact current schema and core reads (feeds, feed lifecycles, settings). The running restore then reloads configuration, reconciles retirement gates and schedules, and runs a post-cutover verification callback (the server checks `retirementController.Verify`; tests inject failures). Any failure triggers rollback.
- **Rollback.** `recovery.PreservedDatabase.Rollback` puts the pre-restore database and WAL/SHM files back and keeps the discarded restored database as `.rolled-back-restore-*`; the running restore reloads and reconciles the previous configuration and resumes service. `recovery.ErrRestoreRolledBack` says live state was preserved; `recovery.ErrRestoreRollbackFailed` (or `ErrRestoreOutcomeUnknown`) keeps maintenance and the gate held and tells the operator to restart. This supersedes the restore Limits above that said a failed reload required a restart and that updates kept running during a rehearsal.
- **Messages and UI.** Recovery Vault restore effects describe the pause, verification and rollback. Operation failure messages distinguish rolled back (service resumed) from rollback failure (maintenance, restart) without sending raw server errors. The Recovery Vault workspace start notice explains the pause, verification, rollback and sign-in again behavior.
- **Tests.** Scheduler, update/hook and webhook tests cover gating and resumption; `pkg/recovery` covers rollback and rollback failure; `cmd/podsync` covers successful restore without catch-up, verification/reload/reconciliation failures rolling back old feeds/store/schedule, rollback failure leaving maintenance/gate held, and rehearsal holding the gate; `pkg/mgmtstore` covers `Validate`; admin tests cover the `409` refusals and rollback/maintenance operation messages.
