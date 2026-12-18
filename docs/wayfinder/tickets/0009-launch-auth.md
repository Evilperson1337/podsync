---
title: Launch authentication providers
label: wayfinder:grilling
mode: HITL
state: closed
blocked_by: none
assignee: josh
---

## Question

At launch, should login be local accounts only, or local accounts plus OIDC/Keycloak? Who is the bootstrap or recovery admin, and how do group mappings work for listener and administrator roles?

## Resolution

Decided.

- **Providers:** local accounts and OIDC/Keycloak both at launch. OIDC validates issuer, audience, signature, nonce, and state. Details go in the phase 3 ticket.
- **Recovery administrator:** a local account created on first run. It works even when the identity provider is down.
- **Roles:** administrator and listener, installation-wide. Listeners sign in to the player and their own subscriptions. Per-feed grants are deferred.
- **Group mapping:** in deployment configuration, read-only in the UI. No matching group means no role.
- **Sessions:** `Secure`, `HttpOnly`, `SameSite=Strict` cookies, 30-minute idle timeout, 12-hour absolute timeout. Login is rate-limited per account and per source address. `X-Podsync-Admin` stays required on writes.
- **Existing modes:** trusted-proxy mode stays. HTTP Basic is retired for the UI, kept for scripts and marked deprecated. Its password hash migrates into the first local administrator.
- **Deferred to phase 3:** RSS, OPML, and enclosure access, including revocable scoped credentials; per-feed grants; OIDC implementation details.
