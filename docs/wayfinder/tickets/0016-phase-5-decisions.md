---
title: Phase 5 decisions
label: wayfinder:grilling
mode: HITL
state: closed
blocked_by: 0011
assignee: josh
---

## Question

How do manual metadata edits survive sync, how long is history kept, when does reprocessing happen, and how are profiles and recovery scoped?

## Resolution

Decided. Full text in `docs/wayfinder/PLAN.md`, phase 5.

- **Overrides are a layer:** manual edits to title, description, artwork, author, and order are stored per field with source and time. Sync writes only the synced layer. Clearing an override restores the synced value.
- **Review is per field:** approve, reject, or pending for each of title, description, artwork, and author. Approved values become overrides.
- **History is append-only:** each run and each episode decision is appended with its execution ID, kept 90 days by default as a management setting.
- **Signature jobs persist:** finished jobs are stored with the same 90-day retention.
- **Reprocessing is explicit:** new episodes use current settings. Existing episodes change only when an administrator starts a reprocess, after a preview.
- **Profiles are copied:** copied into a feed on attach. Updating a feed from its profile is an explicit action, with a preview.
- **Recovery is one episode at a time,** with a preview. Bulk recovery waits for phase 6.
- **Capture is local:** only downloaded media. A capture for a non-downloaded episode is refused with a typed error.
