# Independent security review: phases 3 and 6 (P8-5)

Scope: sign-in and sessions, route authorization, public and admin listeners, backups and
restores, outbound probes and webhooks, hooks, and the phase 8.1 security-adjacent remediation
(feed lifecycle/public gates, findings/deletion guards, restore gate/rollback, hook environment
and evidence redaction).

Reviewed worktree: `/home/josh/Projects/github.com/podsync-p8-5`, branch
`p8-5-security-review`. Initial review at commit `53a6f84` (based on `admin-ui` at `53a6f84`);
fixes re-tested at commit `a1e9961`, and the R-01 `web_ui` fix re-tested at commit `7dc7c3e`
on 2026-12-18. This review did not change product code or tests, made no provider calls, used no
developer configuration or data, and used only synthetic fixtures in temporary directories under
`/tmp/opencode`.

## Findings

| ID | Severity | Component | Summary | Test coverage |
|---|---|---|---|---|
| SEC-01 | High | `services/admin/config_api.go`, `cmd/podsync/configstore.go` | Config validate, save and import responses disclose write-only secrets (API tokens, admin password hash, OIDC client secret) | No test checks that these responses are masked |
| SEC-02 | High | `pkg/fs/local.go`, `services/web/server.go` | Local public storage can be traversed with backslash paths on Windows, allowing unauthenticated arbitrary file reads and bypassing the unpublished-feed gate | No test; Windows path semantics derived from Go stdlib and code path |
| SEC-03 | Medium | `services/web/server.go`, `pkg/fs/local.go` | Public local storage serves directory listings and staged temporary files; directory and staging URLs bypass the unpublished-feed gate and reveal unpublished feed names/OPML/RSS names | No test |
| SEC-04 | Medium | `cmd/podsync/config.go`, `services/update`, `pkg/fs/local.go` | Feed IDs and `custom_format.extension` are not validated as safe path components, enabling admin-authenticated file writes/deletes/reads outside the storage root | No test; config acceptance reproduced |
| SEC-05 | Low | `pkg/feed/hooks.go` | `shell = "none"` does not force direct execution; shell-like single-string commands still run through `/bin/sh -c` | Existing tests do not cover `shell = "none"` with shell syntax |
| SEC-06 | Medium | `internal/logbuf`, `services/admin/logs_api.go`, `services/admin/status.go`, `services/update/updater.go` | Logs and the legacy `/api/status` return unredacted URL queries and error values; URLs can contain API keys/tokens | Existing redaction tests cover evidence and `last_failure` on `/api/v1/library`, not logs or `/api/status` |
| SEC-07 | Low | `pkg/mgmtstore/store.go`, `pkg/mgmtstore/migrate.go` | Management database is created with default mode 0644, exposing password and session hashes to other local users; migration backups have the same default creation path | No test |
| SEC-08 | Low | `cmd/podsync/config.go`, `pkg/recovery/config.go` | Recovery vault/identity path restrictions are bypassed when the deprecated `server.data_dir` supplies the local media root | No test; `--check-config` reproduced |
| SEC-09 | Low | `services/admin/users_api.go`, `pkg/mgmtstore/users.go`, `pkg/mgmtstore/sessions.go`, `pkg/session/session.go` | Account disable/password reset and session deletion are separate writes, and session validation does not check account disabled state; a failure/cancellation between them leaves a disabled/reset account's session valid | Normal path is tested; failure/crash window is not |

### SEC-01 — Config API leaks write-only secrets

**Affected:** `services/admin/config_api.go` (`handleValidateConfig`, `handleSaveConfig`,
`handleImportConfig`, `submittedDocument`), `cmd/podsync/configstore.go` (`Validate`, `Save`,
`Parse`, `checkContent`), `services/admin/secrets.go`.

**Evidence and reproduction:**

1. `GET /api/config` correctly masks secrets with `__podsync_secret_unchanged__` and the admin UI
   sends that masked document back for validation.
2. `submittedDocument` calls `restoreSecrets`, replacing every placeholder with the real current
   secret. `configEditorStore.Validate`/`Save` then calls `renderConfig` and sets
   `Validation.Preview = string(data)` from the document containing real secrets. The server
   returns `validation.preview` unchanged in:
   - `POST /api/config/validate` (200 response body and old-editor preview pane);
   - `PUT /api/config` (successful `SaveResult.Validation.Preview`);
   - invalid saves that include validation errors.
3. `handleImportConfig` starts from the raw current document in `configEditorStore.Parse` and
   merges imported values into it; `sanitizeImport` only masks values that are the literal
   placeholder. An import file that omits secrets therefore returns the current real secrets in
   its response document.

Reproduction against the built binary with a synthetic temp fixture (synthetic token
`synthetic-secret-key-abc`, synthetic password, no provider calls):

- `GET /api/config` contained the placeholder and no synthetic token.
- `POST /api/config/validate` with the masked document returned `"valid":true` and a preview
  containing `youtube = "synthetic-secret-key-abc"`, the generated `admin.password_hash`, and the
  configured real values.
- `PUT /api/config` returned a successful save whose `validation.preview` contained the same
  synthetic token and password hash.
- `POST /api/config/import` with only `{"content":"[server]\nport = 19080\n"}` returned a document
  containing the current synthetic token and password hash.

