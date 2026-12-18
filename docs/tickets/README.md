# Implementation tickets

Implementation tickets follow the work packages in `docs/wayfinder/PLAN.md`. P4-6 has seven workspace tickets, P4-6a to P4-6g, all closed. P5-5 has three focused tickets, P5-5a to P5-5c, all closed. Each ticket records its status in its front matter. P4-8 and P4-9, found while building P4-6, are closed too. P4-7 is closed: feeds run from the management store; since P6-7 a re-import also removes feeds, behind a typed confirmation.

Each ticket lists its source section, the decisions it depends on, and its acceptance criteria. Decisions are in `docs/wayfinder/tickets/`.

Phase 5 is closed: P5-1 through P5-6 and the P5-5a to P5-5c sub-tickets are merged. Phase 7 is closed: P7-1 through P7-6. Signal Desk records typed events, sends matching webhooks with durable retries, and groups repeated problems into incidents. Sunset Desk retires and restores feeds while keeping their public addresses. Startup checks each feed's schedule and update gate against its stored state and records each repair as an event. A retired feed can be deleted permanently after a Recovery Vault backup, through a dry-run plan and its typed ID; re-import and the settings editor no longer remove feeds.

Phase 6 is closed: P6-1 through P6-7. P6-4 exposes cleanup previews, P6-5 encrypted backups with restore rehearsals, P6-6 the Engine Room (kept downloader versions with pin and rollback, self-update off by default) and the enforced hook allow-list, and P6-7 the shared dry-run and typed-confirmation safeguard behind storage cleanup, restore (with the Recovery Vault workspace) and re-import removal. P7-5 replaced re-import removal with permanent feed deletion on the same safeguard. Source deletion after a storage migration is not built.

Phase 8 release gates are in progress. P8-1 is closed: `docs/release/traceability.md` maps the 29 scenarios to tests, fixtures and results; after the P8-2/P8-3 deferrals and the 2026-12-18 remediation of the eight failed scenarios (EP-02, TRACE-01, STORE-01, BACK-02, HOOK-01, NOTIF-01, RET-01, RET-02), it records 29 passed, 0 failed and 0 deferred. P8-2 is closed: the committed Playwright suite (`e2e/`, `npm test`) signs in through the real flow against a deterministic built-binary fixture and covers every route in `ROUTES` at 390, 768, 1024 and 1440 px with horizontal-scroll and duplicate-header assertions; UI-01 is passed (20 passed, 8 failed, 1 deferred at that point), recorded in `docs/release/browser-suite.md`. P8-3 is closed: axe-core runs in the committed Playwright suite on all 23 routes at 390, 768, 1024 and 1440 px and all 16 shared states at 390 and 1440 px with zero WCAG 2.2 AA violations, the Library label and feed-chooser target-size violations were fixed, and manual keyboard, Chromium accessibility-tree, contrast, reduced-motion and zoom checks are recorded per workspace in `docs/release/accessibility.md`; A11Y-01 is now passed (21 passed, 8 failed, 0 deferred). P8-4 is closed: `docs/release/design-score.md` scores all 23 routes against the fixed rubric with 1440 and 390 px screenshots and `measurements.json` under `docs/release/design-score/`, recorded as measured with all routes at least 90 (lowest 92.0 for `/app/ledger` and `/app/signals`); findings were recorded without changing product code in that ticket, and the later UI follow-up fixed the Ledger skeleton and off-palette link findings, rerunning the capture with zero visible skeletons and zero off-palette links. P8-5 is closed: an independent security review of phases 3 and 6 recorded nine findings in `docs/release/security-review.md`; all nine were fixed and independently re-tested, plus the public `web_ui` regression found during re-test, with sign-in, sessions, route authorization, backups, probes and hooks verified. P8-6 is closed: `scripts/rehearsal.sh` runs configuration import, the store migration with a performed rollback, an isolated backup restore, and a local-to-S3 storage migration on fixtures, with the run recorded in `docs/release/rehearsal.md`. P8-7 is open: the release package in `docs/release/` (`README.md`, `notes.md`, `deployment.md`, `rollback.md`, `limitations.md`, `approval.md`) is assembled, the rehearsal was rerun at the candidate (61 checks, schema 14 to 24), and `scripts/check-release-approval.sh` gates the release workflow; the ticket closes when the repo owner signs `docs/release/approval.md` with the date and released revision.

## Standard checks

Every ticket is done only when `go fmt ./...`, `golangci-lint run`, and `make test` pass, as the plan requires before each commit. Commits use Conventional Commits.

## Order

| Phase | Tickets |
|---|---|
| 1 Baseline | P1-1 to P1-5 |
| 2 Configuration and persistence | P2-1 to P2-5 |
| 3 Sessions and access control | P3-1 to P3-6 |
| 4 Frontend shell | P4-1 to P4-9 |
| 5 Editorial, audio, and decision trace | P5-1 to P5-6 |
| 6 Ledger, publication, storage, and recovery | P6-1 to P6-7 |
| 7 Notifications and retirement | P7-1 to P7-6 |
| 8 Release gates | P8-1 to P8-7 |

Start with phase 1. A ticket is ready when every ticket in its `depends_on` is done.
