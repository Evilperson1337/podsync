---
title: Phase 4 decisions
label: wayfinder:grilling
mode: HITL
state: closed
blocked_by: 0012
assignee: josh
---

## Question

How is the native frontend shell organised: which workspaces belong to phase 4, how navigation and state work, which components are built, how routes and the player behave, which server hosts the listener UI, and how operations are shown?

## Resolution

Decided. Full text in `docs/wayfinder/PLAN.md`, phase 4.

- **Workspace mapping:** phase 4 covers Library, Podcast details, Episode details, Onboarding / account, Add feed, Feed configuration, Publishing Studio, and Shared states. Phase 5 covers Metadata Review Studio, Cutting Room, and Activity. Phase 6 covers Episode Ledger, Publication Inspector, Media Archive, Recovery Vault, Engine Room, and Control Room. Phase 7 covers Signal Desk and Sunset Desk. The catalog lists 19 workspaces, not the 21 the README mentions.
- **One shell:** navigation is generated from the signed-in role. The server enforces the same boundary on every route.
- **One state contract:** the 16 shared states render from one typed contract.
- **Exact component list:** only the components in the handoff, documented in a catalogue.
- **Browser history routes:** the Go server returns the app shell for app paths only, never for `/api/`, RSS, OPML, enclosure, or artwork paths.
- **Persistent player:** part of the shell, for any signed-in user, across every screen.
- **Listener UI location:** the public web server (`server.port`). The admin app stays on the admin port.
- **Shared sessions:** one store. Each session records its audience, and each server refuses the other audience's sessions. Cookie names differ per server.
- **Operation progress:** polling at launch, starting at 1 second and backing off to 10 seconds. Unconfirmed state after a reconnect is shown as unconfirmed, never as success. Administrators see all operations, and listeners see only their own.
