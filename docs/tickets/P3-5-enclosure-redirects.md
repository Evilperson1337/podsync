---
id: P3-5
title: Enclosure redirects to presigned S3 URLs, and public-bucket warning
phase: 3
status: closed
assignee: josh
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

## Result

Done, as an opt-in mode. Status: closed.

Decisions taken before building (user):

1. **Opt-in.** Today every S3 deployment serves feeds and episodes straight from a public bucket, and subscribers' feed URLs are bucket URLs. Making the bucket private by default would break all of them. So `storage.s3.serve = "podsync"` is opt-in, and the default `"bucket"` keeps today's behaviour exactly.
2. **Signed URLs work for one hour.** An app that resumes a download later asks Podsync again and gets a fresh URL.
3. **The public-bucket check is one anonymous request**, made only in `"podsync"` mode. Providers report bucket policies differently, and an anonymous request works the same on all of them.

What was built:

- **`storage.s3.serve`** (`pkg/fs/s3.go`): `"bucket"` (default) or `"podsync"`. In `"podsync"` mode, feed XML and OPML are read from the bucket and served by Podsync with `Last-Modified`, so conditional requests work; episode requests get a signed URL for the object. In `"bucket"` mode Podsync serves nothing from the bucket, as before.
- **Redirects in the web server** (`services/web/server.go`): episode requests get a `302` to the signed URL with `Cache-Control: no-store`, the same for every caller. A signing failure is a `502` whose reason is logged, not sent. Local storage is served directly, as before.
- **The web server runs in `"podsync"` mode.** In `"bucket"` mode it stays off, as before. The rule that the admin interface needs its own port now applies whenever the web server runs.
- **Public-bucket warning** (`cmd/podsync/bucket_probe.go`): at startup, in the background, Podsync lists one object with its credentials and asks for it without them. Success logs a warning; an empty bucket is not checked; a failed check is logged and never stops Podsync.
- **Docs**: new `docs/s3.md` with both modes and a step-by-step switch for existing deployments; `config.toml.example` shows `serve`.

Tests:

- `pkg/fs`, against a fake path-style S3 endpoint through the real SDK: feeds served and conditional `304`; episodes signed for one hour, including the prefix; the signed URL downloads while the plain URL is refused; feeds are never redirected and episodes never proxied; `"bucket"` mode serves nothing; the probe tells public, private, and empty apart.
- `services/web`: episode `GET` and `HEAD` redirect, identically for every caller; feeds are served; a signing failure is a `502` without the reason; local storage is unchanged.
- `cmd/podsync`: `"bucket"` is the default, unknown values are refused, `"podsync"` runs the web server and needs its own admin port, and each probe outcome logs at the right level.
- **Real S3 server** (`pkg/fs/s3_real_test.go`, opt-in through `PODSYNC_S3_TEST_ENDPOINT`): all 4 passed against RustFS in Docker, which checks signatures. The signed URL works; a tampered signature and an unsigned request are refused; the URL is refused once its expiry passes (signed with one second, since an hour cannot be waited out); and the probe tells a private bucket from one with a public-read policy. MinIO no longer publishes a public image, so RustFS stood in. CI skips these tests.

`make test` passes with 24 packages. `golangci-lint run` reports 0 issues.

Not done:

1. **Path-style addressing is not configurable.** Uploads and signed URLs both use the SDK's default addressing, as uploads always have. Providers that need path-style requests did not work before this change and still do not.
2. **A missing episode is still redirected.** Podsync signs without checking the object exists, to save a round trip, so the bucket answers `404` after the redirect.
3. **No web UI page in S3 mode.** `server.web_ui` serves a page from local disk only.

## Security review follow-up (P8-5)

- SEC-02/03: public paths reach S3 redirects only after the same normalization, unpublished-feed gating, directory/staged-name refusal and backslash/dot-segment rejection as local serving. Existing S3 redirect tests still pass with unknown signed paths and unpublished blocks.
