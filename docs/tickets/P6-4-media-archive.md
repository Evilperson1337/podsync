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
