---
title: Frontend stack choice
label: wayfinder:grilling
mode: HITL
state: closed
blocked_by: none
assignee: josh
---

## Question

Which frontend approach should the native UI use, given that the admin UI is embedded in the Go binary and the strict CSP blocks CDN scripts? `0006` gathered the evidence. The choice is needed for phase 4, and the phase 2 configuration work doesn't depend on it.

## Resolution

Decided.

- **Build:** none. The UI is native ES modules and custom elements, served from the embedded directory. No Node dependency for building the UI.
- **Components:** light-DOM custom elements that share the handoff's CSS tokens. Not shadow DOM.
- **Third-party code:** a small set of libraries at most, each vendored at a pinned version with its licence recorded. No CDN and no runtime fetching.
- **Migration:** workspace by workspace. The new UI runs alongside the old, and each old screen is removed only after its replacement passes the release gates.
- **Testing:** unit tests use Node's built-in runner with no npm packages. Browser tests are added at the phase 8 gate.

This revises the Q1 ruling for testing: Node is allowed for unit tests, because the two existing JS tests already use it. The no-build rule still holds.