This breaks the documented write-only guarantee for API tokens, `admin.password_hash`, and
`oidc.client_secret` (all marked `secret:"true"` in the schema). An admin session, browser
extension, or any local client with an admin session can read every provider token and the
bcrypt password hash from an API response; the old editor also renders the preview into the DOM.

**Recommended fix:** mask secrets in every `Validation.Preview` and `SaveResult.Validation`,
and do not seed import responses with raw current secrets. Build preview/import documents from
masked values (or render placeholders for secret paths), keeping the real values only on the
server side for validation and persistence. Add API tests asserting that validate, save, invalid
save and import responses never contain a synthetic secret.

**Status:** resolved in `a1e9961`; re-tested 2026-12-18 (see Re-test below).

### SEC-02 — Windows local public storage path traversal and unpublished-gate bypass

**Affected:** `pkg/fs/local.go` (`Local.Open`, `Local.Delete`, `Local.BeginPublish`),
`services/web/server.go` (`gateUnpublished`, `publicStorageName`, `serveStorage`).

**Evidence and reproduction:**

- `Local.Open` joins `l.rootDir` with the request name using `filepath.Join` without validating
  the name or using `os.OpenRoot`/`filepath.Localize`.
- On Windows, `\` is also a path separator. `services/web` cleans and checks paths with
  `path.Clean` (which only recognizes `/`), so a URL such as
  `GET /..%5C..%5Cconfig.toml` or `GET /news%5C..%5C..%5Csecret` reaches `Local.Open` with a
  decoded backslash path. `filepath.Join` on Windows resolves `..\..` out of the storage root.
- The same mismatch lets `gateUnpublished` miss unpublished paths: `publicStorageName` returns a
  name containing backslashes, while the gate checks `id+".xml"` and `id+"/"` with forward slash,
  so the file can still be served by `Local.Open`.
- Go's standard `http.Dir.Open` uses `filepath.Localize`, whose documentation explicitly rejects
  `a\b` on Windows because `\` is a separator; this custom `http.FileSystem` implementation does
  not use it. `pkg/fs/archive.go` already enforces a no-backslash name rule for archive paths,
  but the public file serving path does not.

This is an unauthenticated arbitrary local file read on Windows deployments (for example config
secrets, management database, Rumble cookies file, or recovery identity file if present on disk).
The review ran on Linux, so the Windows behavior was verified from the code and Go standard
library path semantics (`GOOS=windows GOARCH=amd64 go test ./pkg/fs -run TestNonexistent`
cross-compiled successfully; no Windows runtime was available).

**Recommended fix:** make `Local.Open` (and `Delete`/`BeginPublish`) reject backslashes and
non-local paths and confine access with `os.OpenRoot` or `filepath.Localize`; normalize and reject
`\` in `publicStorageName`, and apply the same normalization before the unpublished gate. Add
platform-independent traversal tests for encoded backslashes and a Windows-specific check.

**Status:** resolved in `a1e9961`; re-tested 2026-12-18 (see Re-test below).

### SEC-03 — Public directory listings and staged files bypass unpublished gating

**Affected:** `services/web/server.go` (`gateUnpublished`, `serveStorage`), `pkg/fs/local.go`
(`BeginPublish`).

**Evidence and reproduction:**

- The public server mounts `http.FileServer(storage)` for the storage root, so `http.FileServer`
  serves directory listings when no `index.html` exists. The gate only checks `id+".xml"`,
  `id+"/"` and exact `podsync.opml`.
- Reproduction on a temp fixture with a feed `news` unpublished through the admin API and a
  synthetic `data/news/e1.mp3`:
  - `GET /news/e1.mp3` returned `404` (gate works for the file).
  - `GET /news/` returned `200` with an HTML listing containing `e1.mp3`.
  - `GET /` returned `200` listing `news/`, `news.xml` and `podsync.opml`, revealing the
    unpublished feed's existence.
- Root-relative publication staging files are created as `podsync.opml.tmp-*`,
  `<feed>.xml.tmp-*` and similar names. They do not match the gate's exact `podsync.opml` or
  `<id>.xml` checks, so a staged unfiltered OPML or RSS file is served from the public listener
  while it exists (and indefinitely if left by an interrupted publish). Directory listing exposes
  the staged names. Media staging files are inside `<feed>/` and are blocked for unpublished
  feeds, but root publication staging is not.
- A feed directory request `/news/` also does not match `strings.HasPrefix(name, id+"/")` because
  `path.Clean` strips the trailing slash.

**Recommended fix:** disable directory listings on the public listener (return 404 for directory
names), treat `name == id` as part of the unpublished namespace, and block storage temporary
names (`.tmp-*`) from public serving or store staging files outside the public root. Add tests for
directory URLs, root listing and staged publication files with an unpublished feed.

**Status:** resolved in `a1e9961`; re-tested 2026-12-18 (see Re-test below).

### SEC-04 — Feed IDs and custom format extensions are unvalidated path components

**Affected:** `cmd/podsync/config.go` (`validate`, `validateCustomFormat`),
`cmd/podsync/feed_import.go`, `services/update/updater.go` / `publisher.go` /
`skip_preview.go` / `signature_rules.go` / `feed_deletion.go`, `pkg/fs/local.go`.

**Evidence and reproduction:**

- Configuration validation validates a feed's URL, cron schedule, hooks, filters and signature
  rules, but does not validate the feed ID (the map key under `[feeds]`) or the
  `custom_format.extension` beyond requiring it to be non-empty. `safeDirName` exists only in
  `cmd/podsync/files.go` for signature uploads and rejects spaces and path separators there, not
  for feed configuration.
- Reproduction with the built binary: `PUT /api/config` with a feed key `../escape` and an
  explicit cron schedule returned `200`, `feeds_added: ["../escape"]`, and `GET /api/v1/library`
  showed `"id":"../escape"` with `rss_url` containing `/../escape.xml`.
- Downstream paths join these unvalidated values directly:
  - publication: `xmlName := fmt.Sprintf("%s.xml", feedConfig.ID)` then
    `Local.BeginPublish` (`filepath.Join(rootDir, name)`) can write outside the storage root;
  - media: `feed.EpisodeName` uses `episode.ID + "." + CustomFormat.Extension`, and
    `episodeMediaPath`, trim temp names and signature paths use it;
  - deletion/cleanup: `Delete(ctx, feedID+".xml")`, `removeEmptyDirs`, and feed folder paths join
    the feed ID directly; `SignatureFilePath` joins feed ID and rule file without
    `safeDirName`.
- An administrator can therefore configure a feed that causes writes, deletes or reads outside
  `storage.local.data_dir` (for example during a publication or cleanup/deletion). The same
  unvalidated extension can produce `..` and separator-containing file names for media and
  temporary processing files.

**Recommended fix:** validate feed IDs at configuration load and admin save/time with a strict
path-safe pattern (allow the documented ID characters, reject separators, `..`, absolute paths
and leading dots); validate `custom_format.extension` as a simple extension token (letters/digits
only, no separators); keep path joins confined with root-relative validation. Add config and
storage tests for traversal feed IDs and extensions.

**Status:** resolved in `a1e9961`; re-tested 2026-12-18 (see Re-test below).

### SEC-05 — `shell = "none"` still runs a shell

**Affected:** `pkg/feed/hooks.go` (`normalizeShell`, `Mode`, `buildCommand`),
`cmd/podsync/config.go` / `cmd/podsync/hooks_allow.go` validation.

**Evidence and reproduction:**

- `normalizeShell("none")` returns `""`, losing the distinction between "unset" and "force
  direct". `buildCommand` then checks `shell == "" && !looksLikeShellCommand(command)`; if the
  single-string command contains spaces or shell metacharacters, `looksLikeShellCommand` is true
  and it falls through to `shellCommand("", command)`, which runs `/bin/sh -c` (or `cmd.exe /C` on
  Windows).
- `Mode()` likewise reports `"shell"` for `shell = "none"` with shell syntax.
- Reproduction with a synthetic hook `Command: ["touch <tmpfile>"], Shell: "none"`:
  `Mode()` returned `shell`, `Invoke` returned `nil`, and the temp file was created. The
  documented behavior (`docs/admin.md` line 533) says `none` forces direct execution.

**Recommended fix:** normalize `"none"` to an explicit force-direct sentinel (or return a
`forceDirect` boolean) used by both `Mode` and `buildCommand`, and add tests that `none` never
invokes a shell for single-string commands with shell syntax.

**Status:** resolved in `a1e9961`; re-tested 2026-12-18 (see Re-test below).

### SEC-06 — Logs and `/api/status` expose unredacted URL/error secrets

**Affected:** `internal/logbuf/logbuf.go` (`sensitiveField`, `Add`),
`services/admin/logs_api.go`, `services/admin/status.go`, `services/update/updater.go`
(`itemLogFields`, feed/update logging), `pkg/ytdl/ytdl.go` logging.

**Evidence and reproduction:**

- `logbuf.Add` redacts only field values whose field name matches a small key-name regex and
  never redacts message text or other field values. `source_url`, `media_url` and `error` do not
  match the regex. `services/admin/logs_api.go` returns those entries unchanged (and
  `/api/logs/download` writes them as plain text).
- `services/update/updater.go` logs `logger.Infof("-> updating %s", feedConfig.URL)` and
  `logger.Infof("Downloading Video Name: %q from %s", episode.Title, episode.VideoURL)`;
  `itemLogFields` adds `source_url` and `media_url` raw. Feed/episode URLs can carry query
  credentials: the `library_test.go` fixture already models a provider error with
  `?key=SECRET`, and P8-1 evidence tests seed a video URL with `?key=SYNTHETIC-VIDEO-SECRET`.
- `/api/status` sets `status.LastFailure = stored.LastFailure` without the redaction used by
  `/api/v1/library` (`redactURLQueries(status.LastFailure)`); `recordFeedRunFailure` stores the
  raw `runErr.Error()` in Badger. A failed provider request can therefore be read from the old
  dashboard API and UI with its API key query intact.
- Evidence storage and Decision Trace are redacted (verified by tests), but the Logs page and
  legacy status endpoint are a separate path with no equivalent redaction.

**Recommended fix:** redact messages and field values centrally (for example apply
`redact.Text`/URL-query stripping in `logbuf.Add` for message and non-safe fields, and to
`FeedStatus.LastFailure` in `/api/status`); avoid logging raw source/media URLs or provider output.
Add tests with synthetic URL queries in log messages/fields and `/api/status`.

**Status:** resolved in `a1e9961`; re-tested 2026-12-18 (see Re-test below).

### SEC-07 — Management database and migration backups have default file permissions

**Affected:** `pkg/mgmtstore/store.go` (`openDB`), `pkg/mgmtstore/migrate.go` (`backup`).

**Evidence and reproduction:**

- `openDB` opens the SQLite file through the driver without pre-creating it with restrictive
  permissions. In the temporary fixture the `management.db` file was created mode `644`
  (`stat -c '%a'`), while the configuration file was `600`. The management store contains bcrypt
  password hashes for local accounts, session token hashes, feed settings, and history.
- `migrate.backup` creates pre-migration backups with `VACUUM INTO ?` and no `chmod`, unlike
  `mgmtstore.Snapshot` which explicitly `chmod 0600`s its target. Migration backups copy the same
  sensitive tables next to the database.

**Recommended fix:** pre-create/open the management database with `0600` (or `chmod` after
creation and on the WAL/SHM files), and `chmod 0600` migration backup files. Add a test that
asserts owner-only permissions on the database and pre-migration backup on Unix platforms.

**Status:** resolved in `a1e9961`; re-tested 2026-12-18 (see Re-test below).

### SEC-08 — Recovery path restrictions bypassed with deprecated `server.data_dir`

**Affected:** `cmd/podsync/config.go` (`validate`), `pkg/recovery/config.go` (`Validate`).

**Evidence and reproduction:**

- In `Config.validate`, `mediaRoot` is captured from `c.Storage.Local.DataDir` before the
  deprecated `server.data_dir` fallback copies `c.Server.DataDir` into `c.Storage.Local.DataDir`.
  `c.Recovery.Validate(mediaRoot, ...)` therefore receives an empty media root when a legacy
  configuration sets only `server.data_dir`, skipping the checks that the vault directory and
  identity file are outside media storage.
- Reproduction with `--check-config` using a legacy config (`server.data_dir = .../media`,
  `recovery.directory = .../media/vault`,
  `recovery.identity_file = .../media/keys/recovery.txt`): returned `Configuration OK` (exit 0).
  The same config with `storage.local.data_dir` set explicitly returned
  `recovery directory and identity must be outside media storage; the identity must also be
  outside the vault` (exit 1).
- Because the public local server serves files under the media data directory, a recovery private
  key placed in legacy media storage can also be served by the public listener if its path is
  known.

**Recommended fix:** resolve deprecated `server.data_dir` into `storage.local.data_dir` before
calling `Recovery.Validate`, and validate recovery paths after all defaults/fallbacks. Add a
config test for the legacy `server.data_dir` case.

**Status:** resolved in `a1e9961`; re-tested 2026-12-18 (see Re-test below).

### SEC-09 — Disable/password-reset session revocation is not atomic with session lookup

**Affected:** `services/admin/users_api.go` (`handleSetDisabled`, `handleSetPassword`),
`pkg/mgmtstore/users.go` (`SetUserDisabled`, `SetPasswordHash`), `pkg/mgmtstore/sessions.go`
(`Session`), `pkg/session/session.go` (`Current`).

**Evidence:**

- Disabling an account calls `SetDisabled` and then `EndSessions` in two separate database
  operations; password reset calls `SetPasswordHash` then `EndSessions` similarly.
- Session validation reads the session row and checks expiry/audience but never checks whether
  the account is disabled or still exists. If `EndSessions` fails (database error or canceled
  request context after the first write) or the process stops between the writes, the disabled or
  reset account's existing session remains usable until its absolute timeout.
- The normal path is covered by tests (`TestDisableEndsSessionsAndBlocksSignIn`,
  `TestResetPasswordEndsSessions`), but the failure/crash window is not.

**Recommended fix:** delete the user's sessions in the same transaction as disabling/resetting,
and/or reject sessions whose local account is disabled/missing during session validation (while
preserving OIDC-only identities). Add a test that simulates a failure between the account update
and session deletion and asserts the old session is refused.

**Status:** resolved in `a1e9961`; re-tested 2026-12-18 (see Re-test below).

## Re-test after fixes (2026-12-18)

Worktree `/home/josh/Projects/github.com/podsync-p8-5` was fast-forwarded to `a1e9961` (fixes
`4e79c48`, `a6052cc`, `ae028f6`, `a85a6ae`, `1de9e66`, `51bdcda`, `796db74`, plus docs). This
re-test was independent: no product code or tests were changed, no provider calls were made,
and only synthetic temporary fixtures under `/tmp/opencode` were used.

| ID | Re-test result | Evidence |
|---|---|---|
| SEC-01 | resolved | Built-binary temp fixture with token arrays, `admin.password_hash` and `oidc.client_secret`: `GET /api/config` returned placeholders only; validate, valid save, invalid save, import (omitted and literal-secret), malformed import and export responses contained no secret values; saving a new `vimeo` secret wrote it to the config file while placeholders kept the token array and password hash; a temp admin server returning secret preview/error/reload_error from a fake store returned masked preview/errors/reload_error for the current secret. |
| SEC-02 | resolved | Temp `pkg/fs` PoC: 11/11 traversal, backslash, encoded-like, absolute, drive, control, dot-segment and repeated-slash names rejected by `Open` and `BeginPublish`; directories rejected; symlink escape failed with `path escapes from parent`; valid nested names with spaces worked. Public HTTP temp server returned 404 with no outside content for encoded backslash/traversal paths. Windows cross-compilation of `pkg/fs`, `services/web` and `pkg/feed` succeeded (`go test -c`); no Windows runtime was available. |
| SEC-03 | resolved | Temp binary with an unpublished `news` feed returned 404 with no leak markers for `/`, `/news`, `/news/`, `/news.xml`, `/news/e1.mp3`, `/other/`, all `.tmp-*`/`.part` staged paths and encoded traversal; published `/other.xml` and `/other/o1.mp3` returned 200; S3 redirect and OPML filtering tests passed. Re-tested again with `web_ui = true` after `7dc7c3e`; see R-01 resolution below. |
| SEC-04 | resolved | Built binary `--check-config` rejected `[feeds."../escape"]` and `extension = "../m4a"` (exit 1, field messages); admin `PUT /api/config` rejected both with `422` at `feeds.<id>` / `feeds.show.custom_format.extension`; admin import rejected the unsafe feed ID with `422`; config file/stored feeds unchanged; valid `my show`, `news.daily` and `m4a` saved with `200`. |
| SEC-05 | resolved | Temp Go PoC: `Shell: "none"` reported `Mode() == direct`, `Invoke` failed without creating the shell marker, and a multi-argument direct command succeeded. Package tests also pass. |
| SEC-06 | resolved | Temp `logbuf` and admin-server module: messages and `source_url`/`media_url`/`error` fields redacted to `https://...?...`, `Authorization: ***`; `/api/logs`, `/api/logs/download` and `/api/status` had zero synthetic secret hits while preserving hosts/paths/status. Temp `ytdl` fake-binary PoC had no URL/output/bearer secret in log output. Existing updater/log/status tests pass. |
| SEC-07 | resolved | Temp Go PoC: pre-created `0644` `management.db` tightened to `0600` on open; fresh DB `0600`; snapshot `0600`; live `-wal`/`-shm` `0600`; built-binary fixture `management.db` was `600`. Tests `TestManagementDatabaseIsPrivate`, `TestMigrationBackupsArePrivate`, `TestSnapshotsArePrivate` and restore/preserved-copy mode assertions passed (Windows tests skip mode bits). |
| SEC-08 | resolved | Built binary `--check-config` with legacy `server.data_dir`: vault and identity inside media failed with `recovery directory and identity must be outside media storage...` (exit 1); identity-only inside legacy media also failed (exit 1); explicit local storage failed (exit 1); valid legacy paths outside media passed (exit 0). Existing recovery config test passes. |
| SEC-09 | resolved | Temp Go PoC: a disabled local account's surviving session row was refused by `Session` and removed; an OIDC-only identity session stayed valid; `SetUserDisabledAndEndSessions` cleared the account session atomically. Existing atomic disable/reset tests, session validation test and admin user/session tests pass. |

