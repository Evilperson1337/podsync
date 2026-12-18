---
id: P2-1
title: Split configuration into deployment, secret, and management tiers
phase: 2
status: closed
assignee: josh
depends_on: P1-5
source: docs/wayfinder/PLAN.md, Phase 2, work package 2.1
---

## Goal

Give each configuration field exactly one owner, as decided in `0008`.

## Acceptance criteria

- Loading separates deployment settings, secret references, and management settings, using the field list from P1-3.
- Environment overrides beat the file, and the file beats defaults.
- `tokens.*` resolves from environment variables or files. A literal TOML token loads with a warning. Existing environment token names still work.
- Each feed's Audiobookshelf `directory` must be relative and resolve under `podcast_root`. Otherwise it is rejected.
- The hook allow-list has a deployment-owned format. The UI can only select from it.

## Result

Done for the parts that can be built now. Status: closed. Changes are uncommitted.

What was built:

- **Tier map** (`cmd/podsync/tiers.go`): every configuration path has one owner: deployment, secret, or management. Longest prefix wins, so `admin.password_hash` is a secret inside a deployment section. `TestEverySettingHasOneTier` walks the config struct by reflection and fails if any path has no owner. A new field cannot be added silently.
- **Secret references** (`cmd/podsync/secret_refs.go`): `tokens.*` entries can be `env:NAME` or `file:PATH`. Values are split on whitespace for rotation. Literal keys still load, and each provider with one is logged with a warning. References resolve before environment overrides, so environment keys are not reported as literals. Errors name the variable or file, never the value.
- **Hook allow-list format** (`cmd/podsync/hooks_allow.go`): `[[hooks.allow]]` entries with `name`, `command`, `shell`, and `timeout`. Names must be unique and well formed, and each entry gets the same command and shell checks as a feed hook. The shell check is now a shared function, so both validators use the same rules.
- **Named roots**: `audiobookshelf.ValidateDirectory` already rejects absolute and traversing paths. `TestValidateDirectory` and `TestAudiobookshelfDirectories` pass.
- **Environment precedence**: existing `TestLoadConfig_EnvOverrides` and `TestLoadConfig_LegacyAPIKeyEnvWins` pass unchanged.

Tests added: `tiers_test.go`, `secret_refs_test.go`, and `hooks_allow_test.go`. The parity golden files gained the `Hooks` key, which is the only change to them. `make test` passes with 18 packages. `golangci-lint run` reports 0 issues.

Not done, and why:

1. **Loading does not yet split settings into three structures.** The tier map is the classification. The management store (P2-3) is the consumer that will act on it.
2. **The literal-key warning is logged, not asserted.** The resolver returns the providers, and the loader logs them. A test would need log capture, which the repo does not have.
3. **File references do not check permissions.** A secret file readable by other users is accepted.
4. **Feeds cannot select hooks by name yet.** Feeds still use inline hooks. Enforcement is P6-6.

Confirmed by the user: the reference syntax `env:NAME` and `file:PATH`, and the `[[hooks.allow]]` layout with `name`, `command`, `shell`, and `timeout`.

## Security review follow-up (P8-5)

- SEC-01: configuration API responses never return secret-tier values. Validate and save previews are rendered from a masked document, error messages do not echo secret values, and import masks both current and imported secrets (including token lists, `admin.password_hash` and `oidc.client_secret`). The server still restores the real values internally for validation and persistence.
- SEC-04: feed keys and `custom_format.extension` are validated as safe single path components during configuration loading, so startup, import and admin saves report `feeds.<id>` and `feeds.<id>.custom_format.extension` errors while existing IDs such as `news.daily` and `my show` remain valid.
