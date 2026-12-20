---
title: Parity second pass
label: wayfinder:task
mode: AFK
state: closed
blocked_by: 0007
assignee: josh
---

## Question

Finish the parity audit's open items against this checkout: the Audiobookshelf sub-keys beyond `directory`, and audit findings F2–F9 (scheduling, defaults, merge, cleanup, ledger, web access, hooks, token environment, provenance). The results decide the exact field list for `0008`.

## Resolution

Second pass complete. Code was checked by reading the cited lines. Nothing was executed.

**Audiobookshelf sub-keys (resolves D3)**

- Top level: `audiobookshelf.enabled` and `audiobookshelf.podcast_root` (`pkg/audiobookshelf/config.go:17,19`). `podcast_root` is the deployment-owned root.
- Per feed: `audiobookshelf.enabled` and `audiobookshelf.directory` (`pkg/audiobookshelf/config.go:29,31`). `directory` is already relative to the root, and validation rejects a bad value (`cmd/podsync/config.go:403`). That matches the named-root model in `0008`.
- Correction to `0008`: the top-level key is `podcast_root`, not "root".

**Audit findings**

- **F2 (scheduling, timezone):** confirmed in part. Feeds are scheduled with `cron.New` and no location, so the schedule uses the server's local time and there is no per-feed timezone (`cmd/podsync/main.go:259`). The audit's "startup only" claim is stale. `reload.go:103-126` removes and re-adds schedules when the configuration reloads. Runtime registration from the admin UI doesn't exist yet.
- **F3 (defaults):** confirmed. The constants are video, high quality, page size 50, a 6h update period, and ascending playlist order (`pkg/model/defaults.go:10-13`, `pkg/model/feed.go:32`). `applyDefaults` applies them only when the field is empty (`cmd/podsync/config.go:444-476`). Global cleanup is inherited only when the feed has no `clean` table (`cmd/podsync/config.go:474-476`).
- **F4 (merge loses values):** confirmed. `mergeFeedCustom` overrides only with non-empty values (`cmd/podsync/config.go:482-520`). An explicit `false` in `feed_custom` can't clear `custom.explicit = true`, and empty strings can't clear a value. Import therefore needs presence tracking, as `0008` decided.
- **F5 (cleanup and page size):** confirmed. Cleanup keeps the newest `keep_last` episodes (`services/update/updater.go:980`) and clears title and description on cleaned episodes (`updater.go:1086-1087`). Episodes skipped by `page_size` are logged only (`updater.go:640`). `pkg/model/feed.go:210-228` has no reason code for this case.
- **F6 (metadata overwrite):** confirmed. Sync overwrites the stored title and description (`updater.go:501-502`), so manual overrides need a separate persistence layer. Decision fields exist (`DecisionSource`, `ReasonExcludedByConfig`, `ReasonExcludedByPattern`), so the latest-decision model in the audit is correct.
- **F7 (web access):** confirmed. The public server is unauthenticated by design (`services/web/doc.go:3-4`). `private_feed` only sets the indexing hint (`pkg/feed/xml.go:126`). The audit's access-control requirement stands, and it belongs to phase 3.
- **F8 (hooks):** confirmed. Hooks run with the full environment inherited (`pkg/feed/hooks.go:75`), and shell mode is available (`hooks.go:89-107`). The restriction the audit asks for does not exist yet, so the allow-list in `0008` is new work.
- **F9 (token environment):** confirmed. An environment variable replaces the configured token list for that provider (`cmd/podsync/config.go:624-634`). Space-separated values rotate, as the env-token tests describe. Deployment provenance was not checked: the code has no provenance record, which matches the audit.

**Remaining gaps**

- None of the claims were run, so runtime behaviour is still unverified. This pass is static.
- The timezone and page-size reason are gaps in the code, not in this register, and belong with the phase-3 and phase-6 tickets.
