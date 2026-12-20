---
id: P6-3
title: Publication Inspector with snapshots, comparison, and restricted probes
phase: 6
status: closed
assignee: unassigned
depends_on: P2-2
source: docs/wayfinder/PLAN.md, Phase 6, work package 6.3
---

## Goal

Show what listeners received and check outbound probes safely, as decided in `0017`.

## Acceptance criteria

- Each revision is kept as a snapshot for 90 days.
- Any two revisions can be compared.
- A targeted rebuild rebuilds only the chosen feed.
- Probes go only to the configured hostname and the deployment's list.
- A probe to a private, loopback, or link-local address is refused with a typed error, unless the deployment allows it.

## Result

- Migration 0014 retains RSS and OPML snapshots with exact rendered bytes, a SHA-256, and a storage outcome. Snapshot bytes are committed before publishing begins; failed writes are marked failed and interrupted writes remain outcome unknown. Retention uses the history setting (90 days by default) and keeps the exact boundary.
- The administrator Publication Inspector selects feed RSS or global OPML and any two retained revisions. It shows the changed region, complete XML and checksums as inert text. A targeted RSS rebuild requires confirmation and touches only the selected feed, without discovery, downloads or OPML rebuilding.
- `[outbound] allowed_origins` and `private_cidrs` are deployment-owned settings. The configured public hostname's origin is included automatically; every request and redirect must match an allowed origin. The dialer resolves and checks every address immediately before connecting to its numeric IP, blocking private, loopback, link-local and shared-address ranges unless explicitly permitted. Probes do not use ambient proxies, cookies or sign-in credentials.
- Store tests cover restart durability and the exact retention boundary. Publication tests compare snapshots with storage and prove target isolation. Probe tests cover default private-address refusal, explicit permission, redirects and DNS rebinding. Route-walk tests cover every Inspector endpoint's administrator check.
- The built app passed browser checks at 390, 768, 1024 and 1440 px: revision comparison, deep-link reload, no horizontal overflow, rebuild confirmation/cancel, and a typed private-destination refusal. Snapshot bytes matched live served RSS. After an explicit loopback CIDR exception and restart, the same probe succeeded. Desktop and phone screenshots were inspected.

## Limits

Revision capture starts with new publications; pre-upgrade files have no snapshots. Comparison trims common leading and trailing lines rather than computing a minimal edit script. Probes sample at most 2 MB and omit the checksum when truncated. The configured outbound policy takes effect after restart.
