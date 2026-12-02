---
id: P3-5
title: Enclosure redirects to presigned S3 URLs, and public-bucket warning
phase: 3
status: open
assignee: unassigned
depends_on: P3-4
source: docs/wayfinder/PLAN.md, Phase 3, work package 3.5
---

## Goal

Serve enclosures from S3 without exposing the bucket, as decided in `0013`.

## Acceptance criteria

- An enclosure request returns a redirect to a presigned S3 URL with a short expiry.
- The presigned URL stops working after its expiry.
- Local storage serves the file directly.
- Startup warns when the configured bucket is public.
