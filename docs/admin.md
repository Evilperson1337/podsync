# Admin Interface

Podsync includes an optional admin interface: a dashboard showing every feed's schedule, last run, errors, episode counts and Audiobookshelf export, and an editor for every configuration option.

It runs on **its own port**, separate from the podcast server. Podcast apps need unauthenticated access to feeds and episodes, while the admin interface must never be public; keeping them on different listeners lets a reverse proxy protect one without affecting the other.

The configuration file stays the source of truth. The editor reads and writes that file, and you can keep editing it by hand as a fallback.

## Enable it

### First launch

You normally do not need to create a configuration file manually. Start
Podsync with the path you want to use:

```bash
./bin/podsync --config ./config.toml
```

If the path does not exist, Podsync creates a minimal configuration that
contains only the admin interface, bound to `127.0.0.1:8081`, and prints its
address, the `admin` username and a temporary password once. Every other option
keeps its default until you change it.

Sign in and the **Setup** tab opens: add your first feed, optionally a Rumble
cookies file, and your own admin password. The feed starts syncing as soon as
you save. Everything else (more feeds, API tokens, storage, the podcast server)
is on the **Configuration** tab. Settings in `[admin]`, including the new
password, take effect after a restart.

The temporary password is intentionally printed only to the startup terminal.
Do not put it in a shell history, paste it into a ticket, or expose port 8081
to the network. For Docker, mount the directory containing the configuration so
the generated file and later saves persist.

```toml
[admin]
enabled = true
port = 8081                          # must differ from [server] port
auth = "proxy"                       # or "password"
trusted_proxies = ["172.18.0.10"]    # proxy mode: the reverse proxy's address or network
user_header = "Remote-User"          # proxy mode: header carrying the signed-in user
```

| Key | Default | Description |
| --- | --- | --- |
| `enabled` | `false` | Start the admin interface. |
| `bind_address` | all addresses | Address to listen on. |
| `port` | `8081` | Admin port. Must differ from `server.port`. |
| `auth` | (required) | `proxy` or `password`. |
| `trusted_proxies` | (required for `proxy`) | IP addresses or CIDR ranges allowed to connect. |
| `user_header` | `Remote-User` | Header with the authenticated user name (`proxy`). |
| `username` | `admin` | Login name (`password`). |
| `password_hash` | (required for `password`) | bcrypt hash from `podsync --hash-password`. |

Changes to `[admin]` take effect after a restart.

## Authentication modes

### `proxy`: sign in through your reverse proxy (recommended)

Your reverse proxy authenticates the user (for example SWAG with Authelia or Authentik, or oauth2-proxy in front of Keycloak) and forwards the user name in a header. Podsync accepts a request only when:

1. it comes **directly** from an address in `trusted_proxies` (the TCP peer; `X-Forwarded-For` is never trusted), and
2. it carries a non-empty `user_header`.

Anything else is rejected (`403` for an untrusted address, `401` without a user). Rejections are logged with the peer address, which helps when setting `trusted_proxies`.

**Security requirements for proxy mode:**

- **Never route the admin port through the proxy without authentication.** The proxy must set `user_header` itself, overwriting any value the client sent. The auth includes shown below do this; a location without them would let a client send its own `Remote-User`.
- **Do not publish the admin port** on the host (`ports:` in Docker). Only the proxy should reach it.
- **Keep `trusted_proxies` narrow.** Any container that can reach the admin port from a trusted address can claim to be any user. Trust the proxy's own address (give it a fixed IP) or a network that only the proxy and Podsync share, rather than a broad Docker network.
- Loopback counts too: `localhost` may connect over IPv6 (`::1`), so list `::1` as well as `127.0.0.1` if you test locally.

### `password`: HTTP Basic authentication

For setups without single sign-on, or for direct access on a trusted LAN:

```bash
podsync --hash-password            # prompts twice, prints the hash
echo 'my long passphrase' | podsync --hash-password   # scripted
docker run --rm -i <your podsync image> --hash-password   # in Docker
```

```toml
[admin]
enabled = true
auth = "password"
password_hash = "$2a$10$..."
```

Passwords must be at least 12 characters. After 10 failed attempts from one address within 5 minutes, that address is locked out for the rest of the window. Basic authentication sends the password with every request, so use it only over HTTPS (for example behind SWAG) or on a trusted network.

## SWAG example

Route a separate hostname, such as `podsync-admin.example.com`, to the admin port, and keep your existing public hostname pointed at the podcast port (8080).

`/config/nginx/proxy-confs/podsync-admin.subdomain.conf`:

