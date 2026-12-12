---
id: P1-4
title: Build a synthetic 15-feed fixture and golden file
phase: 1
status: closed
assignee: josh
depends_on: P1-3
source: docs/wayfinder/PLAN.md, Phase 1, task 4
---

## Goal

Give every later configuration test a fixture that covers the hard cases, without using the real configuration file.

## Acceptance criteria

- The fixture has 15 feeds with synthetic values only. No real URL, token, or path from the real file.
- It covers: absent versus false or zero; aliases; nested SponsorBlock; cron precedence over interval; global cleanup inheritance; hook arrays; environment overrides.
- The current code loads it, and every effective setting is written to a golden file.

## Result

Done. Files:

- `cmd/podsync/testdata/parity/config.toml`: 15 synthetic feeds, `feed01` to `feed15`.
- `cmd/podsync/testdata/parity/rumble-cookies.txt`: a header-only cookie file, since validation requires the file to exist.
- `cmd/podsync/testdata/parity/effective.json` and `effective-env.json`: golden files.
- `cmd/podsync/parity_fixture_test.go`: `TestParityFixtureEffectiveSettings` and `TestParityFixtureEnvOverrides`. Set `PODSYNC_UPDATE_GOLDEN=1` to regenerate; review the diff before committing.

Coverage:

- Absent vs explicit zero or false: `feed01` (absent), `feed02` (`page_size = 0`, `opml`, `private_feed` false), `feed03` (`custom.title = ""`, `custom.explicit = false`).
- Cron precedence: `feed04` sets both `update_period` and `cron_schedule`.
- Global cleanup inheritance: `feed05` inherits 7; `feed06` sets `keep_last = 0`; `feed07` sets 3.
- Hook arrays: `feed08` has two post-download hooks and one error hook.
- Aliases: `feed09` uses `feed_custom` and the flat SponsorBlock keys; `feed11` has both flat and nested keys.
- Nested SponsorBlock: `feed10` (with `min_votes`) and `feed11` (disabled, with categories).
- Environment overrides: `PODSYNC__SERVER__PORT` and `PODSYNC_YOUTUBE_API_KEY`, in `effective-env.json`.
- Tokens and the admin password hash are redacted before any golden write.

Results: `make test` passes (18 packages). `golangci-lint run` reports 0 issues.

Findings, recorded and not fixed:

1. **Hook `command` as a string is documented but rejected.** `pkg/feed/hooks.go` says a single string runs through a shell, but the TOML decoder fails with "Can't convert ... to []string". The fixture uses the array form with `shell = "sh"`. Either the docs or the decoder needs a fix; that needs a decision.
2. **Effective settings cannot show presence.** `feed02`'s `page_size = 0` becomes 50, and an explicit `private_feed = false` looks the same as an absent one. The golden file reflects effective values only, so presence has to be kept by the import record (P2-3), as the plan says.
3. **Legacy SponsorBlock resolves at runtime.** `feed09` has only the flat keys, so `Custom.SponsorBlockConfig()` reports it enabled with category "sponsor". The raw nested table would show it disabled. The golden file records both the raw settings and the resolved SponsorBlock for each feed, so this stays visible.
