---
id: P6-2
title: Episode ledger with protection and reversible unpublish
phase: 6
status: closed
assignee: unassigned
depends_on: P6-1
source: docs/wayfinder/PLAN.md, Phase 6, work package 6.2
---

## Goal

Let an administrator protect episodes and unpublish them safely, as decided in `0017`.

## Acceptance criteria

- The ledger lists each episode with its lifecycle and protection.
- A protected episode survives a cleanup run that would otherwise remove it. Unprotecting it restores normal cleanup.
- Manual unpublish removes the episode from the feed. Undo returns it, with its history intact.

## Result

- Migration 0013 stores independent episode protection and unpublish choices with revisions. Each action and its execution and decision history are committed together in the management store. Lifecycle records remain in Badger; sync cannot overwrite ledger choices.
- The administrator ledger at `/app/ledger` selects a feed and lists every known episode with lifecycle, protection, publication choice and reason code. Search and filters survive reload, and 50 rows render at a time. Actions require a plain confirmation and the observed revision; stale actions reload the inventory for a fresh confirmation.
- Cleanup retains protected episodes. Unpublished media is also retained to keep undo available. Removing protection restores the normal cleanup policy; undo restores the episode's RSS entry using its current metadata. Existing media links and downloads remain usable after unpublish.
- RSS builds apply the unpublish choice, including after sync. The API reports a saved policy and a publication warning separately if rebuilding fails; the screen offers a retry with the saved revision.
- Tests cover protection and unprotection through cleanup, unpublish through sync and cleanup, undo with history intact, policy durability after reopening the database, stale revisions, route authorization and confirmation. A failed policy read stops cleanup before deleting media.
- A built-binary browser check passed at 390, 768, 1024 and 1440 px with no horizontal overflow or page errors. It checked confirmation cancellation, unpublish and undo against live RSS, protection, deep-link reload and URL search. Desktop and phone screenshots were inspected.

## Limits

The API returns the full inventory; paging limits browser rendering only. This ticket adds protection and publication choices, not permanent deletion or bulk actions. Cleanup dry runs and typed confirmations remain P6-4 and P6-7.

## Follow-up for P8-1 EP-02

Cleanup now preserves a cleaned episode's title, description, discovery metadata and stable ID/GUID instead of clearing title and description, so the ledger keeps the episode's identity and single-episode recovery can restore it. The episode history stays keyed by the stable ID, and `docs/release/traceability.md` is updated by the release session after merge.

## Follow-up for P8-1 RET-01

Feed-level lifecycle flags in migration 0024 (paused, archived, unpublished, retired) are separate from episode protection and unpublish choices. Unpublishing a feed hides its RSS, enclosures and OPML entry without changing episode policies or deleting media or history; archive freezes automatic retention cleanup so ledger-protected and unpublished media remain retained even when cleanup would otherwise run. Existing episode unpublish/undo behavior is unchanged.