Re-test commands: `go test ./pkg/fs ./services/web ./pkg/feed ./services/admin ./cmd/podsync ./pkg/mgmtstore ./pkg/recovery ./internal/logbuf ./services/update ./pkg/ytdl -count=1`; targeted `go test -v -run ...` for the security tests; `go test ./...`; `go test -race ./pkg/fs ./services/web ./pkg/feed ./services/admin ./cmd/podsync ./pkg/mgmtstore ./pkg/recovery ./internal/logbuf`; `node --test services/webui/` (527 passed); `node --test services/admin/ui/` (7 passed); `gofmt -l .` (clean); `golangci-lint run` (0 issues); `go build -o /tmp/opencode/podsync-p8-5-retest ./cmd/podsync`; Windows cross-compilation with `GOOS=windows GOARCH=amd64 go test -c` for `pkg/fs`, `services/web` and `pkg/feed`; plus the synthetic temp PoCs described in the table. For R-01, the tree at `7dc7c3e` was rebuilt to `/tmp/opencode/podsync-p8-5-retest2` and run against a synthetic `/tmp/opencode/p8-5-r01-fixture`; `go test ./...`, targeted `go test -race` and the Node suites were rerun on that tree. Playwright was not rerun by this reviewer; the main session reports it passed on the merged tree.

