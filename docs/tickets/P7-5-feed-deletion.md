---
id: P7-5
title: Feed deletion gated on retirement, backup, dry run, and typed ID
phase: 7
status: closed
assignee: unassigned
depends_on: P7-4, P6-5, P6-7
source: docs/wayfinder/PLAN.md, Phase 7, work package 7.5
---

## Goal

Make permanent deletion of a feed hard to do by accident, as decided in `0018`.

## Acceptance criteria

- Deleting a feed that is not retired is refused.
- Deleting a retired feed requires a Recovery Vault backup, a dry-run plan, and the typed feed ID.

## Implementation note

`pkg/mgmtstore.ApplyReimport` currently deletes feeds in its confirmed removal path. P7-5 must apply the same retire-before-delete and Recovery Vault backup requirements there, or remove that deletion path, so re-import cannot bypass the permanent-deletion policy.

## Result

Sunset Desk shows **Plan deletion of `<feed>`** on a retired feed. `GET /api/v1/feeds/{id}/deletion-plan` returns the plan and `POST /api/v1/feeds/{id}/delete` runs it, for administrators only. Both use the P6-7 safeguard: the plan is sealed with a token, the typed text is the feed ID, and the server recomputes the plan inside the deletion and checks it through an accept callback. A missing or wrong token or typed ID gets `422`, and a changed plan gets `409`.

The plan lists:

- the feed record and its lifecycle;
- the Recovery Vault backup made after retirement, or `null` when one will be created first;
- every file the feed published (`<id>.xml` and everything under `<id>/`), with sizes and a total;
- the number of episode records;
- the feed's management records counted by kind;
- the signal rules scoped to the feed.

Webhook destinations have no feed scope, so none is listed or removed.

The deletion refuses an active feed (`409`), a missing Recovery Vault (`422`), a feed whose update is still running (`409`), and any time a backup, rehearsal or restore runs (`409`; it joins the `recovery-vault` operation key). If no backup was made after `retired_at`, it creates one first and refuses if that fails, before changing anything. Then, under the retirement lock, it:

1. marks the feed `deleting_at` (migration `0021`), bumping its revision;
2. removes Audiobookshelf links, the RSS document, the media files, empty folders and the Badger episode records (`update.Manager.DeleteFeedData`, under the feed lock);
3. in one transaction records `feed_deleted` through the P7-1 writer, then deletes every feed-scoped management row and the feed row (`mgmtstore.DeleteFeed`);
4. reloads the configuration, which drops the schedule entry, and clears the scheduler gate.

`feed_deleted` is a warning in the catalogue and opens no incident; `docs/admin.md` documents it. The event is written before the feed's rules are deleted, so a rule scoped to that feed still matches it. `TestEveryFeedTableIsClassified` fails if a migration adds a `feed_id` column that is not either deleted with the feed or kept as history.

### Stop partway

The `deleting_at` mark commits before any file is removed. If the process stops after that commit and before the media removal, the feed stays retired, startup blocks it like any retired feed, and restore is refused with `409`, so files that are already gone are never published again. Sunset Desk shows **Finish deleting `<feed>`**. Its plan lists what remains, and confirming it runs the same flow: the mark is a no-op, missing files are skipped, and the final commit completes. A stop after the media removal and before the final commit is finished the same way. A stop after the final commit leaves nothing to do, because the runtime is rebuilt from the store on start. `TestFeedDeletionFinishesAfterAStopBetweenTheCommitAndTheMediaRemoval` covers the first crash point with a restart, and was checked by mutation. `TestFeedDeletionFinishesAfterAStopBeforeTheFinalCommit` covers the second. A deletion that stops partway in a running process returns `500` and marks its operation failed.

### Restore reconcile (P7-6 drift)

A Recovery Vault restore now calls `retirementController.Reconcile` after the reload and before the admin API leaves maintenance mode. `TestRunningVaultRestoreReconcilesTheSchedulerGate` failed before the fix and passes after it. P7-6's Limits record the fix.

### Re-import bypass