```nginx
server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name podsync-admin.*;

    include /config/nginx/ssl.conf;

    # Pick ONE authentication provider and enable its server include.
    include /config/nginx/authelia-server.conf;
    #include /config/nginx/authentik-server.conf;

    location / {
        # ...and the matching location include. Required: it authenticates the request and
        # sets the user header that Podsync trusts.
        include /config/nginx/authelia-location.conf;
        #include /config/nginx/authentik-location.conf;

        include /config/nginx/proxy.conf;
        include /config/nginx/resolver.conf;
        set $upstream_app podsync;
        set $upstream_port 8081;
        set $upstream_proto http;
        proxy_pass $upstream_proto://$upstream_app:$upstream_port;
    }
}
```

Set `user_header` to the header your provider's include sets. SWAG's Authelia include sets `Remote-User` (the default); its Authentik include sets `X-authentik-username`. Check the include files in `/config/nginx/` for your SWAG version.

### Keycloak

SWAG has no built-in Keycloak include. Run [oauth2-proxy](https://oauth2-proxy.github.io/oauth2-proxy/) with the Keycloak OIDC provider and `--set-xauthrequest`, point an nginx `auth_request` at it, and forward its user header:

```nginx
auth_request_set $user $upstream_http_x_auth_request_preferred_username;
proxy_set_header X-Auth-Request-Preferred-Username $user;
```

```toml
user_header = "X-Auth-Request-Preferred-Username"
```

(`X-Auth-Request-User` also works if you prefer the Keycloak user ID over the user name.)

## Dashboard

The **Feeds** tab lists every configured feed with its schedule, next run, last success or failure (with the error), episode counts by state and Audiobookshelf link count. It refreshes every 30 seconds.

**Update now** queues an immediate update of a feed, outside its schedule. If the feed is already queued or updating, nothing extra is queued and the button says so.

When a Rumble session is configured, or any feed is a Rumble feed, a **Rumble session** panel shows whether Premium episodes will download:

| State | Meaning |
| --- | --- |
| Premium access confirmed | The last Rumble update saw Premium access. |
| Not checked yet | The cookies file looks usable; the next Rumble update will confirm it. Also shown after the file is replaced. |
| No session configured | Premium episodes are skipped. |
| No Premium access | The last update saw no Premium access: the session has probably expired. |
| Session expired | Every rumble.com cookie in the file has expired. |
| Cookies file unusable | The file is missing or not in Netscape `cookies.txt` format. |

The panel also lists the file path, the number of usable cookies, the earliest cookie expiry, when the session was last checked, and a warning if the file is readable by other users. Cookie values are never shown. Feeds with skipped Premium episodes show an **N need Premium** chip. See [Rumble](rumble.md).

## Signatures

The **Signatures** tab works with recurring clips (intros, ad stingers, outros) in a show's episodes. Pick a
show, then choose an uploaded clip or upload a new one, and set the action and optional padding, occurrence
count and thresholds (blank fields use the defaults).

- **Check** searches one downloaded episode and shows where the clip was found, with timestamps, confidence,
  and how much audio the action would remove.
- **Scan all downloaded episodes** does the same for every downloaded episode of the show, newest first.
- **Apply…** re-downloads that episode from its source and trims the fresh copy with the show's rules plus the
  clip, then replaces the published episode, updates the feed and refreshes its Audiobookshelf link. Starting
  from a fresh download means an episode trimmed earlier is never trimmed twice; if anything fails, the
  existing episode is left as it was. Podcast clients that already downloaded the episode keep their copy.
- **Add as rule for this show** saves the clip and action to the show's `signature_rules`, so every new
  download is trimmed automatically. This needs the configuration editor.

Checks, scans and applies run in the background, one at a time, and can be canceled; the page shows progress
and keeps recent results until Podsync restarts. An episode already trimmed by a clip when it was downloaded
no longer contains it, so a check of that episode finds nothing. Checking and scanning read the downloaded
media, so they need local storage; Apply works with any storage. Detection uses the same settings as
automatic trimming, so a clip that matches here matches during downloads too.

## Editing the configuration

The **Configuration** tab shows every option, grouped by section, with its description. Feeds, API tokens, signature rules and hooks can be added, renamed, reordered and removed.

- **Check** validates the edited configuration exactly as startup would (unknown keys, value types, cron schedules, signature files, `ffmpeg` availability) and shows a preview of the file that will be written. Nothing is written. Each problem is listed with the option it concerns; the option is highlighted in the form, and clicking the problem jumps to it.
- **Save** validates again, writes the file and applies it immediately: feeds, tokens and other [reloadable settings](../README.md#reloading-the-configuration) take effect right away, and the result lists added, updated and removed feeds. An invalid configuration is never written.
- **Settings that need a restart** (`[server]`, `[storage]`, `[database]`, `[downloader]`, `[log]`, `[signatures]`, `[audiobookshelf]`, `[admin]`) are saved but show a banner until Podsync is restarted.

### Files and folders

- **Audiobookshelf directory:** a feed's `audiobookshelf.directory` suggests the folders that already exist under the running `audiobookshelf.podcast_root`.
- **Signature files:** a signature rule's `file` suggests the clips in that feed's signatures folder (`<signatures root>/<feed ID>/signatures/`), and **Upload…** adds one. Uploads must be audio (wav, mp3, m4a, flac, ogg, opus or aac, up to 50 MB) and are checked with `ffprobe` when it is installed. Uploading a name that already exists asks before replacing it. Uploads are logged with the admin user name.

Both use the running configuration: after changing `podcast_root` or `[signatures] root_dir`, save (and restart for `[signatures]`) before browsing.

### How the file is written

The editor writes the whole file in the same format it was in (TOML, YAML or JSON), in a standard order, with each option's description as a comment. **Comments you added by hand are not kept** when the editor saves; the previous file is kept in History (see below), so nothing is lost.

Every write is parsed back and compared with what you saved before anything reaches disk. The file is replaced atomically (written to a temporary file and renamed). If the configuration file itself is a Docker single-file bind mount, renaming is not possible and the file is rewritten in place instead; mount the directory that contains the file to get atomic saves (see [Reloading the configuration](../README.md#reloading-the-configuration)).

### Hand edits and conflicts

The editor remembers which version of the file it loaded. If the file changes before you save (you edited it by hand, or another admin saved), the save is refused and nothing is overwritten; load the current file and redo your change. Hand edits are applied by the normal [file watcher](../README.md#reloading-the-configuration).

### Secrets

API tokens and the admin password hash are **write-only**. They are never sent to the browser: the editor shows "Set (hidden)", and you can replace or remove a value but not read it. Unchanged secrets are kept from the file on save.

The admin password is set with **Set password** under `[admin]`: the password is hashed on the server with bcrypt, and only the hash is written. It takes effect after a restart.

### Environment overrides

Options set by environment variables (`PODSYNC__<SECTION>__<KEY>` or `PODSYNC_<PROVIDER>_API_KEY`) are shown disabled with the variable's name: the environment wins over the file, so editing them would have no effect. Environment values are never written to the file.

### History

Every save and restore first keeps the replaced file next to the configuration as `<name>.bak.<UTC time>` (the last 10 versions, readable only by the Podsync user because they contain secrets). The **History** tab lists them; **Restore** writes a version back byte for byte, including its original comments, and applies it. Restoring also keeps the version it replaces, so a restore can itself be undone.

Every save and restore is logged with the admin user name.

## API

The dashboard is backed by a small JSON API on the admin port (all endpoints require authentication):

| Endpoint | Description |
| --- | --- |
| `GET /api/me` | The signed-in user, auth mode and Podsync version. |
| `GET /api/status` | Every configured feed with schedule, next run, last success/failure, episode counts by state, Audiobookshelf link count and skipped Premium episodes, plus the Rumble session status. |
| `GET /api/schema` | JSON Schema of the configuration, generated from Podsync's configuration types. Secret values are marked `x-secret`. |
| `GET /api/config` | The configuration file as a document, with secrets masked, its `version`, environment overrides and sections waiting for a restart. |
| `POST /api/config/validate` | Validate `{"document": ...}` without writing; returns errors, restart-only sections and a preview. |
| `PUT /api/config` | Save `{"document": ..., "version": ...}`. `409` if the file changed since `version`, `422` if invalid. |
| `GET /api/config/backups` | Saved versions, newest first. |
| `POST /api/config/backups/{name}/restore` | Restore a saved version, given the current `{"version": ...}`. |
| `POST /api/password-hash` | Hash `{"password": ...}` (12+ characters) for `admin.password_hash`. |
| `POST /api/feeds/{id}/update` | Queue an immediate update. `202` with `{"queued": false}` when one is already queued or running. |
| `GET /api/audiobookshelf/directories` | Folders under the running `podcast_root`. |
| `GET /api/feeds/{id}/signatures` | Signature files for a feed. |
| `POST /api/feeds/{id}/signatures` | Upload a signature file (multipart field `file`, optional `replace=true`). `409` if the name exists. |
| `GET /api/feeds/{id}/episodes` | A feed's episodes, newest first, with status and whether they are downloaded. |
| `POST /api/feeds/{id}/signature-jobs` | Start a signature job: `{"kind": "check"\|"scan"\|"apply", "episode_id": ..., "rule": {"file", "action", "pre", "post", "max_matches", "min_score", "min_peak_ratio"}}`. `202` with the job; `422` for an invalid request, `429` when too many jobs are queued. |
| `GET /api/feeds/{id}/signature-jobs` | Recent signature jobs for a feed, newest first. |
| `GET /api/signature-jobs/{job}` | One job with its state, progress and per-episode results (matches in seconds). |
| `POST /api/signature-jobs/{job}/cancel` | Cancel a queued or running job. |

Validation errors are returned as `{"path": [...], "message": ...}`, where `path` names the option (list indexes as strings) and is omitted for problems that are not about one option.

Masked secrets are sent as `__podsync_secret_unchanged__`; sending that value back keeps the current secret.

State-changing requests must include an `X-Podsync-Admin` header and come from the same origin.