### Regression R-01 — public `web_ui` page returns 404 (resolved in `7dc7c3e`)

**Affected:** `pkg/fs/local.go` (`Local.Open` special `/index.html` handling),
`services/web/server.go` (`publicFileSystem`, `serveFile`/root directory handling).

**Evidence:** With `server.web_ui = true` and a temp local storage directory, the old binary at
`53a6f84` returned `200` (30,061 bytes) for `/` and `/index.html` (the embedded
`./html/index.html` page). The fixed binary at `a1e9961` returned `404` (19 bytes) for both.
`publicFileSystem.Open` strips the leading slash and passes relative `index.html` to
`Local.Open`, whose special case only checks `/index.html`, and it rejects the directory `/`, so
`http.FileServer` can no longer reach the embedded page. `server.web_ui` is still documented and
`config.toml.example` still sets `web_ui = true`. No test covered this state.

**Recommended fix:** preserve the embedded public page for `/` and `/index.html` when
`web_ui` is enabled without re-enabling directory listings (for example, serve the embedded
page from an explicit route or teach `Local`/`publicFileSystem` to allow the single index page
while rejecting all directory URLs), and add a regression test with `web_ui = true`.

**Status:** resolved in `7dc7c3e`; re-tested 2026-12-18.

**Resolution and re-test:** `7dc7c3e` registers explicit `GET /` and `GET /index.html` handlers
when `server.web_ui` is enabled, serving the embedded `html/index.html` page without re-enabling
directory listings or storage-root index files. A built binary at `7dc7c3e` was run from the
repository root with `server.web_ui = true` and a synthetic local-storage fixture. `/` and
`/index.html` both returned `200`, `30,061` bytes, byte-identical to `html/index.html`
(`cmp` clean, `<title>Podsync</title>`), and did not serve the fixture's storage-root
`index.html` marker. With `server.web_ui = false`, `/` returned `404` and `/index.html` did not
serve the storage-root index after redirects.

