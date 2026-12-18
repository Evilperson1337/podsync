---
title: Frontend stack constraints
label: wayfinder:research
mode: AFK
state: closed
blocked_by: none
assignee: josh
---

## Question

What does the repo's build and deployment impose on a native frontend, and what does the current admin UI imply for dependencies? The handoff requires native components and no embedded prototype iframes. The current admin UI is hand-written JS under `services/admin/ui/`. The answer needs evidence on:

- how UI assets are served today (embedding, Docker build, Makefile targets)
- whether a JS toolchain already exists or would be new
- the cost and risk of each option for the Go-embedded deployment

## Resolution

The admin UI is embedded into the Go binary with `go:embed` (`services/admin/server.go:21-22`, `:61`) and served same-origin under a strict CSP (`services/admin/auth.go:156`). It has no JS toolchain: no `package.json`, no Node stage in the Dockerfile, and no frontend steps in the Makefile. The Docker image is built from Go only (`Dockerfile:10`). The existing UI is about 4,800 lines of hand-written IIFE scripts with no modules, bundles, or CDN dependencies. Two JS test files exist, but nothing in the Makefile or CI runs them.

Trade-offs, with no option chosen:

- **No-build native modules.** No change to the Makefile, Dockerfile, or CI. Same-origin ES modules and custom elements fit the CSP. Dependencies must be vendored by hand, and there is no type checking.
- **Committed bundle.** Go-only builds keep working. It needs a Node toolchain for contributors, a freshness check, and an exception to the gitignored `dist/`.
- **Dockerfile build stage.** Requires a Node stage before `make build`. Clean `go build` and CI jobs would produce a stale or empty UI unless the Makefile and CI are updated too.

Not verified: `ci.yml` beyond line 50, `release.yml`, `nightly.yml`, and how the JS tests are run by hand. The handoff's `architecture-and-api.md` forbids embedded prototype iframes and asks for the stack to be validated first.
