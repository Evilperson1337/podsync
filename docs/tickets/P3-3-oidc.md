---
id: P3-3
title: OIDC sign-in with go-oidc, tested against Keycloak
phase: 3
status: closed
assignee: josh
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

## Result

Done for the admin interface. Status: closed.

What was built:

- **OIDC client** (`pkg/oidcauth`): `go-oidc/v3` v3.21.0 verifies issuer, audience, signature, and expiry; the client checks the nonce and the state; the authorization code flow uses PKCE (S256). The provider is discovered on the first sign-in, not at startup, so Podsync starts and the recovery administrator can sign in when the provider is down. The username is `preferred_username`, then `email`, then the subject.
- **Admin endpoints** (`services/admin/oidc_api.go`): `GET /api/v1/oidc/login` stores the state, nonce, and PKCE verifier in a one-time `__Host-` cookie (`SameSite=Lax`, so it survives the provider's redirect back) and redirects to the provider. `GET /api/v1/oidc/callback` checks that cookie, finishes the sign-in, maps groups to a role through `[access]`, and starts an admin session only for administrators. An unreachable provider returns 503 saying local accounts still work.
- **Config** (`[oidc]`): `issuer_url`, `client_id`, `client_secret`, `admin_redirect_url`, `groups_claim`. Deployment tier; `client_secret` is a secret reference (`env:` or `file:`), masked in the editor, with a warning for a literal value. A secret reference that cannot be read stops startup.
- **Docs**: `docs/admin.md` has a setup example, the group-path note for Keycloak, and the behaviour when the provider is down.

Tests:

- `pkg/oidcauth` with a fake provider (`pkg/oidcauth/oidctest`): a valid token is accepted; a wrong issuer, audience, signature, nonce, or expiry, or a missing ID token, is each refused for its own reason; a wrong state is refused before any exchange; a stolen code fails without its PKCE verifier; an unreachable provider fails sign-in only.
- `services/admin` (6 tests): the full browser flow to a session; listeners and users in no listed group refused; forged, missing, and mismatched flows refused; a bad token refused; a provider refusal reported; an unreachable provider gives 503.
- `cmd/podsync` (6 tests): config loading, validation, secret resolution, and tiers.
- **Real Keycloak 26.0** (`pkg/oidcauth/keycloak_test.go`, opt-in through `PODSYNC_KEYCLOAK_ISSUER`, with a synthetic realm in `testdata`): all 6 passed, run locally in Docker. They drive the real login form, so PKCE, state, and nonce are checked against Keycloak itself. A real token was refused for the wrong audience, another realm, and a forged signature. CI skips them.

`make test` passes with 24 packages. `golangci-lint run` reports 0 issues. `golang.org/x/oauth2` moved from v0.35.0 to v0.36.0 as a dependency of `go-oidc`.

Not done:

1. **Listener sign-in through OIDC.** The listener server and UI come in phase 4; the same client and flow will serve them.
2. **No browser sign-in page.** `/api/v1/oidc/login` works when opened directly. The page with a sign-in button comes with P3-6.
3. **Keycloak tests are not in CI.** They need a running Keycloak; the command to start one is at the top of the test file.