With `web_ui = true` and feed `news` unpublished through the admin API (feed `other` published),
`/news`, `/news/`, `/news.xml`, `/news/e1.mp3`, `/other/`, `/news.xml.tmp-123`,
`/news/e1.mp3.tmp-123`, `/other/o1.mp3.part`, `/podsync.opml.tmp-123`, `/..%5Csecret.txt`,
`/news%5C..%5C..%5Csecret.txt` and `/../secret.txt` all returned `404` with no synthetic leak
markers. Published `/other.xml` and `/other/o1.mp3` returned `200`; `/podsync.opml` returned the
filtered OPML without the unpublished feed. `TestPublicWebUIStillServesEmbeddedPage`,
`TestPublicLocalStorageRefusesUnpublishedDirectoriesStagedAndTraversal` and
`TestPublicLocalStorageNeverServesDirectoryListings` pass, along with full Go tests, targeted
race tests, linting and both Node suites. SEC-02/SEC-03 behavior is unchanged; SEC-01 and SEC-04
through SEC-09 were unchanged by `7dc7c3e` (only `services/web/server.go` and
`services/web/security_test.go` changed) and their tests remain passing.

## Controls verified

The following controls were exercised by code inspection and the targeted commands below. All
tests listed passed on the reviewed commit.

- **Sign-in**
  - Local password login: bcrypt compare with dummy hash for missing accounts, 12-character
    minimum on creation/change, listener accounts refused on the admin listener, disabled accounts
    refused, session start only for administrators.
  - Login rate limits: 5 failures per account in 15 minutes lock the account for 15 minutes
    (from every address); 20 attempts per source address in 15 minutes; counters in memory;
    trusted-proxy `X-Forwarded-For` parsing only from listed proxies; recovery administrator
    follows the same limits. Covered by `services/admin` and `pkg/loginlimit` tests.
  - HTTP Basic: bcrypt compare, account/address limits, no browser Basic challenge for page/API
    app requests or media `Range`/`Sec-Fetch-Dest` requests, challenge kept for plain browser
    requests; Basic deprecated in UI.
  - Proxy mode: header accepted only from the direct trusted peer, `X-Forwarded-For` never
    grants trust, missing user header is 401, untrusted address is 403; tested.
  - OIDC: go-oidc verifier checks issuer, audience, signature and expiry; state, nonce and PKCE
    verifier carried in a one-time `__Host-` SameSite=Lax cookie; state/nonce constant-time
    checked; only administrator groups get an admin session; no group means no role; provider
    unreachable leaves local recovery sign-in working. Fake provider tests and Keycloak tests
    (opt-in, not run here) are present.
  - Recovery administrator: created from `admin.password_hash`, follows changed configured hash
    until changed in Podsync, cannot be disabled, sessions end when configured password changes;
    first-run config is `0600` and binds `127.0.0.1`; temporary password is printed to stdout, not
    the log file.