The implementation note is met by removing the other deletion paths, not by guarding them. `ReimportChanges.Remove`, `ManagementChanges.Remove`, the removal token and `--confirm-removal` are gone. `podsync --reimport` lists feeds missing from the file as kept, and the settings editor refuses a save that removes or renames a saved feed, pointing to Sunset Desk. Permanent deletion is the only way to remove a feed.

### Verification

Unit tests cover the store, storage, API, controller and UI. A neighbouring feed's RSS and media are compared byte for byte before and after deletion in `TestDeleteFeedDataRemovesOnlyThatFeed`, and its management rows in `TestFeedDeletionRemovesOnlyThatRetiredFeed`. The listener `403` is in `TestFeedDeletionIsForAdministratorsOnly`.

A built binary with feeds `alpha` and `beta`, password sign-in and a Recovery Vault was checked:

- The plan for active `alpha` returned `409`.
- After retiring `alpha`, creating a backup and adding a rule scoped to `alpha`, a stale token got `409`; typing `beta`, `Alpha` or no token got `422`; an anonymous request got `401`.
- `alpha` was deleted through Sunset Desk in a headless browser.
- Afterwards only `beta`'s files remained, with unchanged SHA-256 on disk and as served, and `alpha.xml` returned `404`.
- The retirement API listed only `beta`, the deletion plan for `alpha` returned `404`, a `feed_deleted` warning was recorded, and the rule was gone.
- A restart recorded no correction.

The plan was checked at 390 and 1440 px with no horizontal overflow, and the confirm button was enabled only for the exact feed ID.

## Limits

- The configuration file is not changed. If it still has the feed, Podsync logs drift, and `--reimport --apply` adds it back as a new feed.
- Open incidents of a deleted feed stay open, because no close reason fits.
- A signatures root outside storage is not cleaned.
- Badger episode records are deleted in one transaction, so a very large feed could exceed the transaction limit. A retry does not help in that case.
- The binary check had no episode records, and the backup-first path, Audiobookshelf link removal and S3 storage were not run against real services. The unit tests cover the backup-first path and use a local store.

## Follow-up for P8-1 RET-02

- The deletion plan now lists `findings` from the shared `pkg/archive` classification model and `blockers` with a kind, message and actionable object name or episode ID. Blockers cover `active_update` (scheduler still running an update), `active_operation` (any queued or running operation for the feed), `recovery_operation` (a Recovery Vault backup, rehearsal or restore), `protected` (protected or unpublished episode media), and `shared`, `staged` or `unknown` objects under the feed's storage namespace.
- `DeleteFeed` recomputes the plan and blockers under the retirement lock. A blocker that appears after the dry run changes the sealed plan, so the old token is refused as stale (`409`) with no deletion. A fresh plan that still has blockers is refused as a typed `409` with the blockers listed; no backup is created, the feed is not marked deleting, and no files or records change. Blockers are checked again after the backup and before the store commit. `DeleteFeedData` also refuses blocking findings before any change as defense in depth.
- Typed confirmation and the `feed_deleted` audit event remain unchanged; `feed_deleted` is written only on an actual completed deletion. Sunset Desk shows the server's blockers, disables the delete confirmation while blocked, and shows a `409` refusal in the server's words.
- Tests cover every blocker kind, stale plan refusal when a blocker appears, no neighbour changes, no backup or audit event on blocked deletion, and the shared classification contract. Existing fixtures with signature files use the classified feed-signature objects; unclassified files now block deletion.

## Follow-up for P8-1 RET-01

Permanent deletion still requires a retired feed and keeps its P7-5 guards. Migration `0024_feed_lifecycle.sql` adds independent paused, archived and unpublished flags; deletion remains available on a retired feed that is also paused or unpublished, and a feed restored to paused and unpublished is not retired, so it must be retired again before deletion. Unpublished feeds hide RSS, OPML entries and enclosures from the public server, but their media remains stored until this deletion path removes it. `TestUnpublishedFeedStillAllowsDeletionAfterRetirement` covers the combined retired, paused and unpublished state and the deletion-in-progress refusal to restore.
