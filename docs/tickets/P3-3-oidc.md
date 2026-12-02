---
id: P3-3
title: OIDC sign-in with go-oidc, tested against Keycloak
phase: 3
status: open
assignee: unassigned
depends_on: P3-1
source: docs/wayfinder/PLAN.md, Phase 3, work package 3.3
---

## Goal

Sign administrators and listeners in through any OIDC-compliant issuer, with Keycloak as the tested reference, as decided in `0009`, `0013`, and `0014`.

## Acceptance criteria

- The verifier is `github.com/coreos/go-oidc/v3`, with `golang.org/x/oauth2` for the flow.
- Issuer, audience, signature, nonce, and state are validated.
- A valid Keycloak token is accepted. A wrong issuer, audience, signature, nonce, or state is rejected.
- Group claims map to roles through deployment configuration. No matching group means no role.
