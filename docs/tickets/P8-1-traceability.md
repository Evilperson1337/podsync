---
id: P8-1
title: Map the 29 acceptance scenarios to tests and results
phase: 8
status: open
assignee: unassigned
depends_on: P7-6, P6-7, P5-6, P4-6, P3-6, P2-5
source: docs/wayfinder/PLAN.md, Phase 8, work package 8.1
---

## Goal

Account for every scenario in the handoff's acceptance test specification, as decided in `0019`.

## Acceptance criteria

- A table maps each of the 29 scenario IDs (CFG-01 to CFG-04, SCH-01, AUTH-01 to AUTH-03, FEED-01, EP-01, EP-02, META-01, AUDIO-01, TRACE-01, PUB-01, STORE-01, STORE-02, BACK-01, BACK-02, HOOK-01, NOTIF-01, NOTIF-02, RET-01, RET-02, OPS-01, NET-01, UI-01, UI-02, A11Y-01) to a test name, a fixture, and a result.
- Each scenario is marked passed, failed, or deferred. A deferral has a written reason and the repo owner's approval.
- No critical scenario is deferred.
