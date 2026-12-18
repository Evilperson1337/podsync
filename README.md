# Podsync

![Podsync](docs/img/logo.png)

[![](https://github.com/mxpv/podsync/workflows/CI/badge.svg)](https://github.com/mxpv/podsync/actions?query=workflow%3ACI)
[![Nightly](https://github.com/mxpv/podsync/actions/workflows/nightly.yml/badge.svg)](https://github.com/mxpv/podsync/actions/workflows/nightly.yml)
[![GitHub release (latest SemVer)](https://img.shields.io/github/v/release/mxpv/podsync)](https://github.com/mxpv/podsync/releases)
[![Go Report Card](https://goreportcard.com/badge/github.com/mxpv/podsync)](https://goreportcard.com/report/github.com/mxpv/podsync)
[![GitHub Sponsors](https://img.shields.io/github/sponsors/mxpv)](https://github.com/sponsors/mxpv)
[![Patreon](https://img.shields.io/badge/support-patreon-E6461A.svg)](https://www.patreon.com/podsync)

Podsync - is a simple, free service that lets you listen to any YouTube / Vimeo channels, playlists or user videos in
podcast format.

Podcast applications have a rich functionality for content delivery - automatic download of new episodes,
remembering last played position, sync between devices and offline listening. This functionality is not available
on YouTube and Vimeo. So the aim of Podsync is to make your life easier and enable you to view/listen to content on
any device in podcast client.

## ✨ Features

- Works with YouTube, Vimeo, SoundCloud, Twitch, and Rumble.
- Supports feeds configuration: video/audio, high/low quality, max video height, etc.
- mp3 encoding
- Update scheduler supports cron expressions
- Concurrent feed updates with per-feed deduplication and bounded execution.
- Provider-scoped execution limiting for expensive integrations such as Rumble.
- Episodes filtering (match by title, duration).
- Feeds customizations (custom artwork, category, language, etc).
- OPML export.
- Supports episodes cleanup (keep last X episodes).
- Configurable hooks for custom integrations and workflows.
- One-click deployment for AWS.
- Runs on Windows, Mac OS, Linux, and Docker.
- Supports ARM.
- Automatic yt-dlp self update.
- Supports API keys rotation.

## 📋 Dependencies

If you're running the CLI as binary (e.g. not via Docker), you need to make sure that dependencies are available on
your system. Currently, Podsync depends on `yt-dlp` ,  `ffmpeg`, and `go`.

If you enable audio-signature trimming or SponsorBlock-based media processing, `ffprobe` must also be available on `PATH`.

On Mac you can install those with `brew`:
```
brew install yt-dlp ffmpeg go
```

## 📖 Documentation

- [How to get Vimeo API token](./docs/how_to_get_vimeo_token.md)
- [How to get YouTube API Key](./docs/how_to_get_youtube_api_key.md)
- [Podsync on QNAP NAS Guide](./docs/how_to_setup_podsync_on_qnap_nas.md)
- [Schedule updates with cron](./docs/cron.md)
- [Audio signature detection](./docs/audio_signature_detection.md)
- [Audio signature examples (Windows)](./docs/audio_signature_examples.md)
- [Finding a repeated intro or outro](./docs/repeated-clips.md)
- [Silence shortening](./docs/silence.md)
- [SponsorBlock](./docs/sponsorblock.md)
- [Runtime architecture](./docs/runtime_architecture.md)
- [Observability and operations](./docs/observability.md)
- [Getting started](./docs/getting-started.md)
- [Audiobookshelf hardlink export](./docs/audiobookshelf.md)
- [Admin interface](./docs/admin.md)
- [Release package: notes, deployment and rollback](./docs/release/README.md)
- [Rumble feeds and Premium episodes](./docs/rumble.md)

## 🌙 Nightly builds

Nightly builds uploaded every midnight from the `main` branch and available for testing:

```bash
$ docker run -it --rm ghcr.io/mxpv/podsync:nightly
```

### 🔑 Access tokens

In order to query YouTube or Vimeo API you have to obtain an API token first.

- [How to get YouTube API key](https://elfsight.com/blog/2016/12/how-to-get-youtube-api-key-tutorial/)
- [Generate an access token for Vimeo](https://developer.vimeo.com/api/guides/start#generate-access-token)

## ⚙️ Configuration

On the first launch, Podsync creates a minimal configuration file that only enables a local,
password-protected admin UI on `127.0.0.1:8081`, and prints its address and a temporary password.
Sign in, add your first feed and your own password on the Setup tab, and configure everything
else on the Configuration tab; you do not need to write the configuration by hand. See
[Getting started](./docs/getting-started.md) for the complete first-run flow.

You can still create or maintain a configuration file manually (for instance `config.toml`). See
[config.toml.example](./config.toml.example) for all possible configuration keys available in Podsync.

Configuration files can be written in TOML (default), YAML (`.yaml`/`.yml`) or JSON (`.json`); the format is chosen by the file extension, and every format uses the same keys and nesting. When the default `config.toml` does not exist, Podsync also looks for `config.yaml`, `config.yml` or `config.json` next to it. Unknown keys are rejected at startup in every format. For example, in YAML:

```yaml
server:
  port: 8080
tokens:
  youtube: PASTE YOUR API KEY HERE
feeds:
  ID1:
    url: https://www.youtube.com/channel/UCxC5Ls6DwqV0e-CYcAKkExQ
    update_period: 12h
```

Minimal configuration would look like this:

```toml
[server]
port = 8080

[storage]
  [storage.local]
  # Don't change if you run podsync via docker
  data_dir = "/app/data/"

[tokens]
youtube = "PASTE YOUR API KEY HERE" # See config.toml.example for environment variables

[feeds]
    [feeds.ID1]
    url = "https://www.youtube.com/channel/UCxC5Ls6DwqV0e-CYcAKkExQ"

    [feeds.RUMBLE_VIDEOS]
    url = "https://rumble.com/c/DrDisrespect"

    [feeds.RUMBLE_LIVE]
    url = "https://rumble.com/c/StevenCrowder/livestreams"
```

If you want to hide Podsync behind reverse proxy like nginx, you can use `hostname` field:

```toml
[server]
port = 8080
hostname = "https://my.test.host:4443"

[feeds]
  [feeds.ID1]
  ...
```

Server will be accessible from `http://localhost:8080`, but episode links will point to `https://my.test.host:4443/ID1/...`

### Update execution model

Podsync now runs feed updates with bounded concurrency. Different feeds may run in parallel, while the same feed is deduplicated if it is already queued or in-flight. Runtime queue and active-update counters are exported through `/debug/vars` on the admin interface, behind admin sign-in, when debug endpoints are enabled.

For providers with stricter operational characteristics, Podsync can also apply provider-scoped execution limits. The current runtime limits Rumble feed execution more conservatively than the general worker pool so scraping-heavy jobs do not overwhelm the system.

Each scheduled feed run also carries a durable `execution_id` through the scheduler and updater logs, making it easier to trace one feed run end-to-end.

### Episode lifecycle and failures

Episodes now move through richer persisted states such as `planned`, `downloading`, `processing`, `stored`, and `published`. Failures persist retry metadata including last error, timestamp, retry count, and failure category. The [`/health`](services/web/server.go) endpoint reports recent failures by category.

If Podsync encounters interrupted work on startup or before a new run, incomplete transient states are reconciled back into explicit retryable error state so operators can reason about recovery more directly.

### Hook execution

Hook commands are now platform-aware. Multi-argument commands execute directly. Single-string commands can use explicit shell selection with `shell = "cmd"`, `shell = "powershell"`, `shell = "pwsh"`, or `shell = "sh"`. Shell-like single-string commands without an explicit shell use the platform default.

### Signature configuration

Audio signature trimming is built into the standard binary and Docker image. Configure rules per feed:

```toml
[[feeds.ID1.signature_rules]]
file = "intro.wav"          # relative to <signatures_root>/ID1/signatures/, or absolute
action = "cut_before"

[[feeds.ID1.signature_rules]]
file = "ad_break.wav"
action = "remove_segment"
post = 60
max_matches = 10
```

Rules are validated at startup, including whether each signature file exists. The signatures root defaults to the local storage `data_dir`, and can be set with `[signatures] root_dir` or `PODSYNC_SIGNATURES_DIR`. A legacy per-feed `rules.json` is still read for feeds without `signature_rules`. When any feed uses signature trimming (or SponsorBlock), Podsync checks for `ffmpeg` and `ffprobe` at startup. See [Audio signature detection](./docs/audio_signature_detection.md) for all fields.

### Storage publication semantics

Local storage writes are now staged into sibling temporary files and atomically renamed into place. S3 publication uses a staged upload followed by publish copy, making backend-specific publication behavior explicit and reducing partially visible output risk.

Publication activity is also persisted through summary metadata so XML/OPML build counts and last publication timestamps survive restarts.

Podsync now also uses an explicit staged publish helper above [`fs.Storage`](pkg/fs/storage.go) for media and publication artifacts. Content is staged, minimum-size validated where appropriate, and only then committed to the underlying backend.

### Audiobookshelf export

Podsync can hardlink finalized episodes into an existing Audiobookshelf podcast directory, so no extra disk space is used. Export is opt-in, requires local storage, and requires both paths to be on the same filesystem. Podsync never falls back to copying.

```toml
[audiobookshelf]
enabled = true
podcast_root = "/data/media/podcasts"

[feeds.doctrine.audiobookshelf]
enabled = true
directory = "Doctrine"
```

The Audiobookshelf directory mirrors Podsync in both directions: episodes removed by Podsync cleanup (or deleted from Podsync storage) are removed from Audiobookshelf, and episodes deleted in Audiobookshelf are removed from Podsync. Podsync only deletes files it can verify are its own hardlinks. See [Audiobookshelf hardlink export](./docs/audiobookshelf.md) for Docker/Unraid mappings and validation steps.

### Admin interface

An optional, authenticated admin interface runs on its own port (default 8081), separate from the public podcast server. It shows each feed's schedule, last run, errors, episode counts and Audiobookshelf export, and edits every configuration option: changes are validated, saved to the configuration file (with the previous version kept for one-click restore) and applied immediately. Secrets are write-only, and hand edits are detected rather than overwritten. It is designed to sit behind an authenticating reverse proxy such as SWAG with Authelia, Authentik or Keycloak (via oauth2-proxy), with a password mode as a fallback:

```toml
[admin]
enabled = true
auth = "proxy"
trusted_proxies = ["172.18.0.10"]   # your reverse proxy
```

Do not publish the admin port directly. See [Admin interface](./docs/admin.md) for SWAG examples and security notes.

### Reloading the configuration

Feeds, the global `[cleanup]` policy, `downloader.self_update` and `downloader.timeout` are kept in the management database. On its first start, Podsync imports them from the configuration file. After that, edit them in the [admin interface](./docs/admin.md#where-settings-live), or edit the file and re-import it:

```bash
podsync --config config.toml --reimport          # print what would be added or changed; writes nothing
podsync --config config.toml --reimport --apply  # write it, then send SIGHUP (or restart) to apply
```

A re-import adds and updates feeds. It never removes one: a feed you delete from the file keeps running until you remove it in the admin interface. Until you re-import, Podsync ignores file edits to these settings and logs one warning per feed each time it starts.

The rest of the file (server, storage, tokens and other deployment settings) is still read from the file. Podsync checks the file every few seconds and reloads it after a change, and it also reloads on `SIGHUP` (`docker kill -s HUP <container>`).

- **Applied immediately:** API tokens and the Rumble cookies file from the file, and feeds and the `[cleanup]` policy when they change in the management database (an admin save, or `SIGHUP` after a re-import). A new feed gets an initial update right away.
- **Needs a restart:** `[server]`, `[storage]`, `[database]`, `[downloader]`, `[log]`, `[signatures]` and the global `[audiobookshelf]` section. Podsync logs a warning when these change.
- **Invalid changes are rejected:** if the edited file does not load (a typo, a half-saved file), Podsync logs why and keeps running with the previous configuration.
- Removing a feed stops its updates. Its downloaded episodes stay in storage.
- Disable file watching with `--no-config-watch` (or `PODSYNC_NO_CONFIG_WATCH=true`); `SIGHUP` still reloads.

In Docker, mount the directory that contains the configuration rather than the file itself: many editors save by replacing the file, and a single-file bind mount keeps showing the old version inside the container.

```bash
docker run -v /srv/podsync/config:/app/config -e PODSYNC_CONFIG_PATH=/app/config/config.toml ...
```

### 🌍 Environment Variables

Podsync supports the following environment variables for configuration and API keys:

| Variable Name                | Description                                                                               | Example Value(s)                              |
|------------------------------|-------------------------------------------------------------------------------------------|-----------------------------------------------|
| `PODSYNC_CONFIG_PATH`        | Path to the configuration file (used when `--config` is not passed)                      | `/app/config.toml`                            |
| `PODSYNC_YOUTUBE_API_KEY`    | YouTube API key(s), space-separated for rotation                                          | `key1` or `key1 key2 key3` |
| `PODSYNC_VIMEO_API_KEY`      | Vimeo API key(s), space-separated for rotation                                            | `key1` or `key1 key2`        |
| `PODSYNC_SOUNDCLOUD_API_KEY` | SoundCloud API key(s), space-separated for rotation                                       | `soundcloud_key1 soundcloud_key2`             |
| `PODSYNC_TWITCH_API_KEY`     | Twitch API credentials in the format `CLIENT_ID:CLIENT_SECRET`, space-separated for multi | `id1:secret1 id2:secret2`                     |
| `PODSYNC__<SECTION>__<KEY>`  | Override any configuration key (see below)                                                | `PODSYNC__SERVER__PORT=9000`                  |

#### Overriding configuration keys

Any configuration key can be set from the environment with `PODSYNC__` followed by the key path, using a double underscore between levels. Overrides apply on top of the configuration file, whatever its format:

```bash
PODSYNC__SERVER__PORT=9000                      # [server] port
PODSYNC__SERVER__HOSTNAME=https://pod.example.com
PODSYNC__STORAGE__LOCAL__DATA_DIR=/data/podsync  # [storage.local] data_dir
PODSYNC__TOKENS__YOUTUBE="key1 key2"             # space-separated keys rotate
PODSYNC__FEEDS__DOCTRINE__PAGE_SIZE=5            # [feeds.doctrine] page_size
PODSYNC__FEEDS__DOCTRINE__YOUTUBE_DL_ARGS="--embed-thumbnail,--no-mtime"  # comma-separated lists
```

- Names are case-insensitive. A feed ID that already exists in the file keeps its spelling (`DOCTRINE` matches `[feeds.Doctrine]`); a new feed ID from the environment is lowercase.
- Values are converted to the option's type: numbers, `true`/`false`, durations such as `6h`, and comma-separated lists. Lists of tables, such as `signature_rules` and hooks, can only be set in the file.
- An unknown key or an invalid value stops startup with an error that names the variable. Override values are never logged.
- The older `PODSYNC_<PROVIDER>_API_KEY` variables are applied last, so they win over `PODSYNC__TOKENS__*`.

## 🚀 Getting started

### What to expect at startup

When Podsync starts successfully in Docker, the first log lines usually only show process startup, dependency checks, database open, and the HTTP listener binding. A log like [`running listener at :8080`](cmd/podsync/main.go:258) means the service is up and waiting for scheduled work.

Feed discovery does **not** necessarily produce an immediate burst of download logs at the exact moment the container starts. What happens next depends on your feed configuration:

- If a feed has `cron_schedule` configured, Podsync registers that schedule and waits for it.
- If a feed does **not** have `cron_schedule`, Podsync falls back to `update_period`.
- The default `update_period` is 6 hours in [`pkg/model/defaults.go`](pkg/model/defaults.go:11).
- In the Docker image, Podsync starts with [`--no-banner`](Dockerfile:30), and that path enqueues an initial update on startup in addition to scheduling future runs; this behavior is implemented in [`cmd/podsync/main.go`](cmd/podsync/main.go:230).

If you do not see any update activity after startup, the most common causes are:

- the container is not actually using the `config.toml` file you think it is,
- the config contains no active feeds,
- provider API credentials are missing,
- or your feeds are configured with a schedule you are not expecting.

### 1. Create a configuration

Podsync reads its settings from a `config.toml` file. The easiest way to get one is to let Podsync write a starter file:

```bash
podsync --init --config config.toml
```

If you start Podsync and no configuration file exists at the `--config` path (default `config.toml`), it writes the same starter file there, logs where it was written, and keeps running with no feeds. Edit the file to add your feeds, then restart. In Docker, mount the file (see below) so your edits survive container restarts.

A configuration needs:

- API tokens for providers that require them,
- and at least one feed under `[feeds]` to actually sync anything.

The web server port defaults to 8080, and local storage defaults to a `data` directory next to the config file (`/app/data` in Docker).

Check a configuration without starting the server:

```bash
podsync --check-config --config config.toml
```

This reports invalid values, unknown keys (for example a misspelled option, reported with its line number), and missing runtime tools such as `ffmpeg`, then exits.

Minimal example:

```toml
[server]
port = 8080

[storage]
  type = "local"

  [storage.local]
  data_dir = "/app/data"

[tokens]
youtube = "PASTE YOUR API KEY HERE"

[feeds]
  [feeds.example]
  url = "https://www.youtube.com/channel/UCxC5Ls6DwqV0e-CYcAKkExQ"
  page_size = 5
  update_period = "30m"
```

Notes:

- `update_period = "30m"` is useful for testing because it is easy to reason about.
- If you use `cron_schedule`, Podsync expects standard cron syntax as documented in [`docs/cron.md`](docs/cron.md).
- [`config.toml.example`](config.toml.example) shows every available option. Its example feed uses an explicit `cron_schedule`, which can make startup look idle if you expect immediate downloads.

### 2. Run with Docker


#### Build and run as binary:

Make sure you have created the file `config.toml`. Also note the location of the `data_dir`. Depending on the operating system, you may have to choose a different location since `/app/data` might be not writable.

```
$ git clone https://github.com/mxpv/podsync
$ cd podsync
$ make
$ ./bin/podsync --config config.toml
```

#### 🐛 How to debug

Use the editor [Visual Studio Code](https://code.visualstudio.com/) and install the official [Go](https://marketplace.visualstudio.com/items?itemName=golang.go) extension. Afterwards you can execute "Run & Debug" ▶︎ "Debug Podsync" to debug the application. The required configuration is already prepared (see `.vscode/launch.json`).


#### 🐳 Run via Docker:

```
$ docker pull ghcr.io/mxpv/podsync:latest
$ docker run \
    -p 8080:8080 \
    -v $(pwd)/data:/app/data/ \
    -v $(pwd)/db:/app/db/ \
    -v $(pwd)/config.toml:/app/config.toml \
    ghcr.io/mxpv/podsync:latest
```

On Windows PowerShell, the same command usually looks like:

```powershell
docker run `
  -p 8080:8080 `
  -v ${PWD}/data:/app/data/ `
  -v ${PWD}/db:/app/db/ `
  -v ${PWD}/config.toml:/app/config.toml `
  ghcr.io/mxpv/podsync:latest
```

Important details:

- The container process looks for the config file at `/app/config.toml` by default via [`--config`](cmd/podsync/main.go:31).
- If you mount your config somewhere else, set `PODSYNC_CONFIG_PATH` or pass `--config /path/to/config.toml`.
- Persist both `/app/data` and `/app/db` so Podsync can keep downloaded media and metadata between restarts.

#### 🐳 Run via Docker Compose:

```
$ cat docker-compose.yml
services:
  podsync:
    image: ghcr.io/mxpv/podsync
    container_name: podsync
    volumes:
      - ./data:/app/data/
      - ./db:/app/db/
      - ./config.toml:/app/config.toml
    ports:
      - 8080:8080

$ docker compose up
```

### 3. Verify that the config is actually loaded

If the container starts but no feeds seem to run, first verify that your config is mounted where Podsync expects it:

- default config path: `/app/config.toml`
- default Docker working directory: `/app`
- default container command: [`/app/podsync --no-banner`](Dockerfile:29)

If you are unsure, run the container with an explicit config path:

```bash
docker run \
  -p 8080:8080 \
  -v $(pwd)/data:/app/data/ \
  -v $(pwd)/db:/app/db/ \
  -v $(pwd)/config.toml:/app/config.toml \
  ghcr.io/mxpv/podsync:latest \
  --no-banner --config /app/config.toml --debug
```

The [`--debug`](cmd/podsync/main.go:33) flag is helpful because feed scheduling and queueing logs are emitted at debug level in [`cmd/podsync/main.go`](cmd/podsync/main.go:211).

### 4. Understand why feeds may look idle

Podsync schedules feeds in [`cmd/podsync/main.go`](cmd/podsync/main.go:203):

- `cron_schedule` takes precedence when present.
- otherwise Podsync converts `update_period` into an `@every ...` schedule.

Examples:

```toml
[feeds]
  [feeds.fast_test]
  url = "https://www.youtube.com/@LinusTechTips/videos"
  update_period = "15m"
```

```toml
[feeds]
  [feeds.daily_job]
  url = "https://www.youtube.com/@LinusTechTips/videos"
  cron_schedule = "30 12 * * *"
```

For first-run testing, prefer a short `update_period` and avoid a daily `cron_schedule` until you confirm everything is working.

### 5. Quick troubleshooting checklist

If startup logs stop after `running listener at :8080`, check the following:

1. **Config mount**: make sure your host file is really mounted to `/app/config.toml`.
2. **Feeds exist**: confirm your file has at least one section under `[feeds]`.
3. **Tokens exist**: YouTube and Vimeo feeds generally require API credentials under `[tokens]` or environment variables documented in [`README.md`](README.md:158).
4. **Schedule choice**: if you set `cron_schedule`, Podsync may be waiting for the next cron tick.
5. **Use debug logs**: start with `--debug` to see schedule registration and queue activity.
6. **Check persisted output**: successful runs should populate `/app/data` and metadata under `/app/db`.

### 6. First-run recommendation

For the easiest first test:

- use one feed,
- set `update_period = "15m"` or `"30m"`,
- enable debug logging,
- mount [`config.toml`](README.md), [`data`](data), and [`db`](db) explicitly,
- and confirm that the feed URL and API key are valid before adding more feeds.

## 📦 How to make a release

Just push a git tag. CI will do the rest.

## 📄 License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.
