---
title: Parity audit reconciliation
label: wayfinder:task
mode: AFK
state: closed
blocked_by: none
assignee: josh
---

## Question

Reconcile the 97-path configuration parity audit (`design/ui-redesign/specifications/configuration-parity-audit.md`) against the current checkout. Produce a discrepancy register. The audit reports 58 explicit, 20 alias, 9 partial, and 10 gap paths, but it was grounded in a source snapshot, not this checkout. The register unblocks the configuration ownership decision.

## Resolution

First-pass register, checked against this checkout's struct tags and validation. Config values were not read.

**Matches the audit**

- `server.*`: all nine audit paths exist as tags in `services/web/server.go:33-54`. Their Control and Gap labels are UI status, not code status.
- `storage.*`, `database.dir`, `database.badger.truncate` and `file_io` (`pkg/db/badger.go:29-30`), `log.*`, `downloader.*`, `signatures.root_dir`, `cleanup.keep_last`, `tokens.*`.
- The feed-level keys in the matrix all still exist.

**Missing from the audit (new paths)**

- D1. `[admin]` section: `enabled`, `bind_address`, `port`, `auth`, `trusted_proxies`, `user_header`, `username`, `password_hash` (`services/admin/config.go:39-55`). `password_hash` is secret.
- D2. `[providers.rumble] cookies_file` (`cmd/podsync/config.go:60-70`). The audit lists only `tokens.rumble`.
- D3. `[audiobookshelf]` at the top level (`cmd/podsync/config.go:56`) and per feed (`pkg/feed/config.go:71`). The struct tags were not inspected: the grep was cut short, so the sub-keys are unknown.
- D4. Per feed `silence`: `enabled`, `min_seconds`, `threshold_db`, `keep_seconds` (`pkg/feed/silence.go:21-24`).
- D5. Per feed `signature_rules` (`pkg/feed/config.go:67`). The audit covers the JSON rule schema but not this TOML key.
- D6. `custom.sponsorblock.min_votes` (`pkg/feed/config.go:124`).
- D7. Environment overrides: `PODSYNC__SECTION__KEY` (`cmd/podsync/config_env.go:15-21`), plus `PODSYNC_CONFIG_PATH` and `PODSYNC_NO_CONFIG_WATCH` (`cmd/podsync/main.go:43,50`). The audit mentions only token variables and `PODSYNC_SIGNATURES_DIR`.

At least 15 path patterns are missing from the 97-path count. The Audiobookshelf sub-keys in D3 are not counted.

**Audit findings that have changed**

- F1 (the config must have at least one feed): stale. `validate()` has no feed-count check. `cmd/podsync/main.go:148-150` now warns and points to the admin UI.
- Sponsorblock: the audit labels `custom.sponsorblock.*` as Alias. In code, `sponsorblock` is the canonical struct (`pkg/feed/config.go:116`), and the flat `sponsorBlockEnabled` and `sponsorBlockCategories` keys are the legacy forms. The label should be reversed.
- F4 (`feed_custom` merge): the `mergeFeedCustom` call is still in `validate()` (`cmd/podsync/config.go:482`). Its merge behaviour was not re-checked.

**Not verified in this pass**

- F3: field doc strings give the defaults as video, high quality, page size 50, a 6h interval and ascending playlist order. `applyDefaults` was not read.
- F2 (timezone and schedule registration), F5 (cleanup behaviour), and F6–F9 (ledger, hooks, deployment provenance, data ownership) were not re-checked.
- The audit's counts (58/10/20/9) were not recomputed.

The first-pass register is ready for `0008`. Steps F2–F9 and the D3 sub-keys still need a second pass before the ownership decision is final.
