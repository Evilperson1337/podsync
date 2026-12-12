# Getting started

This guide takes you from a fresh checkout or downloaded binary to a working
Podsync feed. It uses a Rumble feed as the example, but the same process applies
to the other supported providers.

## 1. Install prerequisites

For a native installation, install:

- Podsync, either from a release or by building it from source;
- [`yt-dlp`](https://github.com/yt-dlp/yt-dlp), for media downloads;
- [`ffmpeg`](https://ffmpeg.org/), for audio conversion and media processing;
- Go, only if building Podsync from source.

On Debian/Ubuntu-like systems, the package names are typically:

```sh
sudo apt install ffmpeg
python3 -m pip install -U yt-dlp
```

Verify the tools are available:

```sh
podsync --help
yt-dlp --version
ffmpeg -version
```

`ffprobe` is also required when using audio-signature trimming or SponsorBlock
media processing. Docker images include the media dependencies.

## 2. Build from source (optional)

From the repository root:

```sh
make build
```

This creates [`bin/podsync`](../bin/podsync) and the optional
[`bin/audiosplitdetect`](../bin/audiosplitdetect) diagnostic tool. The main
service is [`bin/podsync`](../bin/podsync).

## 3. Start the setup wizard

You do not need to create a configuration file by hand. Start Podsync with the
desired config path:

```sh
./bin/podsync --config ./config.toml
```

When the file does not exist, Podsync creates a minimal configuration that sets
up only the admin interface, on `127.0.0.1:8081`, and prints its address, the
`admin` username and a temporary password once. Every other option starts at
its default.

Open the printed address and sign in. The **Setup** tab lets you configure
global defaults (including retention and optional Rumble cookies) and your own
admin password; it does not require creating a feed. Add the first feed later
in **Configuration**, where all settings are searchable by option name or
description. Use **Check** to validate edits before saving. Feeds and global
settings are saved to the management database. Saving a secret, such as the
admin password, rewrites the configuration file and does not preserve
hand-written comments, but keeps the previous version in **History**. Restart
Podsync when convenient to apply admin password changes.

For a manually managed configuration, you can still copy
[`config.toml.example`](../config.toml.example) or create a minimal
[`config.toml`](../config.toml) like this:

```toml
[server]
port = 8080

[storage.local]
data_dir = "./data"

[feeds.example]
url = "https://rumble.com/c/StevenCrowder"
format = "audio"
```

The server publishes each feed at `<hostname>/<feed ID>.xml`, here:

```text
http://localhost:8080/example.xml
```

Feed IDs should be short, stable names because they become part of the feed URL
and storage paths.

## 4. Configure Rumble Premium access

Public Rumble episodes work without authentication. Premium episodes require a
Netscape-format browser cookie export from an account entitled to Rumble
Premium.

1. Sign in to Rumble in a browser.
2. Export cookies for `rumble.com` in Netscape `cookies.txt` format.
3. Store the file outside the repository and restrict it to the service user:

   ```sh
   chmod 600 /secure/path/rumble.cookies.txt
   ```

4. Add the path to [`config.toml`](../config.toml):

   ```toml
   [providers.rumble]
   cookies_file = "/secure/path/rumble.cookies.txt"
   ```

Podsync reads the file on every Rumble update, uses only `rumble.com` cookies,
and never logs cookie values. Mounting the file read-only is recommended. Do
not commit it, copy it into diagnostic output, or expose it through a web
server.

With no usable Premium session, public episodes are downloaded and Premium
episodes are skipped with the `entitlement_required` reason. A skipped episode
is retried on later updates, so replacing an expired cookie file does not
require a restart.

See [`docs/rumble.md`](rumble.md) for cookie export, expiry, and troubleshooting
details.

## 5. Start Podsync

Run the binary with the configuration path:

```sh
./bin/podsync --config ./config.toml
```

For an installed release binary:

```sh
podsync --config /etc/podsync/config.toml
```

On the first run, Podsync creates its local storage, loads the feed
configuration, and schedules an update. Leave the process running while your
podcast client fetches the feed.

Useful checks:

```sh
curl -f http://localhost:8080/health
curl -f http://localhost:8080/example.xml
```

The feed may initially contain no episodes while the first update is running.
Check the logs for update completion and download errors.

## 6. Subscribe from a podcast client

In your podcast application, add the feed URL:

```text
http://<podsync-host>:8080/example.xml
```

For a client running on another device, replace `localhost` with a hostname or
LAN address reachable from that device. If Podsync is behind a reverse proxy,
set the server `hostname` so generated episode URLs use the public address.

## 7. Run with Docker

Create a host directory for Podsync, and one for the optional cookie file:

```sh
mkdir -p ./podsync ./secrets
chmod 700 ./secrets
chmod 600 ./secrets/rumble.cookies.txt  # if using Premium access
```

Then run:

```sh
docker run --rm --name podsync \
  -p 8080:8080 \
  -p 127.0.0.1:8081:8081 \
  -v "$PWD/podsync:/app/config" \
  -v "$PWD/secrets:/run/secrets:ro" \
  -e PODSYNC_CONFIG_PATH=/app/config/config.toml \
  -e 'PODSYNC__ADMIN__BIND_ADDRESS=*' \
  ghcr.io/mxpv/podsync:latest
```

On the first start Podsync writes `config.toml` into `./podsync`, and keeps its
`data` and `db` directories next to it. The temporary admin password appears in
`docker logs podsync`. Inside a container the admin interface has to listen on
all of the container's addresses to be reachable at all, hence
`PODSYNC__ADMIN__BIND_ADDRESS`; publishing it as `127.0.0.1:8081` keeps it
reachable only from the host itself. Open `http://localhost:8081/`.

When using Docker Compose, the repository includes [`docker-compose.yml`](../docker-compose.yml)
as a starting point. Mount the configuration directory rather than only the
configuration file so editor save-and-replace operations are detected.

## 8. Make configuration changes

Podsync watches its configuration file and applies supported changes without a
restart. It also accepts `SIGHUP`:

```sh
docker kill -s HUP podsync
```

Provider credentials and the Rumble cookie-file path are applied immediately.
Server, storage, database, downloader, logging, and signature root changes
require a restart. Invalid edits are rejected and the previous configuration
remains active.

Feeds, the `[cleanup]` policy, `downloader.self_update` and `downloader.timeout`
are read from the file only on the first start, which imports them into the
management database. After that, change them in the admin interface, or edit
the file and re-import it:

```sh
podsync --config config.toml --reimport          # preview; writes nothing
podsync --config config.toml --reimport --apply  # write, then send SIGHUP
```

A re-import adds and updates feeds but never removes one. Until you re-import,
Podsync ignores file edits to these settings and logs a warning.

## Troubleshooting

### The feed is empty

Check that the feed URL is valid, the process can reach the provider, and the
first update has completed. Inspect the Podsync logs and query `/health`.

### Premium episodes remain skipped

Confirm that the cookie export is Netscape format, the file is readable by the
Podsync user, and the Rumble account has Premium access. Replace the cookie file
with a fresh export. The next Rumble update rechecks the session.

### Downloads return HTTP 403

Rumble can reject browser-like user agents from non-browser clients. Podsync
uses its Rumble-specific user agent for downloads. Remove any custom
`User-Agent` override from the feed’s `youtube_dl_args` if it causes failures.

### The admin interface is enabled

Do not expose the admin port directly to the internet. Put it behind an
authenticated reverse proxy and follow [`docs/admin.md`](admin.md) for the
recommended setup.