- **Sessions**
  - `Secure`, `HttpOnly`, `SameSite=Strict`, `__Host-` cookie names per audience (`admin`,
    `listener`); session token random 32 bytes, only SHA-256 hash stored.
  - 30-minute idle timeout, 12-hour absolute timeout, expired sessions deleted and refused;
    logout deletes the server-side session; audience mismatch is refused.
  - State-changing requests require `X-Podsync-Admin`; `Sec-Fetch-Site` and same-host `Origin`
    checks reject cross-site/cross-origin writes; login and logout endpoints require the same
    header; static assets served without sign-in are limited to `login.html`, `login.js`,
    `app.css`; sign-in `next` is restricted to local paths.
  - Cookies are only sent over HTTPS or browser-secure localhost; documented.

- **Route authorization and listeners**
  - `TestEveryAdminRouteIsAuthorized` enumerates every registered admin route with all optional
    route groups enabled and checks anonymous 401, listener 403, no-role 403 and administrator
    pass-through; all admin routes sit behind `auth.wrap(requireSameOrigin(authorize(...)))`.
  - `/debug/vars` is on the admin listener only, behind sign-in and administrator check, and
    never on the public listener even when `server.debug_endpoints` is on.
  - Public reads (`/health`, feed XML, OPML, enclosures, artwork) are identical with anonymous,
    listener, admin or Basic credentials; no subscriber credentials or personal `/api/v1/me/...`
    routes exist on the public listener in this branch (`TestNoCredentialOrPersonalRoutes`);
    `private_feed` is only an indexing hint.
  - Public S3 enclosure redirects use one-hour presigned URLs with `Cache-Control: no-store`;
    signing failures return 502 without the reason; bucket public check warns at startup;
    unpublished feeds block signed redirects.
  - Restore maintenance: all requests get 503 while the management store is closed; while a
    restore/rehearsal gate is active reads and operation polling remain available and
    state-changing requests get 409; tests cover these behaviors.
  - Admin static UI and `/app/` shell are behind auth; public sign-in assets contain no admin
    data; admin responses set CSP, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`,
    `Referrer-Policy: no-referrer`, and `Cache-Control: no-store` under `/api/`.

- **Public storage and feed lifecycle**
  - Unpublished feeds return 404 for RSS/enclosures and are filtered from OPML and S3 redirects;
    retired feeds keep serving last published bytes; republish restores addresses and saved OPML
    preference. Tests cover local and fake S3 storage.
  - Range requests serve partial bytes; health is public; media and artwork are public reads by
    design. Findings SEC-02, SEC-03 and SEC-04 cover path traversal, directory/staging exposure
    and unvalidated path components.

- **Backups and restores**
  - Backups are age X25519 encrypted tar streams of `manifest.json` and a `VACUUM INTO` snapshot
    of the management database, with media name/size/SHA-256 manifest; no media bytes or identity
    key in the archive; backup and snapshot files use `0600`; vault directory must be `0700` and
    is refused if group/other-readable.
  - Vault configuration rejects a vault/identity inside media storage and identity inside the
    vault; management database inside the vault is rejected (SEC-08 records the legacy
    `server.data_dir` ordering bypass).
  - Rehearsal checks free space before writing (twice backup size, typed `507` with required and
    available bytes), decrypts into a fresh `rehearsal-*` private directory, verifies the complete
    age stream, archive layout, database SHA-256/size, SQLite integrity/foreign keys, exact schema
    version, and every recorded media checksum; failures remove decrypted files; passing
    rehearsals keep only `report.json`; startup/CLI cleanup removes abandoned temp/rehearsal
    artifacts. Tests cover wrong key, corruption, truncation, schema/checksum mismatch, space
    refusal and cleanup.
  - Restore requires a latest passing rehearsal, a sealed dry-run plan with typed
    `restore <backup ID>`, free space, no other unfinished operation, and re-rehearses/rechecks
    the backup SHA-256 before the swap. The restore window holds the runtime gate (scheduler,
    downloads, hooks, webhooks, state-changing admin requests); post-cutover validation, reload,
    reconciliation and verification run before success; failures roll back the preserved database
    and runtime schedule, or stay in maintenance with the gate held if rollback fails. Tests
    cover success without catch-up, verification/reload/reconcile failures, rollback failure,
    rapid restores and concurrent operations.
  - Findings SEC-07 (database/backup file permissions) and SEC-08 (legacy media-root validation)
    remain open.

- **Probes, webhooks and artwork**
  - Publication probes and webhook sends use `netpolicy.ProbeClient`: exact scheme/host/port
    origin allow-list plus deployment origins; userinfo, trailing dots, paths on allowed origins
    rejected; DNS resolution checked before every dial, every resolved IP checked, address
    connected by numeric IP (DNS rebinding covered); private, loopback, link-local, unspecified,
    multicast, shared `100.64.0.0/10` and non-global-unicast blocked unless explicitly allowed by
    `private_cidrs`; every redirect rechecked and capped at three; no ambient proxy, cookies or
    auth headers; probes bounded to 2 MB and return status/content type/bytes/checksum only;
    webhooks do not follow redirects, bounded to 64 KB payload, and recheck each attempt. Tests
    cover private refusal, DNS rebinding, redirect escape, webhook no-follow and payload/policy.
  - Artwork fetch rejects `file:` and non-HTTP(S), parses content type from bytes (JPEG/PNG/GIF/
    WebP only, no SVG), limits to 5 MB and 15 seconds, caps redirects at three, and refuses
    link-local unicast/multicast, interface-local multicast, multicast and unspecified addresses
    (so cloud metadata link-local is blocked). Loopback and private addresses are intentionally
    allowed by documented P4-6a design for LAN cover art; see Residual observations.

- **Hooks**
  - Deployment-owned `[[hooks.allow]]` names are the only names the admin schema offers; server
    validation rejects unknown names, new literal commands and changed literal commands on
    `PUT /api/config` and `/api/config/validate`; file-defined hooks run only unchanged; duplicate
    allow-list names, invalid names, empty commands, negative timeouts and unsupported shells are
    rejected; multi-argument direct commands with a shell are rejected; hook failures do not fail
    episodes; hooks run sequentially in configuration order; timeout defaults to 60s and kills
    the process (with `WaitDelay`); evidence stores name/index/mode/timeout/outcome/sanitized
    error only; hook environment is built from a fixed safe process allow-list plus the documented
    `EPISODE_FILE`/`FEED_NAME`/`EPISODE_TITLE`/`ERROR_MESSAGE` variables, withholding `PODSYNC_*`
    and other process secrets. Tests cover environment withholding, timeout, ordering, allow-list
    enforcement and evidence redaction. Finding SEC-05 covers `shell = "none"` bypassing the
    direct-execution policy.

- **Evidence, redaction and storage safeguards**
  - Download/hook evidence is sanitized before storage and again for display; URL queries, URL
    userinfo, auth/cookie headers, bearer/basic tokens, secret-like key/value pairs and
    secret-flag arguments are replaced; P8-1 tests cover historical immutability, restart
    durability, trace API redaction and hook failure decisions.
  - Storage findings classify missing/shared/protected/staged/unknown objects separately from
    episode lifecycle; cleanup skips shared/staged objects and recomputes/seals its plan under the
    feed lock; deletion refuses blockers (active operations, recovery operations, protected,
    shared, staged, unknown) and revalidates before commit; tests cover cleanup/deletion staleness,
    concurrency and refusal.
  - Remaining gaps are SEC-04 (path components) and SEC-06 (diagnostic redaction).

## Commands run

All commands were run from `/home/josh/Projects/github.com/podsync-p8-5`; the worktree was clean
before and after, except for this review document and the ticket update.

```sh
go test ./pkg/session ./pkg/authz ./pkg/loginlimit ./pkg/oidcauth \
  ./pkg/recovery ./pkg/netpolicy ./pkg/feed ./pkg/redact ./pkg/restoregate \
  ./pkg/safeguard ./pkg/archive ./services/admin ./services/web ./cmd/podsync ./pkg/mgmtstore
