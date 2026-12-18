# Podsync — implementation handoff
Approved design baseline: Unified V6 (90/100, provisional design-stage score), all 21 individual design areas and Shared States V4. Date: 2026-12-01.

## Start here
1. Open `prototype/podsync-unified-v6.html` in a browser. Use `index.html` for the individual high-fidelity interactive HTML references and their screenshots.
2. Read `specifications/product-and-design.md`, `specifications/architecture-and-api.md`, `specifications/configuration-parity-audit.md`, and `specifications/workflow-contracts.md`.
3. Give your coding agent `prompts/master-implementation.md`. The original repository is https://github.com/Evilperson1337/podsync; use the actual checked-out fork and verify it against the supplied snapshot before implementation.
4. Follow `specifications/implementation-roadmap.md` and `validation/acceptance-tests.md`. Review `validation/known-limitations.md` before claiming completion.

## What is authoritative
Approved standalone workspace references are authoritative for local layout and interactions; unified V6 is authoritative for integration intent and the shell. This document set supplies proposed production contracts, not an implemented API. The parity audit is grounded in the supplied source snapshot, not a fresh checkout. If contradictions occur, preserve existing behavior and user-approved requirements, document the discrepancy, and obtain a decision when consequential. Earlier iterations in `history/` are not approved replacements. Some unified historical screenshots contain deliberate test titles.

The HTML prototypes are high-fidelity interactive wireframes, not separate Figma files or production frontend code. Artwork in them is demonstration artwork. No separate original image source or licensed font bundle was available; CSS assets and the wordmark embedded in the original prototype headers are supplied. Raw user TOML (contains credential) and original repository archive are intentionally excluded. No live secrets or production data should be added to the handoff.

All operations are local simulations except specified browser-native behaviors such as sample audio playback and local document parsing. Design approval does not certify production security, accessibility, or full integration. See limitations.
