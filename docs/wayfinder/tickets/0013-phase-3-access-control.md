---
title: Phase 3 access control
label: wayfinder:grilling
mode: HITL
state: closed
blocked_by: 0009
assignee: josh
---

## Question

Which feed, media, and write routes need authorization, and what does a subscriber need to read or change a feed? `0009` settled sign-in, sessions, and roles. This ticket settles the public and write boundary, and the open questions for RSS, enclosures, and OIDC.

## Resolution

Decided.

- **Public reads:** feed XML, OPML, enclosures, artwork, and the health endpoint. No subscriber credentials, so no legacy URL transition.
- **Enclosures:** links point at Podsync, which redirects to a short-lived presigned S3 URL. The bucket stays private, and startup warns if it is public.
- **Sign-in for changes:** administration, and a listener's own playback and subscription list. Adding a feed URL to a podcast app needs no account.
- **Sessions and accounts:** as decided in `0009`. Secure cookies with timeouts, rate-limited login, local accounts and OIDC, and the recovery administrator.
- **OIDC:** any compliant issuer. Keycloak is the reference integration and the only one covered by tests in phase 3.
- **Not built:** RSS credentials and per-feed grants. `private_feed` remains an indexing hint, not access control.

Revised phase 3 gate: every write route requires authorization, and reads are public by design. This replaces "authorization on every media route."
