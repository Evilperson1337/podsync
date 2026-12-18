---
id: P6-4
title: Media archive inventory, cleanup dry run, and resumable migration
phase: 6
status: closed
assignee: unassigned
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 6, work package 6.4
---

## Goal

Keep media storage inspectable and movable without loss, as decided in `0017`.

## Acceptance criteria

- The storage inventory lists each media object with its checksum.
- Cleanup shows a dry-run plan before it runs.
- A local-to-S3 migration copies, verifies each file's checksum, and switches the backend last.
- The migration resumes after an interruption.
- The source is kept until an administrator confirms.

## Result

- Media Archive provides an administrator-only checksum inventory, a tracked background scan and a read-only cleanup preview. Inventory streams all regular objects, including untracked files; S3 reads use authenticated streaming access independently of public serving mode. Browser rendering is paged at 50 objects; the completed inventory cache lasts for the server process.
- Cleanup preview and scheduled retention share one candidate selector, including protection and unpublish retention. Manual cleanup execution and source deletion stay unexposed until P6-7's shared typed-confirmation safeguards. Existing configured automatic retention continues.
- `--migrate-storage destination.toml` previews a local manifest. With `--apply`, the offline CLI copies to S3, verifies full-object read-back checksums and stores durable per-object checkpoints (migration 0015). Resume revalidates completed objects and can repair an owned corrupt copy; a differing unrelated destination object is refused.
- The CLI holds the episode database lock and refuses a running instance, storage environment overrides, and configuration or database paths inside the media root. It supports TOML, YAML and JSON. After final source and destination verification, it atomically switches the storage section, preserves the local signature root and makes a configuration backup. The source is never removed.
- A real RustFS run exercised preview, copy, read-back, S3 inventory and final switch with an empty file and a filename containing a space. It exposed the need for optional `storage.s3.force_path_style`, which was added with the existing behavior retained by default. The real-service test is opt-in; regular tests exercise interruption/resume, corruption repair, collision refusal, source retention, offline locking and changed-config refusal.
- Built-binary browser checks passed at 390, 768, 1024 and 1440 px: real checksum scan, preview and URL state after reload, no deletion action, no horizontal overflow and no page errors.

## Limits

Large scans read every object and may incur S3 transfer costs. Migration is offline and requires external writers to remain stopped. It is local-to-S3 only, requires `serve = "podsync"`, and retains all source files. Manual cleanup execution is owned by P6-7 rather than this ticket.

## Follow-up for P8-1 STORE-01

- Added one object/reference classification model in `pkg/archive` (`Finding`, `FindingKind`, `Reference`, `Index`, `IsStaged`). Feed and episode records build the reference index; the same model serves archive reports, cleanup plans and permanent-deletion checks. Findings are never persisted episode lifecycle statuses and do not change any episode `Status`.
- Findings classify missing expected media, shared objects (more than one reference or ambiguous ownership across feed namespaces), protected objects (protected or unpublished episodes), staged objects (local `<name>.tmp-*`, S3 `<key>.tmp-<nanoseconds>` temporary upload keys, and `.part` staging names), and unknown unclassified objects.
- `GET /api/v1/media-archive` now includes `findings` and `finding_counts` beside the unchanged checksum `objects`, and a scan uses `Manager.ArchiveReport` to publish both together. Existing checksum inventory shape remains compatible.
- Cleanup preview adds `findings` and `finding_counts`; the sealed plan covers them, so a change in findings, candidates, protection or staged/shared objects makes an earlier dry run stale (`409`). Manual cleanup recomputes findings and candidates under the feed lock. Shared or staged candidates are never candidates for deletion, protected and unpublished media stay retained, and missing media is reported as a finding without changing lifecycle state. Scheduled retention uses the same shared/shared-staged filtering.
- Media Archive shows findings in a separate section from the object inventory and shows cleanup findings beside candidates. Unit tests cover the classifier, stale cleanup refusal after protection and staged-object changes, shared-object skipping, missing media, and unchanged episode statuses; Node tests cover the separate findings rendering.

## Follow-up for P8-1 RET-01

Archived feeds freeze automatic retention cleanup: `Manager.cleanup` checks the durable feed lifecycle and skips scheduled cleanup while `archived_at` is set, leaving media and episode statuses untouched. Resume clears archive and restores automatic cleanup. Explicit Media Archive dry runs and manual cleanup keep their own safeguards. `TestArchivedFeedSkipsAutomaticRetentionCleanup` covers the freeze and resume path; the lifecycle lives in migration 0024 and is independent of episode-ledger policies.
