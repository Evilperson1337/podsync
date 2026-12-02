---
title: Phase 3 details
label: wayfinder:grilling
mode: HITL
state: closed
blocked_by: 0013
assignee: josh
---

## Question

Which library and which limits does phase 3 use for the OIDC verifier and for login protection?

## Resolution

Decided. Full text in `docs/wayfinder/PLAN.md`, phase 3.

- **OIDC verifier:** `github.com/coreos/go-oidc/v3`, with the existing `golang.org/x/oauth2` for the flow. Keycloak is the test target.
- **Local login limits:** 5 failed attempts per account in 15 minutes locks that account for 15 minutes. 20 attempts per source address in 15 minutes. Counters are in memory and reset on restart. The recovery administrator follows the same limits, and its lockout always clears within 15 minutes.
- **Client address:** forwarded addresses count only when the request comes from a proxy listed in `admin.trusted_proxies`.
