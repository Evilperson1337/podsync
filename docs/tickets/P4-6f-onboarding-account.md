---
id: P4-6f
title: Onboarding and account workspace
phase: 4
status: open
assignee: unassigned
depends_on: P4-6a
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.6
---

## Goal

Build the Onboarding and account workspace against the real API, replacing the matching part of the old interface once it passes the shared checks.

## Reference

- Approved design: `design/ui-redesign/workspaces/podsync-onboarding-v3.html`
- Screenshots: `design/ui-redesign/screenshots/` (podsync-onboarding-v3.png, -account.png, -login.png, -import.png, -failure.png, -mobile.png)
- Old screen it replaces: the first-run setup view (`setup` in `ui/app.js`) and sign-in handling

## Data

`GET /api/me` (add the fields the screen needs), first-run setup endpoints (`Setup` option), `GET/POST /api/v1/session`, `GET /api/v1/users` for the signed-in user's own row. User and group management stays in the old Users screen until the Control Room (phase 6) replaces it.

## Acceptance criteria

- First-run setup works end to end in the new interface with the same outcomes as the old one, including its warnings.
- The account page shows who is signed in, their role and how they signed in, and offers Sign out and a password change for local accounts.
- Import and invite views in the handoff are built only where a backing feature exists; the rest is listed as not built, with its owning ticket.
- The sign-in page keeps its current behaviour; restyling it to match is optional and must not weaken it.
- Meets every shared check in `P4-6-phase4-workspaces.md`.