go test ./...
go test -race ./pkg/session ./pkg/loginlimit ./pkg/oidcauth ./pkg/recovery \
  ./pkg/netpolicy ./pkg/feed ./services/admin ./services/web
node --test services/webui/
node --test services/admin/ui/
go build -o /tmp/opencode/podsync-p8-5 ./cmd/podsync
GOOS=windows GOARCH=amd64 go test ./pkg/fs -run TestNonexistent
```

Results: all listed Go packages passed; the race run passed for all listed packages; the full
`go test ./...` passed; `node --test services/webui/` passed 527 tests and
`node --test services/admin/ui/` passed 7 tests; the Windows package cross-compiled.

Synthetic proof-of-concept checks (temporary directories under `/tmp/opencode`, built binary on
loopback ports, synthetic token/password/feed, no provider calls):

- Config API secret leak: `GET /api/config` masked secrets; `POST /api/config/validate`,
  `PUT /api/config` and `POST /api/config/import` returned `synthetic-secret-key-abc` and the
  synthetic admin password hash in responses.
- Feed ID traversal acceptance: `PUT /api/config` accepted `../escape` and `GET /api/v1/library`
  returned it.
- Public directory listing/unpublished gate: unpublished `news` returned 404 for
  `/news/e1.mp3` but 200 directory listings for `/news/` (showing `e1.mp3`) and `/` (showing
  `news/`, `news.xml`, `podsync.opml`).
- Hook `shell = "none"`: a synthetic hook with `Shell: "none"` and a shell-like command reported
  mode `shell`, returned no error, and created its temp file (proving `/bin/sh -c` ran).
- Management database permissions: `stat -c '%a' management.db` returned `644` while the config
  file was `600`.
- Legacy recovery path validation: `podsync --check-config` returned `Configuration OK` for
  vault/identity under legacy `server.data_dir` and refused the same configuration with explicit
  `storage.local.data_dir`.

## Areas not verified

- Windows runtime execution for SEC-02 was not available in this Linux review; the finding is
  based on the Go standard library's Windows path semantics and the direct code path, with a
  successful Windows cross-compilation only.
- Opt-in real Keycloak tests (`PODSYNC_KEYCLOAK_ISSUER`) and opt-in real S3/RustFS tests
  (`PODSYNC_S3_TEST_ENDPOINT`) were not run because no external services/containers were used.
  Fake-provider, fake-S3 and unit tests passed.
- No real provider requests, S3 servers, webhook receivers, or developer config/data were used;
  all PoCs used synthetic fixtures and temporary directories.
- The phase 4 listener app/personal routes (`/api/v1/me/...`) are not present in this branch;
  only the public server's absence of those routes and the admin listener's refusal of listener
  sessions were verified.
- Playwright/browser and accessibility suites were not rerun for this security review; the
  committed Go and Node unit tests were run. No fuzzing or long-running soak/race beyond the
  listed test runs was performed.

## Residual observations (documented design, not counted as findings)

- **Artwork fetch allows loopback and private destinations by design.** `artworkClient` rejects
  link-local/multicast/unspecified addresses (including cloud metadata) but intentionally allows
  loopback and RFC1918 addresses for LAN cover art (`docs/tickets/P4-6a-library.md`). If feed
  metadata is ever attacker-influenced, consider applying `[outbound]` policy or a separate
  explicit exception list to artwork. Link-local metadata protection and image content sniffing
  were verified.
- **HTTP Basic keeps using `admin.password_hash` after an Account-page password change.** This is
  documented in `docs/admin.md` and ADR 0001; changing the local account password does not revoke
  the configured Basic credential until `admin.password_hash` is changed and Podsync restarts.
- **S3 `serve = "bucket"` remains the default public-bucket behavior.** `serve = "podsync"` is
  opt-in, signs episode redirects for one hour and warns at startup if the bucket answers
  anonymous requests; this matches the P3-5 decision.
- **OIDC issuer URLs are allowed over HTTP** by validation (`isHTTPURL`); deployments should use
  HTTPS so client secrets and codes are not sent in clear text.
