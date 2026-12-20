# Deployment instructions

How to deploy the release candidate at `247bb55e4343e1ff67a6c6caa82636be5115919e` and its follow-up
release-package commits. This guide is specific to this release: it includes the admin interface
at `/app/`, management store migrations through schema 24, the Recovery Vault and the hook
allow-list. For the full option reference see `docs/admin.md`, `docs/s3.md`,
`docs/getting-started.md` and `config.toml.example`.

**Do not deploy without the written approval in `docs/release/approval.md`.** Run
`scripts/check-release-approval.sh` (or `make release-check`) before building or promoting an
artifact. The release workflow refuses to publish a `v*` tag until that check passes. See
[Release gate](#12-release-gate).

## 1. Prerequisites

- **Go 1.25 or newer** when building from source.
- **`yt-dlp`** on `PATH` (or `downloader.custom_binary`), for media downloads.
- **`ffmpeg`** on `PATH`, for audio conversion and media processing.
- **`ffprobe`** on `PATH` when audio-signature trimming or SponsorBlock processing is enabled.
- **`age`/`age-keygen`** on the operator machine (not Podsync) to create Recovery Vault keys.
- **Docker** only if you deploy the container image.
- **Node.js 20+** only for the browser and UI test suites, not for running Podsync.

The Docker image includes `yt-dlp`, `ffmpeg`, `python3`, `deno` and `ca-certificates`.

## 2. Get the artifacts

The release workflow (`.github/workflows/release.yml`) runs when a `v*` tag is pushed. It builds
and pushes the container image `ghcr.io/mxpv/podsync:<tag>` and `:latest`, and GoReleaser publishes
archives for Linux, macOS and Windows with `checksums.txt`.

Build locally instead:

```sh
make build            # bin/podsync and bin/audiosplitdetect
make docker           # localhost/podsync:latest
```

Or build the image directly:

```sh
docker build -t podsync:release .
```

The image runs `/app/podsync` from `/app`. It includes `html/index.html` for the legacy public
`web_ui` page and `config.toml.example`.

## 3. Prepare directories

Keep configuration, databases, media and backups separate and owned by the Podsync user:

| Path | Purpose | Notes |
|---|---|---|
| `/etc/podsync/config.toml` | Configuration file (TOML, YAML or JSON) | Directory must be writable for atomic saves; single-file bind mounts rewrite in place |
| `/var/lib/podsync/db` | Badger episode database (`[database] dir`) | Holds episode metadata and state |
| `/var/lib/podsync/db/management.db` or `[database] management_file` | Management SQLite store | Created `0600`; migrations run at startup |
| `/var/lib/podsync/engines` | Kept yt-dlp versions when self-update is on | Beside the management database |
| `/var/lib/podsync/data` | Local media and feed files (`storage.local.data_dir`) | Public files; keep outside config and databases |
| `/backups/podsync` | Recovery Vault (`[recovery] directory`) | Created `0700`; must be outside media storage and not contain the management database |

The management database defaults to `management.db` in the directory that holds `[database] dir`.
It, its `-wal`/`-shm` sidecars, migration backups (`<db>.pre-vNNNN.<timestamp>.bak`), snapshots and
restore copies are owner-only (`0600`). Existing files are tightened on open where possible.

Configuration files and databases must be outside the media root. The Recovery Vault directory,
the management database and the `identity_file` must not overlap.

## 4. Configure

Start from `config.toml.example` or let Podsync create a minimal file on first start. The
release adds the admin interface on its own port; keep that port off the public network.

Minimal production shape:

```toml
[server]
port = 8080
hostname = "https://pods.example.com"
# path = "podsync"          # optional reverse-proxy path prefix
# web_ui = false            # legacy public OPML listing at /index.html; off unless needed
# tls = true                # direct TLS, or terminate at the proxy
# certificate_path = "/etc/podsync/tls/fullchain.pem"
# key_file_path = "/etc/podsync/tls/privkey.pem"

[storage]
type = "local"

[storage.local]
data_dir = "/var/lib/podsync/data"

[tokens]
youtube = "env:PODSYNC_YOUTUBE_API_KEY"
# vimeo = "env:PODSYNC_VIMEO_API_KEY"
# soundcloud = "env:PODSYNC_SOUNDCLOUD_API_KEY"

[admin]
enabled = true
bind_address = "127.0.0.1"   # or the private address the reverse proxy reaches
port = 8081                  # must differ from server.port
auth = "proxy"               # or "password"
trusted_proxies = ["172.18.0.10"]
user_header = "Remote-User"
# username = "admin"
# password_hash = "$2a$10$..."   # auth = "password", from podsync --hash-password

[database]
dir = "/var/lib/podsync/db"

[downloader]
self_update = false
timeout = 15
```

Configuration has two tiers (decision `0008`):

- **Management database:** `[feeds]`, `[cleanup]`, `downloader.self_update` and
  `downloader.timeout`. They are imported from the file on first start. After that, edit them in
  the admin interface, or edit the file and run `podsync --reimport` (preview) then
  `podsync --reimport --apply` and reload with `SIGHUP` or a restart. Re-import never removes a
  feed.
- **Configuration file or environment:** everything else. Deployment settings such as `[server]`,
  `[storage]`, `[database]`, `[admin]`, `[outbound]`, `[hooks]`, `[recovery]`, `[oidc]` and
  `[access]` are read-only in the admin interface and need a restart when changed.

Secrets (`[tokens]`, `admin.password_hash`, `oidc.client_secret`) can be literal values, or
references `env:NAME` / `file:/path`. Environment variables such as `PODSYNC_YOUTUBE_API_KEY` and
`PODSYNC__<SECTION>__<KEY>` override the file. Saving a secret from the admin interface rewrites
the file in a standard format and drops hand-written comments; the previous version stays in
History (`<config>.bak.<UTC time>`, last 10 versions, owner-only).

### Admin authentication and HTTPS

- **`proxy` (recommended):** the reverse proxy authenticates the user and sets `user_header`.
  Podsync accepts the request only when the TCP peer is in `trusted_proxies` and the header is
  non-empty. Never route the admin port through the proxy without authentication, never publish
  the admin port, and keep `trusted_proxies` narrow. List loopback as both `127.0.0.1` and `::1`
  if you test locally.
- **`password`:** HTTP Basic plus browser sign-in at `/login.html`. Create the hash with
  `podsync --hash-password` (or `docker run --rm -i <image> --hash-password`). Passwords are at
  least 12 characters. Five failed sign-ins per account in 15 minutes lock the account for 15
  minutes; one address may fail 20 times in 15 minutes. Put a reverse proxy's address in
  `trusted_proxies` so limits apply to the real client. Use HTTPS.
- **OIDC:** configure `[oidc]` (`issuer_url`, `client_id`, `client_secret`, `admin_redirect_url`,
  `groups_claim`) and `[access]` (`administrator_groups`, `listener_groups`). Only members of an
  administrator group enter the admin interface. The recovery administrator can still use its
  password. Use an HTTPS issuer URL; validation permits HTTP, which sends codes and secrets in
  clear text.
- **Sessions:** the admin session cookie is `Secure`. Browsers keep it over HTTPS, or on
  `localhost` and `127.0.0.1`. A session lasts 30 minutes idle and at most 12 hours. Browsers
  opening the admin interface are redirected to `/login.html`; Basic remains for scripts.

Example reverse-proxy shape: route `podsync-admin.example.com` to the admin port with the
provider's authentication include that sets `Remote-User`, and keep the public podcast hostname
on port 8080. Complete SWAG and oauth2-proxy examples are in `docs/admin.md`.

## 5. First start and setup

```sh
podsync --config /etc/podsync/config.toml --check-config
podsync --config /etc/podsync/config.toml
```

When the config path does not exist, Podsync writes a minimal configuration that enables only the
admin interface on `127.0.0.1:8081` and prints the address, the `admin` username and a temporary
password once. Sign in and open **First-run setup** (`/app/setup`, or the Setup tab in the legacy
interface): set global retention, optionally upload a Rumble `cookies.txt`, and choose your own
admin password. Then add feeds in **Add feed** or configure tokens/storage/server options in the
settings editor. Changes to `[admin]` take effect after a restart, which also ends sessions started
with the temporary password.

The temporary password is printed only to the startup terminal. Do not paste it into tickets or
expose port 8081 directly.

Useful checks:

```sh
curl -f http://127.0.0.1:8080/health
curl -f http://127.0.0.1:8080/example.xml
podsync --config /etc/podsync/config.toml --reimport
```

## 6. Storage

### Local storage

The default. `[storage.local] data_dir` holds feed XML, OPML, media and signature files. Publication
writes are staged into temporary sibling files and atomically renamed. With `server.web_ui = true`,
the legacy public listing page is served at `/` and `/index.html` from the embedded
`html/index.html` (run Podsync from a directory containing `html/index.html`, as the Docker image
does); directory listings, staged temp files and unpublished-feed paths are refused.

### S3

Set `[storage] type = "s3"` and `[storage.s3]` (`endpoint_url`, `region`, `bucket`, `prefix`,
`force_path_style`). Credentials come from the AWS credential chain
(`AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`), never the config file.

- `serve = "bucket"` (default): the bucket or CDN serves feeds and episodes; the bucket must allow
  anonymous reads and `server.hostname` points at it.
- `serve = "podsync"`: Podsync serves feeds and OPML and redirects episode downloads to signed URLs
  valid for one hour. The bucket can stay private, `server.hostname` points at Podsync, and
  startup warns if the bucket answers anonymous requests.

To move local storage to S3, stop Podsync and external writers, then preview and apply:

```sh
podsync --config config.toml --migrate-storage destination.toml
podsync --config config.toml --migrate-storage destination.toml --apply
```

The migration requires `serve = "podsync"`, verifies read-back checksums, writes checkpoints,
updates the active config with a `<config>.bak.storage-<hash>` backup, and always retains the
source files. It is local-to-S3 only; there is no source deletion. Admin audio tools still need
local media. See `docs/s3.md`.

### Recovery Vault

Create an age key pair off the Podsync volumes, configure the vault, and create a backup:

```sh
age-keygen -o /secure/podsync-recovery.txt     # keep off Podsync's data volumes
```

```toml
[recovery]
directory = "/backups/podsync"
recipient = "age1..."
identity_file = "/secure/podsync-recovery.txt"  # needed to rehearse and restore
```

```sh
podsync --config config.toml --backup
podsync --config config.toml --rehearse-backup <backup-id>
```

Backups hold the management database and a media checksum manifest, not media. Rehearse before a
restore; the admin workspace `/app/recovery-vault` can create, rehearse and restore. A restore
swaps only the management database, holds the runtime gate, validates and reconciles, and rolls
back on post-swap failure. See `docs/admin.md` and `docs/release/rollback.md`.

## 7. Hooks, outbound policy and Rumble

- **Hooks:** deployment settings in `[[hooks.allow]]` name the commands feeds may run. The admin
  interface can only select an allowed name; commands typed into the legacy command field are
  refused. Multi-argument hook commands run directly; a single-string command may select a shell
  with `shell = "sh"`, `"cmd"`, `"powershell"` or `"pwsh"`. `shell = "none"` forces direct
  execution. Hooks receive only a documented safe environment allow-list plus their documented
  variables; `PODSYNC_*` secrets are withheld.
- **Outbound probes:** `[outbound] allowed_origins` and `private_cidrs` decide where the
  Publication Inspector may probe. `server.hostname` is allowed automatically. Private, loopback
  and link-local addresses are refused unless listed. Changes apply after restart.
- **Rumble:** mount `cookies.txt` at `providers.rumble.cookies_file` with mode `0600`; it is read on
  each Rumble update and never logged. Replace the file to refresh an expired session.
- **Audiobookshelf:** requires local storage and the same filesystem; configure
  `[audiobookshelf] podcast_root` and per-feed `[feeds.<id>.audiobookshelf]`.
- **Signatures:** `[signatures] root_dir` defaults to `PODSYNC_SIGNATURES_DIR` or the local storage
  `data_dir`; rules are configured per feed. `ffmpeg` and `ffprobe` are required when used.

## 8. Docker

Mount the configuration **directory** (so atomic saves work), plus data, database and vault:

```sh
docker run -d --name podsync \
  -p 127.0.0.1:8080:8080 \
  -v /srv/podsync/config:/app/config \
  -v /srv/podsync/data:/app/data \
  -v /srv/podsync/db:/app/db \
  -v /srv/podsync/backups:/backups \
  -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY \
  ghcr.io/mxpv/podsync:vX.Y.Z \
  --config /app/config/config.toml
```

Do not publish the admin port; reach it only from the reverse proxy network. The image's working
directory `/app` contains `html/index.html`, so `server.web_ui = true` works. The image entrypoint
is `/app/podsync` with default argument `--no-banner`.

## 9. Upgrade procedure

1. Confirm `scripts/check-release-approval.sh` passes for the revision or tag you are deploying.
2. Stop Podsync cleanly.
3. Back up the configuration file, the management database (and any `-wal`/`-shm` files), and the
   Badger database directory. Podsync also writes a pre-migration backup before each migration,
   but only after the new binary opens the store.
4. Install the new binary or pull the new image tag.
5. Run `podsync --config <path> --check-config`; fix any rejected key or path before starting.
6. Start Podsync. It applies pending management store migrations (currently up to schema 24) and
   logs each pre-migration backup path. A fresh database at version 0 writes none.
7. Verify `/health`, a feed XML, sign-in to `/app/`, and that feeds and settings appear. Run
   `podsync --reimport` if the file has feed changes you intend to apply.
8. Read the startup log for schema repairs: reconciliation records `feed_state_corrected` events
   when it repairs a feed's schedule or update gate.

An older binary refuses a database with a newer schema. To downgrade, see
`docs/release/rollback.md`.

## 10. Run modes

| Command | Purpose |
|---|---|
| `podsync --config FILE` | Normal service: public server and, if enabled, admin and scheduler |
| `podsync --config FILE --headless` | One update of every feed, then exit (no web server) |
| `podsync --config FILE --check-config` | Validate the configuration and exit |
| `podsync --config FILE --init` | Write a starter configuration and exit |
| `podsync --hash-password` | Print a bcrypt hash for `admin.password_hash` |
| `podsync --config FILE --reimport` | Preview configuration re-import; add `--apply` to write |
| `podsync --config FILE --backup` | Create an encrypted management backup and exit |
| `podsync --config FILE --rehearse-backup ID` | Rehearse a backup in isolation; never restores |
| `podsync --config FILE --migrate-storage DEST` | Preview (or with `--apply`, perform) local-to-S3 migration |
| `--debug` / `--no-banner` / `--no-config-watch` | Logging and reload controls |

The configuration file watcher reloads reloadable settings; `SIGHUP` always reloads. `[admin]`,
`[server]`, `[storage]`, `[database]`, `[downloader]`, `[log]`, `[signatures]`, `[audiobookshelf]`
and `[outbound]` changes need a restart.

## 11. Observability

- `GET /health` on the public server: overall status, recent failed episode count and failure
  categories. Never returns raw provider errors.
- `GET /debug/vars` on the admin server behind sign-in when `server.debug_endpoints = true`.
- Logs: stdout or `[log]` file with rotation. The admin **Logs** view keeps the newest 10,000
  entries in memory and redacts URL queries, credentials, bearer tokens and secret-like values;
  `/api/logs` and `/api/logs/download` return redacted data.
- Each feed run carries an `execution_id` in logs and persisted history. See
  `docs/observability.md`.

## 12. Release gate

`docs/release/approval.md` is the written approval record. It must name the repo owner, the
approval date and the released revision, with `status: approved`.

```sh
scripts/check-release-approval.sh          # checks HEAD against the approval record
scripts/check-release-approval.sh <rev>    # checks a specific revision
make release-check                          # same as the first command
```

The script fails while the record is pending, when the owner or date is missing, when the named
revision is not an ancestor of the revision being released, or when a product file changed after
the approved revision (only release-package files under `docs/` and `scripts/`, plus
`.github/workflows/release.yml`, `Makefile` and `README.md`, may follow it). `.github/workflows/release.yml` runs it in a `release-approval` job that the
`publish` job depends on, so pushing a `v*` tag does not publish images or artifacts without a
passing approval record for that commit. There is no host deployment pipeline; the operator still
runs this check before installing an artifact by hand.

## 13. Deployment checklist

- [ ] `scripts/check-release-approval.sh <tag-or-revision>` passes.
- [ ] `podsync --check-config` passes on the target host.
- [ ] Config directory, media, database and vault are separate, owned by the service user, and
      backed up.
- [ ] Admin port is not public; proxy mode has narrow `trusted_proxies` and a header-overwriting
      proxy; HTTPS is used; OIDC uses an HTTPS issuer.
- [ ] Tokens and secrets come from environment or secret files, not the repository.
- [ ] `[hooks.allow]` lists only commands you intend feeds to run.
- [ ] `[outbound]` allows only the origins and private ranges probes need.
- [ ] Recovery Vault key is stored off Podsync's volumes; a backup and a passing rehearsal exist.
- [ ] Automatic yt-dlp self-update is off or intentionally enabled.
- [ ] After upgrade: `/health` is healthy, a feed and episode load, `/app/` sign-in works, and
      no configuration or migration errors appear in the log.
