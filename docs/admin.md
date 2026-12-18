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

Sign in and the **Setup** tab opens: set global retention, optionally upload a
Rumble `cookies.txt`, and choose your own admin password. In the new interface,
`/app/` opens **First-run setup** (`/app/setup`) with the same steps and the same result. No feed is created;
the uploaded cookie export is validated and stored with owner-only permissions.
Feeds, API tokens, storage, and podcast-server options are on the
**Configuration** tab. Settings in `[admin]`, including the new password, take effect after a
restart. After the restart, the new password works on the sign-in page and for HTTP Basic, the
temporary password stops working, and sessions started with it end.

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

Passwords must be at least 12 characters. Five failed sign-ins on an account within 15 minutes lock that account for 15 minutes, from every address. One address may fail 20 times within 15 minutes. If the admin interface sits behind a reverse proxy, list it in `trusted_proxies` so these limits apply to the real client address rather than the proxy's. Basic authentication sends the password with every request, so use it only over HTTPS (for example behind SWAG) or on a trusted network.

HTTP Basic sign-in is deprecated for the browser and stays for scripts. A browser that opens the admin interface without credentials goes to the sign-in page instead of getting a Basic prompt. If a browser still signs in with Basic, the admin interface shows a notice. A request with a `Range` header, such as a media player's, gets a plain `401` without a Basic challenge, so send credentials with the first request.

### Local accounts and sign-in sessions

Podsync keeps users and sign-in sessions in a management database. By default it is `management.db` in the directory that holds `[database] dir`, so a volume that holds the episode database holds this too. Set `[database] management_file` to put it elsewhere. Podsync opens it on every start, applies any schema migrations, and writes a backup next to it before each migration of an existing database. A brand-new database has nothing to back up, so its first start writes none. The management database, its SQLite `-wal`/`-shm` sidecars and migration backups are created owner-only (`0600`), and an existing database is tightened on open where possible.

On first start, Podsync creates the **recovery administrator** from `admin.password_hash`. It is a local account, so it can sign in even when your identity provider is down. Until its password is changed in Podsync, the account follows `password_hash`: when Podsync starts with a different hash (first-run setup saves one), the account takes it and its sessions end. The first change on the **Account** page or a reset on the **Users** screen makes the password the account's own, and later starts keep it whatever `password_hash` says. Without a `password_hash`, Podsync logs a warning, creates no recovery account, and leaves an existing one unchanged. See [ADR 0001](adr/0001-recovery-administrator-follows-password-hash.md).

Browsers sign in on the sign-in page (`/login.html`), where every page opened without credentials leads. After signing in, the browser returns to the page you opened. **Sign out** in the sidebar ends the session. Scripts sign in at `POST /api/v1/session` and sign out at `DELETE /api/v1/session`. A session lasts 30 minutes without use and at most 12 hours. Its cookie is `Secure`, so browsers keep it only over HTTPS, or on `localhost` and `127.0.0.1`. Reach the admin interface over HTTPS from anywhere else.

#### Users

The **Users** screen appears once sign-in sessions are on. On it, an administrator can:

- add a local account as an administrator or a listener. The username is up to 64 letters, digits, `.`, `_`, `@` or `-`, and the password is at least 12 characters.
- disable or enable an account. Disabling signs the account out everywhere.
- reset an account's password. A reset also signs the account out everywhere.

Disabling an account and resetting its password update the account and end its sessions in one transaction; session checks also refuse a session whose local account is disabled or missing. The recovery administrator can't be disabled, so one way in always works. Its password can be reset.

#### Your account

The **Account** page of the new interface (`/app/account`) shows who you are signed in as, your role, how you signed in, and when your session ends. **Sign out** stops playback and ends the session. If you signed in with a local account's password, you can change it there: give the current password and a new one of at least 12 characters. The change signs the account out everywhere else and keeps you signed in. Wrong current passwords count like failed sign-ins, so five in 15 minutes lock the account. Changing the recovery administrator's password this way changes the local account only, and for good: HTTP Basic sign-in keeps using `admin.password_hash`, and a later change to `admin.password_hash` no longer reaches the account.

The screen also shows the group mapping from `[access]`, read-only. To change it, edit the deployment configuration.

### OpenID Connect (Keycloak and others)

Podsync can sign administrators in through any OpenID Connect provider. Keycloak is the one it is tested against.

```toml
[oidc]
issuer_url = "https://keycloak.example.com/realms/podsync"
client_id = "podsync"
client_secret = "env:PODSYNC_OIDC_CLIENT_SECRET"   # or file:/run/secrets/oidc
admin_redirect_url = "https://podsync-admin.example.com/api/v1/oidc/callback"
groups_claim = "groups"

[access]
administrator_groups = ["podsync-admins"]
listener_groups = ["family"]
```

Register `admin_redirect_url` with the provider as a valid redirect URI, and add a mapper that puts the user's groups in the ID token under `groups_claim`. Group names are compared exactly: with Keycloak's "full group path" on, a group arrives as `/podsync-admins`, so list it that way or turn the option off.

Sign in at `/api/v1/oidc/login`. Only members of an `administrator_groups` group get into the admin interface; anyone in no listed group gets no access. Podsync checks the token's issuer, audience, signature, and expiry, the nonce, and the state, and uses PKCE.

Podsync contacts the provider only when someone signs in, so it starts even if the provider is down, and the recovery administrator can still sign in with its password. A `client_secret` reference that cannot be read (an unset variable or a missing file) stops startup.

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

## New interface preview

The new interface is at `/app/` on the admin port, beside the current one. It has the sidebar, the account menu and an address for every workspace, such as `/app/feeds/<feed ID>`, so a link to a feed or an episode can be bookmarked and shared. Back and Forward work. The Library, Podcast details, Episode details, Add feed, Feed configuration, First-run setup, Account, Publishing Studio and Metadata Review Studio are built; the rest of the current interface stays until its own replacement is ready.

The **Publishing Studio** (`/app/publishing`) lists the feeds. A feed's studio (`/app/publishing/<feed ID>`) shows how its last update went, its schedule and episode counts, the updates and jobs running for it, its newest episodes, and links to its configuration, its episodes and audio processing. **Update now** queues an update. The studio is for administrators; it reads the same data as the Library and Podcast details, so it needs no endpoint of its own.

The **Publication Inspector** (`/app/publication-inspector`) keeps the rendered RSS and global OPML bytes as revisions in the management database. Retention uses the history setting, 90 days by default. Each revision has a checksum and a storage outcome: confirmed published, failed, or outcome unknown if publication was interrupted. Snapshots start with the first publication after upgrading; existing files are not imported retroactively. Choose any two retained revisions of the same publication to compare their changed region, or expand the full XML and checksums. The comparison trims equal leading and trailing lines; separate edits can include unchanged lines between them. **Rebuild this feed's RSS** asks for confirmation and rebuilds only that feed from stored episodes and current settings, without syncing, downloading media, or rebuilding other feeds or OPML.

**Probe URL** makes an administrator-triggered GET and reports its HTTP status, content type, bytes read and response checksum. It sends no Podsync sign-in credentials or cookies. Requests have a 10-second timeout, at most three redirects and a 2 MB response limit; an oversized response has no full-body checksum. Every redirect must pass the same origin and address checks. The configured `server.hostname` origin is allowed automatically. Additional origins and private-address exceptions are deployment settings in `[outbound]`, read-only in the editor and applied after restart:

```toml
[outbound]
allowed_origins = ["https://cdn.example.com"]
private_cidrs = []
```

An origin includes its scheme and port. Private, loopback and link-local addresses are refused by default, including when DNS changes or a redirect points at one. To probe an internal service, explicitly permit its origin and its address range, for example `private_cidrs = ["127.0.0.1/32"]` for loopback. A CIDR exception does not allow additional origins.

The **Metadata Review Studio** (`/app/metadata-review`) lists RSS metadata fields awaiting a decision. Review is off for each feed until an administrator enables it there, so existing feeds keep their automatic RSS metadata behavior. After review is enabled, run an update to collect suggestions. Title, description, artwork and author each have their own source value, proposed RSS value and decision: approve the RSS value, keep the source value, or return to pending. Approving one field leaves the others untouched. Approved values are stored as manual overrides; the source values remain underneath. A later RSS or source change asks for a new decision. Turning review off removes overrides made by review and restores automatic RSS metadata on the next update; unrelated manual overrides remain. A saved decision republishes the feed and OPML immediately. If publication fails, the screen says the decision was saved but publication needs attention.

Feed runs and episode decisions are recorded in the management database with an execution ID. History survives a restart. A retention job runs at startup and once a day, deleting records older than 90 days by default; the boundary day stays. Administrators can change the period with the history settings API. This setting is held in the management database and does not remove episode records or media.

Successful and failed downloads and hook runs also record durable evidence tied to that execution ID. Download evidence stores the actual downloader dependency (binary path, version and support tools), the arguments used and a snapshot of the effective feed settings at that moment (format, quality, max height, custom format, `youtube_dl_args`, filters, source and media URLs, provider, page size and playlist sort). Hook evidence stores the hook list, index, name, direct or shell mode, timeout, outcome and sanitized error. Evidence is historical: editing a feed's configuration later does not change what was stored. Secrets such as API keys, tokens, passwords, cookies, webhook URLs and URL query values are redacted before storage and again before display, and the same redaction applies to stored errors. Evidence follows the 90-day history retention. A failed hook is recorded as a `hook_failed` decision with failure category `hook`; hooks still do not fail the episode.

An administrator's Episode details page shows a **Decision trace** with the runs that touched the episode, their decisions, download and hook evidence (with the execution ID), current metadata reviews and recent finished signature jobs, oldest first. It shows the newest 200 entries when more are available. Metadata reviews show their current proposal and latest decision, rather than every past edit; signature jobs come from the feed's latest 50 archived jobs.

The **Episode Ledger** (`/app/ledger`) lists every known episode of a selected podcast, including failed, cleaned and page-size-deferred episodes. Search titles, IDs or reason codes, filter by lifecycle or ledger choice, and use **Show more** to expand the list. Filters remain in the URL on reload. **Protect** keeps media outside the normal cleanup limit; **Unprotect** restores normal cleanup. **Unpublish** removes an episode from RSS and keeps its media for **Undo unpublish**. Existing downloads and media links remain usable. Each action asks for confirmation and keeps an audit record in the Decision Trace. Sync and restart preserve these choices in the management database. Unpublished media is retained until undo, even if the episode is not protected; normal cleanup resumes after undo. If RSS rebuilding fails, the saved choice remains and **Retry publication** attempts the same action again.

The **Media Archive** (`/app/media-archive`) scans every regular object in the active storage backend, including media, RSS, OPML and signature files under that root. **Scan checksums** starts a tracked background operation; only a completed scan replaces the previous inventory. It shows relative names, sizes and SHA-256 checksums, with 50 objects rendered at a time. The inventory is a point-in-time cache cleared by server restart. A scan reads every object's bytes, including authenticated S3 downloads, so large archives take time and incur storage read traffic. A separate **Findings** section classifies missing media, shared objects with ambiguous ownership, protected or unpublished media, staged temporary publish objects and unknown unclassified objects; findings are never persisted episode lifecycle states and do not change any episode status.

Choose a podcast for a cleanup plan. The plan uses the same retention selector as scheduled cleanup and lists each candidate's size and checksum, excluding protected and unpublished episodes, and reports findings separately. Reading the plan changes nothing. Shared and staged objects are never offered or deleted by cleanup, and protected media stays retained. To delete the files, type the feed ID; see [Storage cleanup](#storage-cleanup). Source deletion after a storage migration is not available; configured automatic retention continues as before. See [S3 migration](s3.md#moving-local-storage-to-s3) for the offline copy, verification, resume and final configuration switch.

For an episode whose download failed or whose media cleanup removed, **Preview recovery** compares its current state with the expected successful result and lists the files recovery will write or reuse. **Recover episode** starts work only after that preview. If the episode or settings change, the preview must be loaded again. Recovery downloads only that episode and rebuilds the feed; a failed attempt remains in its history, and a cleaned episode stays cleaned if recovery fails. A cleaned episode is downloaded again from its source with the current settings and keeps its original metadata, history, ID and GUID; cleanup keeps that metadata for this purpose. Cleaned episodes without a media address are refused. Downloaded episodes use reprocessing instead, and bulk recovery is not supported here. Rumble Premium and unknown-access episodes must go through a normal feed update to verify entitlement.

**Play** on an episode's page plays a downloaded episode in the player at the bottom of the window. The player keeps playing while you move between pages, and **Close** stops it. When your session ends, or you sign out, playback stops and the player clears. Signing in again does not resume it.

## Dashboard

The **Activity** tab, which the current interface opens on, shows every configured feed with its last result and next run. It refreshes every 30 seconds. The old Overview and Feeds tabs are gone: the new interface's Library, Podcast details, Publishing Studio and Feed configuration replace them. Add, edit and open a feed there.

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

## Logs

The **Logs** page has two views.

**Processing reports** say, in plain sentences, what Podsync did with each episode the last time its media was processed (a download or a reprocess). Each report lists what every skip source found and what was cut, for example:

- `Looked up SponsorBlock for 'dQw4w9WgXcQ.mp3' (video ID dQw4w9WgXcQ)`
- `intro found at 0:00–0:05, trimming` and `outro not found`
- `sponsor found at 1:00–1:10 but kept: Only 1 vote(s), below this feed's minimum of 3.`
- `Signature 'clip.wav' found at 2:30–2:33 (confidence 94%), trimming` or `Signature 'clip.wav' not found in 'ep.mp3'`
- `Found 2 silences in 'ep.mp3', shortened 1`
- `Cut 0:13 from 'ep.mp3' (3:32 → 3:19)` or `Nothing to cut in 'ep.mp3'`

A sponsor source that could not be used (SponsorBlock unreachable, a missing signature file) is flagged as a **Problem**. You can filter by feed and outcome (trimmed, nothing cut, problems), search the text, and open the episode's skip-segments page from its title. Reports come from the record kept on each episode, so they survive restarts; each episode shows its most recent processing. The same sentences are also written to the log as `[trim] …` lines.

**Log** shows the raw log events with a level filter, a feed filter, and search that highlights matches in messages and fields. **Follow** appends new entries as they arrive (the view stays pinned to the bottom unless you scroll up), **Load older** pages back, **Wrap** toggles long lines, **Download** saves the matching entries as a text file, and clicking a line shows all of its fields. Values of fields that look like secrets (tokens, passwords, cookies, API keys) are replaced with `***`.

Messages and all field values, including URLs and errors, have URL queries, credentials, bearer/basic tokens and secret-like key/value pairs redacted before they enter the log buffer, so `/api/logs` and `/api/logs/download` return redacted data too. `/api/status` redacts `last_failure` and source URLs with the same rule as `/api/v1/library`; `/api/status` and `/health` never return a raw provider error.

The log view holds the most recent 10,000 entries in memory, so it starts empty after a restart; the log file or terminal keeps the full history. Debug entries appear only when Podsync runs with `--debug` or `[log] debug = true`.

## Managing feeds

Feeds are managed in the new interface at `/app/`, without opening the full settings editor:

- **Add feed** (`/app/feeds/new`) takes a source URL (YouTube, Vimeo, SoundCloud, Twitch or Rumble) and checks it as you leave the field. The feed ID is suggested from the URL and can be edited before saving. You can also set the format, quality, how often to check, episodes checked per update, maximum video height, how many episodes to keep, and whether the feed is in the OPML file or hidden from directories.
- **Feed configuration** (`/app/feeds/<feed ID>/settings`) changes every option of an existing feed. Anything you do not change is left exactly as it was.
- **Update now** queues an update, on a feed's page and in its studio.

Changes are validated and applied like any save in the settings editor (an invalid configuration is never saved), and a new feed starts its first update straight away. Feeds are saved to the management database, not the configuration file (see [Where settings live](#where-settings-live)). A saved feed cannot be removed or renamed in the settings editor; retire it and delete it in [Sunset Desk](#permanent-deletion).

### Audio profiles

An audio profile is a named copy of a feed's Processing settings: SponsorBlock (on or off, categories, fewest votes), silence shortening, and signature rules. Profiles are kept in the management database and are for administrators only. Work with them in the **Audio profile** panel at the top of the Processing section of Feed configuration:

- **Save as new profile** stores the feed's saved Processing settings under a new name. **Replace with this feed's settings** overwrites the selected profile with them. **Delete profile** removes it.
- **Preview copy** lists every setting that copying the selected profile would change, with the feed's current value beside the profile's. Nothing is saved yet. **Copy into this feed** then writes the profile's values into the feed. A setting the profile leaves unset is removed from the feed, so the feed uses the default.
- The feed keeps its own copy. It remembers only which profile it copied, and the panel shows "Copied from …". Editing or deleting the profile later never changes the feed. When the profile has changed since the copy, the panel says so, and you update the feed by previewing and copying again.
- The copy is refused when the profile or the feed's Processing settings changed after the preview, so review the new preview. A change to another setting of the feed does not affect it. A copy is validated like any save. For example, a signature rule whose file is not in this feed's signatures folder is refused, and nothing is written.
- The copied settings apply to episodes downloaded from then on. Episodes already downloaded change only when they are reprocessed.

Save or discard unsaved changes in the form before you use a profile.

## Feeds, activity and storage

**Activity** shows the latest result and next scheduled run of every feed; click a feed's name for its detail page with the last run, episode counts and its newest episodes, or **Edit settings** to jump to that feed in the configuration editor. **Storage** totals the downloaded episode files per feed. Boolean options in the editor are toggle switches; **Reset to default** removes the stored value.

### Finding a repeated intro or outro

On the **Processing** page, **Find intro** and **Find outro** compare a show's recent episodes and extract the audio they share as a candidate signature clip, which you confirm with Check or Scan before adding it as a rule. See [Finding a repeated intro or outro](repeated-clips.md) for how it works, its requirements and its limits.

### Cutting a clip by hand

When the finder does not find what you want, cut the clip yourself. On the **Processing** page, **Create a clip from an episode** (or **Pick range…** on a row of the downloaded-episodes table) loads an episode's waveform and plays the whole episode:

- **Playing and scrubbing.** **Play/Pause** plays the whole stored episode, not just a selection. **⏪ / ⏩** jump back or forward by the interval chosen in **Jump** (1 s, 5 s, 10 s, 30 s or 1 min). A cyan playhead follows the audio and the view scrolls to keep it on screen while it plays. Click the waveform to move the playhead, and use **Set start here** / **Set end here** to mark the selection edges from it while you listen. Keyboard shortcuts work inside the panel when no field has focus: Space plays or pauses, ← and → jump, `[` and `]` set the start and end.
- **Moving through the episode.** When zoomed in, the **scroll bar** under the waveform moves the visible window: drag its thumb, click the track, use the ◀ ▶ buttons, or focus the thumb and use the arrow, Page and Home/End keys. Shift + scroll pans, and Ctrl + scroll zooms around the pointer. The waveform stays detailed as you move: the page loads a detailed outline for the area around the view ahead of you.
- **Selecting.** Drag across the waveform to select a section. Drag either edge to adjust it; dragging an edge past the other flips them. Hovering shows the timestamp under the cursor.
- **Zooming.** **Zoom to selection** zooms to the section to place its edges to a few milliseconds; **Zoom out** and **Whole episode** go back.
- **Exact times.** Type into **Start** and **End** (seconds such as `83.5`, or `1:23.5`, or `1:02:03.25`), or nudge them by 0.1 or 1 second. Typing and dragging stay in sync.
- **Listening to the selection.** **▶ Play selection** plays just the selection with optional 1 or 3 seconds of context, then stops; **Loop** repeats it so you can fine-tune the edges by ear.
- **Saving.** **Create clip** saves the selection as a `.wav` in the show's signatures directory (a clip must be 0.5 to 120 seconds long). Replacing an existing name asks first. The new clip is selected in the rule form so you can Check or Scan it and then add it as a rule.

Selecting from an episode needs its media on local storage. The clip is cut from the stored file, so it comes from what is stored now: a section already trimmed out by a rule is not there to select. Whole-episode playback uses your browser's own audio support, so a stored format your browser cannot play (some video containers, for example) will show an error while the waveform and clip tools keep working.

### Skip segments for an episode

Click an episode on a feed's page to see what its skip sources report. The timeline marks each segment on the episode's waveform: SponsorBlock segments for the video (when SponsorBlock is on for the feed) and signature clips found by a check. Solid bars are what your settings remove when downloading; outlined bars are only reported, for example a SponsorBlock category you did not select. The side panel totals the removal with the same trim plan downloads use, so the preview shows the final duration, and each segment's details explain why it is or is not removed.

Signature clips are searched on demand: use **Check** on a rule to look for it in this episode. Times are on the original recording, so an episode that was already trimmed at download is shorter than the timeline, and the waveform (drawn from the stored file) is then not time-aligned. The SponsorBlock lookup contacts the public SponsorBlock API and is cached for ten minutes; nothing is looked up when SponsorBlock is off for the feed. Each time an episode's media is processed (a download, or a reprocess), Podsync records what each source found and what was cut, so the page can show it later even after a restart and even though the stored file no longer contains the removed parts. Finished signature jobs are also kept in the management database for the history retention period, so their results remain available after a restart. Queued and running jobs exist only in memory. **Reprocess episode** re-downloads the episode and processes it again with the feed's current SponsorBlock, signature and [silence](silence.md) settings; the stored file is replaced only if that succeeds. Apart from running checks and reprocessing, the page is read-only: change what is removed in the feed's settings.

## Where settings live

Each setting has one owner (decision `0008` in `docs/wayfinder/tickets/`):

| Settings | Owner | In the editor |
| --- | --- | --- |
| `[feeds]`, `[cleanup]`, `downloader.self_update`, `downloader.timeout` | Management database | Editable |
| `[tokens]`, `admin.password_hash`, `oidc.client_secret`, `providers.rumble.cookies_file` | Configuration file (secret references) | Write-only |
| Everything else: `[server]`, `[storage]`, `[database]`, `[log]`, `[admin]`, `[signatures]`, `[audiobookshelf]`, `[hooks]`, `[access]`, `[oidc]`, `[outbound]`, `downloader.custom_binary` | Configuration file or environment (deployment settings) | Read-only |

On its first start, Podsync imports the feeds and global settings from the configuration file into the management database. An existing installation keeps the same feeds and settings. After that:

- Edits to these settings in the file are ignored. Podsync logs one warning per changed feed, and one for the global settings, each time it starts or first notices the change.
- `podsync --reimport` prints what a re-import would add, change or remove, and writes nothing. `podsync --reimport --apply` writes the additions and changes. Then send `SIGHUP` or restart a running Podsync.
- A re-import never removes a feed. Feeds the file no longer has are listed and kept. To remove a feed, retire it and then delete it permanently in [Sunset Desk](#permanent-deletion).
- To change a deployment setting, edit the configuration file or set an environment variable. The file watcher applies the settings that can change while Podsync runs, and the rest need a restart.

## Editing the configuration

The **Configuration** tab shows every option from the configuration schema, grouped by section, with its description. Deployment settings are shown with a **read-only** badge and cannot be changed here; see [Where settings live](#where-settings-live). Use **Find an option** to search option names and descriptions; matching options remain visible with their containing sections expanded. API tokens, signature rules and hooks can be added, renamed, reordered and removed. Feeds can be added; a saved feed cannot be removed or renamed here, and a save that tries is refused with a message pointing to Sunset Desk. An empty value generally means “unset” and lets Podsync apply its default; use **Check** to see whether a combination of settings is valid before saving.

Common destinations: add a feed under `[feeds]`; configure provider API keys under `[tokens]`; set global retention under `[cleanup]`; configure Rumble Premium cookies under `[providers.rumble]`; set the public podcast address under `[server]`; choose local or S3 storage under `[storage]`; and configure signature audio processing under `[signatures]` and each feed's `signature_rules`.

Feed IDs are safe single path components. Letters, digits, spaces and `.`, `_` or `-` inside the name are accepted (for example `news.daily` or `my show`); an empty ID, `.`, `..`, a leading or trailing dot or space, a path separator, a control character or a Windows-unsafe path character are refused. `custom_format.extension` must be letters and digits only (for example `m4a`). Startup, import and admin saves report these problems at `feeds.<id>` and `feeds.<id>.custom_format.extension`.

- **Check** validates the edited configuration exactly as startup would (unknown keys, value types, cron schedules, signature files, `ffmpeg` availability) and shows a preview of the configuration that will be applied. Nothing is saved. A change to a deployment setting is reported as an error. Each problem is listed with the option it concerns; the option is highlighted in the form, and clicking the problem jumps to it.
- **Save** validates again, saves feeds and global settings to the management database and secrets to the configuration file, and applies them immediately: feeds, tokens and other [reloadable settings](../README.md#reloading-the-configuration) take effect right away, and the result lists added, updated and removed feeds. An invalid configuration is never saved.
- **Settings that need a restart** (`[server]`, `[storage]`, `[database]`, `[downloader]`, `[log]`, `[signatures]`, `[audiobookshelf]`, `[admin]`) are saved but show a banner until Podsync is restarted.

Saving a secret rewrites the configuration file in a standard format, so hand-written comments and formatting are not retained, and a copy of the previous file is kept in **History**. Saving only feeds or global settings leaves the file untouched. Unknown configuration keys are rejected by validation rather than silently discarded; use the reported path to correct a typo or section placement. Options set by environment variables are displayed but disabled because the environment value takes precedence.

### Export and import

**Export** downloads the configuration file with every secret (API tokens, the admin password hash and the OIDC client secret) replaced by a placeholder, so it is safe to archive or share. **Export** includes the feeds and global settings from the management database. **Import** reads a file in the same format as your configuration file, validates it, and loads it into the editor as unsaved changes; nothing is written until you use **Check** and **Save**. An import adds and updates feeds and global settings. Feeds the file does not have are kept, and deployment settings keep their current values. Secret values in an imported file are never returned to the browser either: the import response contains only the unchanged placeholder where a current secret exists, or drops the secret and counts it in `secrets_ignored`; enter any new secret in the editor. Redacted values (from an export) keep the current secret, and any with nothing to keep must be entered in the editor.

### Files and folders

- **Audiobookshelf directory:** a feed's `audiobookshelf.directory` suggests the folders that already exist under the running `audiobookshelf.podcast_root`.
- **Signature files:** a signature rule's `file` suggests the clips in that feed's signatures folder (`<signatures root>/<feed ID>/signatures/`), and **Upload…** adds one. Uploads must be audio (wav, mp3, m4a, flac, ogg, opus or aac, up to 50 MB) and are checked with `ffprobe` when it is installed. Uploading a name that already exists asks before replacing it. Uploads are logged with the admin user name.

Both use the running configuration: after changing `podcast_root` or `[signatures] root_dir`, save (and restart for `[signatures]`) before browsing.

### How the file is written

When a save changes a secret, the editor writes the whole file in the same format it was in (TOML, YAML or JSON), in a standard order, with each option's description as a comment. **Comments you added by hand are not kept** when the editor saves; the previous file is kept in History (see below), so nothing is lost.

Every write is parsed back and compared with what you saved before anything reaches disk. The file is replaced atomically (written to a temporary file and renamed). If the configuration file itself is a Docker single-file bind mount, renaming is not possible and the file is rewritten in place instead; mount the directory that contains the file to get atomic saves (see [Reloading the configuration](../README.md#reloading-the-configuration)).

### Hand edits and conflicts

The editor remembers which version of the configuration it loaded: the file and the management database together. If either changes before you save (you edited the file by hand, another admin saved, or a re-import ran), the save is refused and nothing is overwritten; load the current configuration and redo your change. Hand edits to deployment settings and secrets are applied by the normal [file watcher](../README.md#reloading-the-configuration).

### Secrets

API tokens, the admin password hash and the OIDC client secret are **write-only**. They are never sent to the browser: the editor shows "Set (hidden)", and you can replace or remove a value but not read it. For token providers, add a provider key (for example `youtube` or `vimeo`) and enter one or more keys; multiple keys are rotated.

The configuration API keeps the write-only guarantee in every response. `GET /api/config` masks every secret-marked schema field with `__podsync_secret_unchanged__`. `POST /api/config/validate` and `PUT /api/config` (successful saves and `422` validation errors) render `validation.preview` from a masked document, so API tokens (including list entries), `admin.password_hash` and `oidc.client_secret` appear only as the placeholder; the server restores the real values internally for validation and saving, and validation or error messages never echo secret values. `POST /api/config/import` masks current and imported secret values the same way. Sending the placeholder back keeps the current secret; replacing a secret requires entering a new value.

The admin password is set with **Set password** under `[admin]`: the password is hashed on the server with bcrypt, and only the hash is written. It takes effect after a restart.

### Environment overrides

Options set by environment variables (`PODSYNC__<SECTION>__<KEY>` or `PODSYNC_<PROVIDER>_API_KEY`) are shown disabled with the variable's name: the environment wins over the file, so editing them would have no effect. Environment values are never written to the file.

### History

Every save that rewrites the configuration file first keeps the replaced file next to it as `<name>.bak.<UTC time>` (the last 10 versions, readable only by the Podsync user because they contain secrets). The **History** tab lists them. Restoring one from the editor is no longer offered: it would change deployment settings, which are read-only here, and its feeds are no longer read from the file. To roll the file back, copy a version over it by hand.

Every save is logged with the admin user name.

## Recovery Vault

The Recovery Vault writes encrypted backups of the management database. A backup holds a consistent snapshot of that database (users, settings, feeds, import records and history) and a manifest with the name, size and SHA-256 of every media object. Media files stay in storage and are not copied. The episode database (`[database] dir`) is not part of a backup.

Backups are encrypted with [age](https://age-encryption.org) to an operator key that Podsync never stores:

1. Create a key pair on a machine you trust: `age-keygen -o podsync-recovery.txt`. It prints the public key (`age1...`).
2. Keep `podsync-recovery.txt` off Podsync's data volumes. Only this file can decrypt a backup.
3. Configure the vault and restart Podsync:

   ```toml
   [recovery]
   directory = "/backups/podsync"
   recipient = "age1..."
   # Optional. Needed only to rehearse and apply a restore.
   identity_file = "/secure/podsync-recovery.txt"
   ```

`directory` is created with mode `0700` and must be outside media storage; the management database must not be inside it. `identity_file` must be outside both. Snapshot, restore and `.pre-restore-*` database copies are owner-only (`0600`), and the management database and migration backups are also owner-only. These are deployment settings, so a change needs a restart. Media storage means the effective local media root: `storage.local.data_dir`, or the deprecated `server.data_dir` when that is the only setting. S3 storage has no local media root for this check.

The **Recovery Vault** workspace (`/app/recovery-vault`, administrators only) lists the backups and their passing rehearsals, and creates, rehearses and restores them. It needs the admin interface.

**Create a backup** with `podsync --config config.toml --backup` while Podsync is stopped, or with **Create backup** in the workspace while it runs. The command prints the new backup's ID, such as `backup-20261213T080000Z-123.age`.

**Rehearse a restore** with `podsync --config config.toml --rehearse-backup <id>`, or with **Rehearse** in the workspace/API while Podsync runs. A rehearsal opens no database, so it can run while Podsync runs. In a running server the rehearsal holds the restore gate for its whole window: scheduled updates and downloads, hooks and webhook deliveries are paused, queued scheduler work waits, and state-changing admin requests are refused while reads and operation polling stay available. A rehearsal from the command line has no running service to gate. The rehearsal checks free space first, decrypts the backup into a new `rehearsal-*` directory inside the vault, and verifies, in order:

- that the backup decrypts with `identity_file`, and that the encrypted stream is complete and unmodified;
- that the archive holds exactly the manifest and the database, and that the database matches the manifest's size and SHA-256;
- that the database passes SQLite's integrity and foreign key checks, and that its schema is exactly the one its version defines and not newer than this Podsync;
- that every media object in the manifest is still in storage with the same size and SHA-256.

A rehearsal never writes the live database or media. When it fails, it removes everything it decrypted and says why, and the restore gate releases so service resumes. When it passes, it keeps only `report.json` in its directory and deletes the decrypted database.

A rehearsal is refused before anything is written when the vault's filesystem has less free space than twice the backup's size. The error states both numbers, for example `restore rehearsal requires 2048 free bytes; 1000 bytes are available`. The command prints it as JSON with `kind: "insufficient_storage"`, `required_bytes` and `available_bytes`; the API returns the same body with status `507`.

**Applying a restore** uses the shared safeguard (see [Destructive actions](#destructive-actions)). Open the **Recovery Vault** workspace (`/app/recovery-vault`), rehearse the backup, then choose **Plan restore**. The plan is the backup's latest passing rehearsal: its size, schema version, database checksum, the media checksums it verified, and what a restore changes. Type `restore <backup ID>` exactly, for example `restore backup-20261213T141438Z-645924202.age`, and choose **Restore this backup**.

The admin API returns `503` while the database is replaced. While a restore or rehearsal runs, state-changing admin requests get `409`; reads and operation polling stay available so the restore operation can be followed. If rollback itself fails, Podsync stays in maintenance mode with updates, downloads, hooks and webhook deliveries paused until restart; inspect the server log and the preserved database files. A restore failure before the swap leaves live data unchanged. A swap that cannot reopen the store can have an uncertain outcome, so inspect the database and its preserved `.pre-restore-*` copy before trying again.

A restore runs as an operation, and only when no other operation is unfinished: a feed update, a scan, a backup or a rehearsal makes it wait with `409`. It holds the runtime restore gate for the whole restore window: a scheduled update tick during the window does not queue a catch-up run, queued scheduler work waits, webhooks are not claimed or sent, and hooks and downloads are refused or stopped at their boundaries. Existing in-flight operations are excluded by the restore admission check; a standalone rehearsal does not cancel a running operation, but new starts are paused and hooks are skipped while it runs. The gate releases when the restore finishes or rolls back, and stays held only if rollback itself fails.

Inside that window the restore rehearses the backup again with the database open. Then it closes the management database, waits until no connection is open, moves the database and any `-wal` and `-shm` files aside with a `.pre-restore-<time>` suffix, puts the backup's database in place and opens it again. During that swap, which takes a few seconds, every admin request gets `503` with the maintenance flag. Podsync then validates the restored management store (SQLite integrity and foreign keys, exact schema version, and reads of feeds, feed lifecycles and settings), loads the restored feeds and settings as `SIGHUP` would, and reconciles each restored feed's retirement state, update gate and cron schedule. An injected or configured post-cutover verification then must pass; the built-in server verifies that the reloaded configuration, scheduler gates and schedules agree with the restored lifecycles. Sessions are restored too, so anyone signed in after the backup is signed out. Media and the episode database are not changed.

If reload, reconciliation or post-cutover verification fails after the swap, Podsync automatically swaps the pre-restore database back from its `.pre-restore-*` files, validates it, reloads and reconciles the previous feeds and schedules, and resumes service in the prior state. The discarded restored database is kept beside the live one with a `.rolled-back-restore-*` suffix, and the vault backup file is untouched. The operation fails with a message saying the restore was rolled back and live state was preserved. If rollback itself fails, the operation reports that Podsync remains in maintenance with updates, downloads, hooks and webhooks paused and requires a restart.

To restore with Podsync stopped instead, after a passing rehearsal:

1. Stop Podsync.
2. Decrypt and unpack the backup: `age -d -i podsync-recovery.txt backup-....age | tar -x management.sqlite`.
3. Move the current management database and any `-wal` and `-shm` files beside it out of the way.
4. Copy `management.sqlite` to the `[database] management_file` path, then start Podsync.

If Podsync stops during a backup or a rehearsal, the next server start with the admin interface enabled, or the next `--backup`, removes the temporary files and decrypted databases left in the vault. Reports of passed rehearsals stay.

## Destructive actions

Every action that deletes or replaces data uses one safeguard (decision `0017`, `pkg/safeguard`):

1. The server computes a **dry-run plan** of exactly what the action will do and returns it with a `token`, the SHA-256 of the plan's contents, and `confirm`, the text to type.
2. The action is sent with that `token` and the `confirm` text typed exactly, case and spaces included.
3. The server computes the plan again. It refuses with `422` when the token or the typed text is missing or wrong, and with `409` when the plan changed since it was shown. Nothing is changed by a refusal.

| Action | Where | Text to type |
| --- | --- | --- |
| Storage cleanup | Media Archive, `POST /api/v1/feeds/{id}/archive/cleanup` | The feed ID |
| Restore | Recovery Vault, `POST /api/v1/recovery/backups/{id}/restore` | `restore <backup ID>` |
| Permanent feed deletion | Sunset Desk, `POST /api/v1/feeds/{id}/delete` | The feed ID |

A restore has no feed ID, so its text names the backup. Permanent deletion is described in [Permanent deletion](#permanent-deletion).

**Consequential actions** use a plain confirmation: the request carries `"confirmed": true` and a token of the state it was confirmed against, and the server refuses a missing flag or token with `422` and a stale token with `409`.

| Action | Token |
| --- | --- |
| Engine Room rollback, pin and unpin | `token` from `GET /api/v1/engine` |
| Rebuild a feed's RSS | `token` from `GET /api/v1/publications?feed_id=...` |
| Episode Ledger protect, unprotect, unpublish and undo | The episode's `revision` |

### Storage cleanup

In the Media Archive, choose a podcast. The cleanup plan uses the same selector as scheduled retention: episodes past the feed's `clean.keep_last`, never protected or unpublished ones, each with its file's size and checksum. It also lists findings for missing, shared, protected, staged and unknown objects. Type the feed ID and choose **Delete N files**. Podsync recomputes the plan and findings under the feed's lock, deletes exactly those candidates, marks the episodes cleaned, and rebuilds the feed. Shared or staged objects are skipped or reported and never deleted. Cleanup keeps each cleaned episode's title, description, discovery metadata and history so it can still be restored later. If an update, protection change, new finding or storage change landed in between, the plan is stale, so the cleanup is refused with `409` and the new plan is shown. Source files left by a storage migration are not part of a cleanup.

### Re-import never removes a feed

`podsync --reimport` lists the feeds the configuration file no longer has and keeps them:

```
  Feeds missing from the file, kept (1): show
  A re-import never removes a feed. To delete one permanently, retire it in Sunset Desk, then delete it there.
```

The settings editor refuses to remove or rename a saved feed for the same reason. The only way to remove a feed is [permanent deletion](#permanent-deletion), so it always needs retirement, a backup and the typed feed ID.

## Engine Room

The **Engine Room** workspace (`/app/engine-room`, administrators only) manages the downloader binary and lists the hooks feeds may run.

**Versions.** Podsync keeps up to three yt-dlp binaries that self-update fetched, in `engines/` beside the management database, one directory per version. The deployment's own binary (`downloader.custom_binary`, or `yt-dlp` then `youtube-dl` on `PATH`) is always available as **Deployment binary** and is not one of the three. A new install, and an upgraded one, runs the deployment's binary until self-update installs a version or an administrator rolls back to one.

- **Roll back** makes a kept version, or the deployment binary, the one every later download runs. Downloads already running finish with the binary they started with. A version whose binary is missing from disk is refused with `409`.
- **Pin** makes a version run and holds it there: it is never pruned, and self-update does not replace it. New releases are still fetched and kept for a later rollback, and the oldest unpinned ones are pruned. Rolling back to another version, or pinning one, is refused with `409` until you **Unpin**. Unpinning leaves the same version running.
- Every install, prune, rollback, pin and unpin is recorded with who made it. The history follows the 90-day history retention.
- When `downloader.custom_binary` is set, that binary always runs, self-update is off, and rollback and pin are refused.

**Self-update** is off by default, for new and upgraded installs. While it is off, Podsync fetches nothing. An administrator turns it on with the management setting `downloader.self_update` (in the editor, or a configuration file that has not been imported yet); it applies after a restart. When on, Podsync checks the latest yt-dlp release on GitHub at start and every 24 hours. It downloads the release's `SHA2-256SUMS`, skips a release it already keeps, checks the binary's SHA-256, runs it with `--version`, and keeps it under that version. The new version runs at once unless a version is pinned. An install that already had `self_update = true` in its imported settings keeps it on: that was an administrator's choice. The shipped `config.toml.example` now has it off.

**Hooks.** A feed's `post_episode_download` and `on_episode_download_error` hooks run commands on the Podsync host, so the admin interface can only choose them from the deployment's allow-list:

```toml
[[hooks.allow]]
name = "notify"
command = ["curl", "-X", "POST", "-d", "New episode: $EPISODE_TITLE", "https://webhook.example.com/notify"]
timeout = 30

[feeds.news]
  [[feeds.news.post_episode_download]]
  name = "notify"
```

- `[hooks]` is a deployment setting: edit it in the configuration file. The Engine Room lists it, and Feed configuration offers only its names.
- The server enforces the list on every admin save (`PUT /api/config`, which the editor's import also goes through). A name that is not on the list, a new command, or a changed command is refused with `422`, and nothing is stored. `POST /api/config/validate` reports the same issues.
- Commands written in the configuration file itself (`command = [...]` in a feed's hook) still run, and an admin save that keeps them unchanged is accepted. The interface shows them read-only and can remove them, but cannot add or change one.
- A feed hook that names an entry missing from the list stops the configuration from loading, with the feed and hook in the error.
- A multi-argument command always runs directly: setting `shell` on it is refused when the configuration loads and when the admin API validates a save. A single-string command can name `sh`, `cmd`, `powershell` or `pwsh` (or `none` to force direct execution without a shell); unsupported shells are refused. A single-string command with shell syntax and no `shell` uses the platform shell.
- Hooks do not inherit the Podsync process environment. They receive only the documented hook variables (`EPISODE_FILE`, `FEED_NAME`, `EPISODE_TITLE`, and `ERROR_MESSAGE` for download-error hooks) plus a safe process allow-list: `PATH`, `HOME`, `USERPROFILE`, `TMPDIR`, `TEMP`, `TMP`, `LANG`, `LC_ALL`, `LC_CTYPE`, `LC_MESSAGES`, `LANGUAGE`, `TZ`, and the Windows essentials `SystemRoot`, `ComSpec`, `PATHEXT`, `WINDIR`, `SYSTEMDRIVE`, `HOMEDRIVE`, `HOMEPATH`, `PSMODULEPATH` and `OS`. `PODSYNC_*` tokens, API keys, passwords, cookies and every other process variable are withheld.
- Hooks in both lists run one at a time in configuration order. A hook has a timeout (60 seconds by default); when it expires Podsync stops the hook and records a failed outcome with a clear timeout error. A hook failure is logged and recorded in the Decision Trace, but does not fail the episode or the feed run.
- The editor at `/` is driven by the schema, which offers the list's names for `name`. It still shows a free-text command field for hooks; the server refuses anything typed there.

## Signal Desk alerts and incidents

Signal Desk sends matching events to enabled webhook destinations. Create a rule for the event types, feed, minimum severity, optional reason code and delivery policy, then add a destination. Put the webhook URL in an environment variable or a file outside the management database and enter only `env:NAME` or `file:PATH` in Signal Desk. Literal URLs are refused. The resolved URL never appears in the management database or API. Allow its origin under deployment-owned `[outbound] allowed_origins`; private, loopback and link-local addresses also need an explicit `[outbound] private_cidrs` exception. The destination is checked again on every attempt. Redirects are not followed.

Rules use the fixed event catalogue and have no expressions. A rule filters by enabled state, event types, optional feed ID, minimum severity and optional reason code (`reason`). An empty reason filter matches any reason. A matching enabled feed-specific rule replaces global rule matches for that event; feed-specific versus global is precedence, not a conflict. Each rule has a delivery policy: `immediate` (the default and the behavior of older rules), `aggregate`, `daily_digest` or `suppress`. Aggregate rules coalesce matching events per rule and feed over `group_window_seconds`, defaulting to 900 seconds (15 minutes) when zero. Daily digest rules coalesce per rule and feed until the next `digest_hour` UTC, defaulting to 08:00 UTC. A rule may set `cooldown_seconds` (default 0) to suppress repeated notifications for the same rule, feed and event type while still recording the event and its rule match. Events coalesced into an aggregate or digest delivery are kept in one durable batch, and its webhook payload carries `delivery_policy`, `event_count` and `events` with each event's id, type, severity, feed ID, time and reason. No event is dropped from history.

Podsync checks conflicts before saving an enabled rule inside the same transaction as the write. An enabled rule conflicts when another enabled rule has the same feed scope, overlapping event types and overlapping reason filters, but a different delivery policy, effective grouping window or cooldown. Editing a rule does not conflict with itself. Disabled rules do not conflict, and a feed-specific rule and a global rule do not conflict. A conflicting save returns `409` with a typed conflict error naming the other rule and stores nothing. Signal Desk shows that refusal in place. Identical routes are deduplicated on delivery.

The management-owned Signal Desk delivery settings have these defaults: quiet hours off, quiet hours 22:00 to 07:00 UTC, critical fallback on, daily digest hour 08:00 UTC. When quiet hours are enabled, non-critical immediate deliveries are queued with a delivery time at the end of the quiet window; aggregate and digest batches due during quiet hours are delayed to its end. Quiet hours are a UTC clock window, and the start minute is included while the end minute is excluded. Critical events bypass suppress, cooldown, quiet hours, aggregation, digesting and incident alert deduplication. When a critical event has no matching enabled rule, the critical fallback policy routes it immediately to every enabled webhook destination unless an administrator turns the setting off; with fallback off the event is still recorded. A matching suppress rule never hides a critical event.

Podsync sends a JSON event with `X-Podsync-Event-ID` set to the stable event ID. A 2xx response confirms delivery. Failures retry after 1, 2, 4, 8 and later growing minute gaps, up to eight attempts by default. Signal Desk's maximum-attempt setting is management-owned and accepts 1 to 32. Each attempt records its time, HTTP status or safe error code for 90 days; closed aggregate and digest batches and stale cooldown records are pruned on the same 90-day boundary. The retry queue is independent of event processing and publication: a recipient failure never changes a feed update, and due work survives restart. After a crash during a request, the attempt is marked `outcome_unknown` when the worker recovers, and the next request uses the same event ID; receivers should deduplicate by that ID. A disabled or removed destination stops queued work. Editing a destination does not redirect events already queued for its previous URL reference.

Headless runs send due webhooks before exiting. A failed delivery is retried on a later headless run once its backoff period has elapsed.

## Sunset Desk

Sunset Desk at `/app/sunset` changes a feed's independent lifecycle states without removing its identity, configuration, history or media. Pause and resume stop or return scheduled updates without an immediate backlog run. Archive stops updates and freezes automatic retention cleanup. Unpublish disables public RSS and enclosure access (`404`), excludes the feed from OPML and saves its OPML preference; republish restores the same addresses and saved preference. Retirement stops updates and keeps the last published bytes, and restore returns the feed paused and unpublished with its saved OPML preference until it is explicitly resumed and republished. Each action uses the server's sealed plan and confirmation; stale revisions return `409`.

Editing a paused, archived or retired feed keeps it withheld from scheduling; its edited schedule takes effect on resume. Headless runs skip feeds whose updates are stopped. If the state saves but the running schedule cannot be changed, the API returns `202` with `runtime_warning`. Sunset Desk asks for a restart, which rebuilds schedules from the stored state.

The management database is authoritative for whether a feed is paused, archived, unpublished, retired or deleting. At startup Podsync builds the update gate and the cron schedule from it, then checks each feed: a stopped feed must be blocked and have no cron entry, and an active feed must be open and scheduled. Podsync repairs a feed that disagrees, logs a warning, and records one `feed_state_corrected` event for it in Signal Desk. Publication state is independent, so an unpublished-only feed keeps scheduling. A crash between the database commit and the schedule change leaves only the saved state, so the next start applies it and records nothing. A second start after a repair changes nothing. If every configured feed is retired, startup logs `Every feed is retired, so no feed will update`; paused or archived installations get a similar warning, and the admin interface stays available.

### Permanent deletion

An administrator can delete a retired feed permanently. Listeners get `403`. Deletion uses the shared safeguard (see [Destructive actions](#destructive-actions)) and needs the Recovery Vault configured.

1. In Sunset Desk, choose **Plan deletion of `<feed>`** on a retired feed. An active feed has no deletion plan; retire it first.
2. Review the plan. It lists the feed record, the Recovery Vault backup that will keep its settings, every published file (the RSS document and each media file, with sizes), the number of episode records, the management records by kind, and the signal rules scoped to the feed. Webhook destinations are global, so none is removed.
3. Type the feed ID exactly and confirm. Another feed's ID, a different case or extra spaces are refused with `422`. A plan that changed since it was shown is refused with `409`, and the new plan is shown.

The deletion needs a backup made after the feed was retired. If there is none, Podsync creates one first; if that backup fails, nothing is deleted. Backups hold the management database, not media, so the deleted media files cannot be restored from them.

Podsync refuses deletion with `409` and lists blockers when the feed has an update still running, a queued or running operation for it, a Recovery Vault operation running, a protected or unpublished episode, or a shared, staged or unknown object under its storage namespace. Blockers are revalidated under the retirement lock: any blocker appearing after the dry run makes the plan stale (`409`) and nothing changes, and a blocked deletion creates no backup and records no `feed_deleted` event. After the checks pass, Podsync marks the feed as being deleted, removes its Audiobookshelf links, RSS document, media files and episode records, and in one transaction deletes its management records and settings and records a `feed_deleted` event. Event history and incidents stay. Finally it reloads the schedule and removes the feed's update gate. Only files named `<feed>.xml` or under `<feed>/` are removed; other feeds' files are not touched. Sunset Desk shows the blockers and disables deletion until they are resolved.

If Podsync stops partway, the feed stays retired and blocked, and Sunset Desk shows **Finish deleting `<feed>`** in place of Restore: a feed being deleted cannot be restored. Its plan lists what remains. Confirming it again finishes the deletion; every step skips what is already gone.

The configuration file is not changed. If it still has the deleted feed, Podsync logs the usual drift warning, and a later `podsync --reimport --apply` adds it back as a new feed. Remove the feed from the file too.

Signal Desk groups actionable events into incidents. `update_failed`, `feed_retired`, and `storage_nearly_full` open incidents; informational `update_succeeded`, `feed_restored`, `feed_paused`, `feed_resumed` and `feed_republished` remain in event history without opening one. `feed_state_corrected` is a warning that records a repair Podsync already made, so it opens no incident either. `feed_archived`, `feed_unpublished` and `feed_deleted` record lifecycle changes that already happened, so they open no incident. Events for the same feed and type join an open incident when they arrive no more than the grouping window after its previous event. The boundary is included, and nearby events that commit out of timestamp order stay together without moving the incident's last-event time backward. The default is one hour, and the window is a management setting from 1 second to 7 days. Every event is recorded, but a repeated problem sends no additional webhook after its incident has an alert target. If there was no matching rule or enabled destination at the first event, the first later event with a target sends once. A successful update closes every open `update_failed` incident for that feed, including older incidents outside the grouping window. An administrator can close an incident after confirming; a later problem starts a new one. Open incidents appear first, with a Show more control for older incidents.

## API

The dashboard is backed by a small JSON API on the admin port (all endpoints require authentication):

| Endpoint | Description |
| --- | --- |
| `GET /api/me` | The signed-in user, their role, the auth mode and the Podsync version. `auth_method` says how this request signed in: `password` or `oidc` (a session), `basic` or `proxy`, or empty for a session started before Podsync recorded it. |
| `GET /api/status` | Every configured feed with schedule, next run, last success/failure (URL queries and secret-like values redacted), episode counts by state, Audiobookshelf link count and skipped Premium episodes, plus the Rumble session status. |
| `GET /api/v1/library` | Every configured feed as the Library shows it: `id`, `title` (the configured title, else the source's, else the ID), `author`, `category`, `url`, `provider` (`youtube`, `vimeo`, `soundcloud`, `twitch` or `rumble`; absent when the URL is not recognised), `format`, `schedule`, `next_run`, `last_success_at`, `last_failure_at`, `last_failure` (URLs in it lose their query, which can hold an API key), `episodes` (counts by state), `artwork_url` when the feed has artwork, `rss_url`, the feed's public RSS address under `server.hostname`, `audiobookshelf` (`directory` and `linked`, the episodes hardlinked there) when the feed exports to Audiobookshelf, and `premium_skipped`, the episodes waiting on an entitled Rumble session. |
| `GET /api/v1/feeds/{id}/ledger` | Administrator episode inventory with lifecycle, reason code, `protected`, `unpublished` and policy `revision`. All known episodes are returned; the browser renders 50 at a time. |
| `GET /api/v1/media-archive` | Latest completed process-local inventory (`objects`, `bytes`, `findings`, `finding_counts`, `scanned_at`). Each object has its relative name, size, modification time and SHA-256; findings classify missing, shared, protected, staged and unknown objects separately from lifecycle. No timestamp means no completed scan. |
| `POST /api/v1/media-archive/scan` | Start or follow a checksum scan. Returns `202` with an `operation_id`; poll operations, then reload the inventory after success. |
| `GET /api/v1/recovery` | Recovery Vault state: `enabled`, `can_rehearse` (an identity file is configured), `backups` (newest first, with `id`, `size`, `created_at`) and the `rehearsals` that passed. |
| `POST /api/v1/recovery/backups` | Start a backup. Returns `202` with an `operation_id`. `422` when no vault is configured. One vault operation runs at a time: asking again follows the running backup, and `409` refuses a backup while a rehearsal runs. |
| `POST /api/v1/recovery/backups/{id}/rehearse` | Start a restore rehearsal of one backup. Returns `202` with an `operation_id`; if verification fails, the operation fails and its `error` says why. During the rehearsal, scheduled updates/downloads, hooks and webhook deliveries are paused and state-changing admin requests get `409`. `404` for an unknown ID, `409` while another vault operation runs, `422` without an identity file, and `507` with `required_bytes` and `available_bytes` when free space is under twice the backup's size. |
| `GET /api/v1/recovery/backups/{id}/restore-plan` | The restore's dry-run plan: `backup`, its latest passing `rehearsal`, the `effects` of a restore, `token`, and `confirm` (`restore <id>`). `422` when the backup has not passed a rehearsal or no identity file is configured, `404` for an unknown ID. |
| `POST /api/v1/recovery/backups/{id}/restore` | Apply the backup with `{"token": ..., "confirm": "restore <id>"}`. Returns `202` with an `operation_id`. `422` without the token or the exact text, `409` when the plan changed or any operation is unfinished, `507` as for a rehearsal. While the restore window runs, scheduled updates/downloads, hooks and webhook deliveries are paused and state-changing admin requests get `409`; operation polling stays available. While the database is swapped, every request gets `503` with `maintenance: true`. A failed cutover rolls back and its operation error says live state was preserved; a failed rollback reports maintenance mode and restart. |
| `GET /api/v1/signals` | Signal Desk catalogue, the 100 newest durable events, rules, the first 100 incidents with open incidents first, `incidents_has_more`, the incident window in seconds and `settings` (quiet hours, critical fallback and digest hour). Each event has a stable ID, canonical severity, optional feed ID and optional reason. Update success and failure are recorded after each completed update. |
| `GET /api/v1/signals/settings`, `PUT /api/v1/signals/settings` | Read or update `quiet_hours_enabled`, `quiet_start_minute`, `quiet_end_minute`, `critical_fallback` and `digest_hour` (UTC). PUT accepts a partial object. Equal quiet start and end, out-of-range minutes or digest hours and unknown fields get `422`. Defaults: quiet hours off, 1320 to 420 minutes, critical fallback true, digest hour 8. |
| `GET /api/v1/signals/incidents` | The next 100 incidents, with `incidents` and `has_more`. Use the prior page's last `id` as `before_id` and whether it is closed as `before_closed` (`0` or `1`). Open incidents appear before closed history. |
| `POST /api/v1/signals/rules` | Create a rule with `name`, `types` (from the fixed catalogue), optional `feed_id`, `min_severity` (`info`, `warning`, or `critical`), `enabled`, optional `policy` (`immediate`, `aggregate`, `daily_digest` or `suppress`, default immediate), `group_window_seconds`, `cooldown_seconds` and `reason`. Conflicts with an enabled rule return `409` naming the conflict and store nothing. Expressions, invalid values and unknown fields get `422`. |
| `PUT /api/v1/signals/rules/{id}` | Replace a rule with the same fixed fields. A rule does not conflict with itself. Changes affect only later events; each event retains its original matched rule snapshots. |
| `DELETE /api/v1/signals/rules/{id}` | Remove a rule from future matching. Past match snapshots remain. |
| `PUT /api/v1/signals/incidents/settings` | Set `incident_window_seconds` from 1 to 604800. The default is 3600. |
| `POST /api/v1/signals/incidents/{id}/close` | Close an incident with `{"confirmed":true}`. A missing confirmation gets `422`; an unknown incident gets `404`. |
| `GET /api/v1/webhooks` | Configured destination references, the management-owned attempt limit and the 100 newest deliveries. Aggregate and digest deliveries also report `batch_id`, `delivery_policy` and `event_count`. Resolved URLs and response bodies are never returned. |
| `POST /api/v1/webhooks`, `PUT /api/v1/webhooks/{id}` | Create or replace a destination with `name`, `url_ref` (`env:` or `file:` only), and `enabled`. Literal URLs and unknown fields get `422`. |
| `DELETE /api/v1/webhooks/{id}` | Remove a destination and stop its queued deliveries. |
| `PUT /api/v1/webhooks/settings` | Set `max_attempts` from 1 to 32; the default is 8. |
| `GET /api/v1/webhooks/attempts/{id}` | Attempt times, HTTP statuses and safe error codes for one delivery. The retention period is 90 days. |
| `GET /api/v1/retirement` | Each feed's lifecycle (`paused_at`, `archived_at`, `unpublished_at`, `saved_opml`, `retired_at`, `deleting_at`), the sealed retire or restore plan kept for existing clients, and an `actions` list of every available sealed action plan (`action`, `label`, `effects`, `token`). Retired feeds keep their public RSS and media unless unpublished. |
| `POST /api/v1/feeds/{id}/{action}` | `action` is `pause`, `resume`, `archive`, `unpublish`, `republish`, `retire` or `restore`. Apply that action's current plan with `{"token":"...","confirmed":true}`. Restore lands paused and unpublished. A stale plan or unavailable action returns `409`; missing confirmation returns `422`. A saved state whose runtime schedule did not apply returns `202` with `runtime_warning` and needs a restart. If the store commit and fresh read both fail to establish the outcome, `503` reports the uncertainty; the feed stays blocked until restart reconciliation. |
| `GET /api/v1/feeds/{id}/deletion-plan` | Administrators only. The sealed deletion plan of a retired feed: `feed`, `backup` (`null` when one will be created first), `files`, `bytes`, `episodes`, `records` (`counts` by kind and `signal_rules`), `findings`, `blockers` (`kind`, `message`, `name`, `episode_id`, `title`), `effects`, `token` and `confirm`. `404` for an unknown feed, `409` for an active feed, `422` without a Recovery Vault. |
| `POST /api/v1/feeds/{id}/delete` | Administrators only. Delete with `{"token":"...","confirm":"<feed ID>"}`. Returns `feed_id`, `backup_id`, `files`, `bytes`, `episodes` and, when the schedule did not reload, `runtime_warning`. A missing or wrong token or typed ID returns `422`; a changed plan, an active feed, active jobs, protected/shared/staged/unknown objects or another Recovery Vault operation returns `409` with the blockers in the message. A failed backup or a deletion that stopped partway returns `500`; confirm the plan again to finish. |
| `GET /api/v1/engine` | The Engine Room: `self_update`, `custom_binary`, `keep`, `running` (a version or `system`), `versions` (kept versions newest first, then `system`, each with `active`, `pinned` and `available`), the 50 newest `history` events, and the `token` a change must send. |
| `POST /api/v1/engine/versions/{version}/rollback` | Run this kept version, or `system`. Returns the Engine Room. `404` for a version not kept; `409` when its binary is missing, another version is pinned, or `downloader.custom_binary` is set. Rollback, pin and unpin need `{"confirmed": true, "token": ...}`: `422` without them, `409` for a stale token. |
| `POST /api/v1/engine/versions/{version}/pin` | Run this version and hold it: never pruned, never replaced by self-update. Same answers as rollback. |
| `DELETE /api/v1/engine/pin` | Release the pin; the same version keeps running. |
| `GET /api/v1/feeds/{id}/archive/cleanup-preview` | The cleanup's dry-run plan: `candidates` with object checksums, `bytes`, `findings`, `finding_counts`, `token`, and `confirm` (the feed ID). Changes nothing. |
| `POST /api/v1/feeds/{id}/archive/cleanup` | Delete the plan's files with `{"token": ..., "confirm": "<feed ID>"}`. Returns `deleted` and `bytes`. `422` without the token or the exact feed ID, `409` when the plan or findings changed. |
| `GET /api/v1/publications?kind=rss&feed_id={id}` | Retained RSS revision metadata, newest first, and the `token` a rebuild must send. Use `kind=opml` without `feed_id` for global OPML. |
| `GET /api/v1/publications/{revision}` | One retained snapshot including its exact XML, SHA-256 and storage outcome. |
| `GET /api/v1/publications/compare?before={revision}&after={revision}` | Compare any two revisions of the same feed and kind; returns both snapshots and the changed region. |
| `POST /api/v1/feeds/{id}/publications/rebuild` | Rebuild only this feed's RSS with `{"confirmed": true, "token": ...}`; `409` when a revision was published since the token was read. Creates a new revision and returns after storage confirms publication. |
| `POST /api/v1/publications/probe` | Probe `{"url":"https://allowed.example/feed.xml"}` under the outbound deployment policy. A blocked destination returns typed `422`; an unreachable permitted destination returns `503`. |
| `PUT /api/v1/feeds/{id}/ledger/{episode}` | Apply `action` (`protect`, `unprotect`, `unpublish`, or `undo_unpublish`) with the current `revision` and `confirmed: true`. A stale revision gets `409`. The response includes the saved policy, `published` and an optional publication warning. Undo requires downloaded media to be available. |
| `GET /api/v1/metadata-review` | Pending fields across feeds, each with feed and episode IDs, field, source and RSS values, and revision. |
| `GET /api/v1/history/settings` | Current execution and decision history retention period, as `retention_days` (default 90). |
| `PUT /api/v1/history/settings` | Change retention with `{"retention_days": N}`; N must be 1 to 3650. The next daily retention run applies it. |
| `GET /api/v1/metadata-review/feeds/{id}` | Whether review is enabled for the feed, and its field decisions (`pending`, `approved`, or `rejected`). |
| `PUT /api/v1/metadata-review/feeds/{id}` | Enable or disable review with `{"enabled": true|false}`. New RSS suggestions are collected on the next update. |
| `PUT /api/v1/metadata-review/feeds/{id}/episodes/{episode}/{field}` | Decide one field with `{"status": "approved"|"rejected"|"pending", "revision": N}`. A stale revision gets `409` with the current revision. The response reports whether RSS and OPML were republished; a publication failure leaves the decision saved and returns a warning. |
| `GET /api/v1/feeds/{id}/artwork` | The feed's artwork: the configured `cover_art`, else the image the source reported at the last update. The admin server fetches it (JPEG, PNG, GIF or WebP, at most 5 MB, read from the bytes, never SVG) and keeps a copy in memory for a day, because the interface loads images only from its own origin. It never connects to link-local, multicast or unspecified addresses. `404` when the feed has no artwork, `503` when the source could not be fetched (asked again after 10 minutes). |
| `GET /api/schema` | JSON Schema of the configuration, generated from Podsync's configuration types. Secret values are marked `x-secret`. |
| `GET /api/config` | The configuration as a document (the file's deployment settings and secrets, with feeds and global settings from the management database), with secrets masked, its `version`, environment overrides, sections waiting for a restart, and `tiers`: the owner of each path (`management`, `secret` or `deployment`; the longest listed prefix wins). |
| `POST /api/config/validate` | Validate `{"document": ...}` without writing; returns errors, restart-only sections and a masked preview. Secret values are never included in `preview` or errors. |
| `PUT /api/config` | Save `{"document": ..., "version": ...}`. Management settings go to the management database and secrets to the file. `409` if the configuration changed since `version`, `422` if invalid or if a deployment setting changed; validation previews and errors are masked like validate. |
| `GET /api/config/backups` | Saved versions, newest first. |
| `POST /api/config/backups/{name}/restore` | Refused with `422`; copy a backup over the file by hand instead. |
| `POST /api/password-hash` | Hash `{"password": ...}` (12+ characters) for `admin.password_hash`. |
| `POST /api/feeds/{id}/update` | Queue an immediate update. `202` with `{"queued": true, "operation_id": ...}`. The update is accepted, not finished: follow it at `/api/v1/operations/{id}`. `queued` is `false` when an update of the feed is already queued or running, and `operation_id` then follows that update, a scheduled one included. |
| `GET /api/v1/operations` | Operations started by a `202` response or by the schedule, newest first: `{"operations": [...]}`. Administrators see every operation. Listeners see only their own, and never one the schedule started. |
| `GET /api/v1/operations/{id}` | One operation: `id`, `kind` (`feed-update` or `signature-job`), `label`, `feed_id` (the feed it works on, when it works on one), `owner` (the user who started it, or `(system)` for a scheduled update), `state` (`queued`, `running`, `succeeded`, `failed` or `cancelled`), `progress` (0 to 1, or `null` when unknown), `error` when it failed, and `created_at` and `updated_at`. `404` for an unknown operation, and for one the caller may not see. Operations are kept in memory: a restart forgets them. Finished ones are kept for an hour, at most 200. |
| `GET /api/audiobookshelf/directories` | Folders under the running `podcast_root`. |
| `GET /api/feeds/{id}/signatures` | Signature files for a feed. |
| `POST /api/feeds/{id}/signatures` | Upload a signature file (multipart field `file`, optional `replace=true`). `409` if the name exists. |
| `GET /api/feeds/{id}/episodes` | A feed's episodes, newest first, with status and whether they are downloaded. |
| `GET /api/v1/feeds/{id}/episodes/{episode}` | One episode, for Episode details: the list's fields, `description` (the summary when there is none), `link` (the source's page), `media_available` (the media route can serve the file), `newer` and `older` (`id` and `title` of the next episode each way, newest first), and `diagnostics` for administrators: the media `file` name, `last_error` and `reason` (URLs in them lose their query, which can hold an API key), `last_error_at`, `retry_count`, `failure_category`, `decision_source`, `details`, `processed_at`, `metadata_source` and the `audiobookshelf` link. `404` names whether the feed or the episode is missing. |
| `GET /api/v1/profiles` | Audio profiles by name: `id`, `name`, `revision`, `updated_at` and `settings`, which maps each Processing setting's path (such as `silence.min_seconds` or `signature_rules`) to its value. |
| `POST /api/v1/profiles` | Create a profile: `{"name": ..., "settings": {...}}`. `201` with the profile. `422` for an unknown setting, a value a feed would not accept, or a name another profile has (names ignore case). |
| `PUT /api/v1/profiles/{profile}` | Replace a profile's name and settings: `{"name", "settings", "revision"}`. `409` when `revision` is not the current one. Feeds that copied the profile are not changed. |
| `DELETE /api/v1/profiles/{profile}` | Delete a profile. `204`. Feeds that copied it keep their settings and lose only the record of where they came from. |
| `GET /api/v1/feeds/{id}/profile` | Which profile the feed last copied: `{"profile": {"profile_id", "profile_name", "copied_revision", "profile_revision", "copied_at"}}`, or `{"profile": null}`. |
| `GET /api/v1/feeds/{id}/profile-preview?profile_id=` | What copying the profile into the feed would change: `changes` lists each differing setting as `{"field", "current", "profile"}` (`null` is unset), with a `token`. Nothing is written. `404` for an unknown feed or profile. |
| `POST /api/v1/feeds/{id}/profile` | Copy a profile into the feed: `{"profile_id", "preview_token"}`. `409` when the profile or the feed's Processing settings changed since the preview, or the configuration changed during the save. `422` when the feed refuses the values, with each problem under `fields`. Saved like any configuration save, and the feed then records the profile it copied. |
| `GET /api/feeds/{id}/reprocess-preview` | The plan for reprocessing a feed (every downloaded episode) or one episode (`?episode_id=`): the episodes to be replaced, a `token`, and a warning that exact cuts are known only after re-downloading. Nothing is written. `404` for an unknown feed or episode, `422` when the episode is not downloaded. |
| `GET /api/v1/feeds/{id}/episodes/{episode}/trace` | Administrator-only Decision Trace, oldest first, with `entries` and `truncated`. Up to 200 recent entries. Includes runs, decisions, reviews, finished jobs, and redacted download and hook `evidence` with `execution_id`; hook failures appear as `hook_failed` decisions with `failure_category: "hook"`. |
| `GET /api/v1/feeds/{id}/episodes/{episode}/recovery-preview` | Current and expected recovered state, affected files and a `token` for one failed or cleaned episode. Writes nothing; `404` for a missing episode and `422` when recovery is unavailable. Start it through the signature job endpoint with `kind: "recover"`, `episode_id` and this `preview_token`. A stale token returns `409`. |
| `POST /api/feeds/{id}/signature-jobs` | Start a signature job: `{"kind": "check"\|"scan"\|"apply"\|"reprocess"\|"reprocess_feed"\|"recover", "episode_id": ..., "preview_token": ..., "rule": {...}}`. `reprocess` and `reprocess_feed` also need the `preview_token` from the reprocess preview; `apply` and `recover` need theirs too. `reprocess_feed` takes no `episode_id`. The token is refused with `409` when the feed settings or the selected episodes changed since the preview, so review it again. `202` with the job and the `operation_id` that follows it; `422` for an invalid request, `429` when too many jobs are queued. |
| `GET /api/feeds/{id}/signature-jobs` | Recent signature jobs for a feed, newest first. |
| `GET /api/signature-jobs/{job}` | One job with its state, progress and per-episode results (matches in seconds). |
| `POST /api/signature-jobs/{job}/cancel` | Cancel a queued or running job. |
| `GET /api/v1/session/methods` | Which sign-in methods are on: `{"password": true, "oidc": ...}`. Needs no sign-in. |
| `GET /api/v1/session` | The browser's session: `user`, `role`, `method` (`password` or `oidc`), `started_at`, `expires_at` (12 hours after sign-in) and `idle_timeout_seconds`. `401` without a session, including for Basic and proxy sign-in. |
| `POST /api/v1/session/password` | Change your own password: `{"current_password", "new_password"}`. Only for a session started with a local account's password; the account is always the session's. `204`, with a new session cookie: every session of the account ends, this one included, and the browser that asked gets a fresh one. `403` for a wrong current password, which counts against the same sign-in limits (5 wrong passwords lock the account for 15 minutes, for sign-in too); `429` while locked; `422` with field errors (`new_password` shorter than 12 characters); `409` for an identity provider, Basic or proxy sign-in, whose password is managed elsewhere. |
| `GET /api/v1/users` | Local accounts with role, whether disabled, and which is the recovery administrator. Never includes password hashes. |
| `POST /api/v1/users` | Add `{"username", "password", "role": "administrator"\|"listener"}`. `201`; `422` with field errors; `409` if the name exists. |
| `POST /api/v1/users/{name}/disable` | Disable an account and end its sessions. `422` for the recovery administrator. |
| `POST /api/v1/users/{name}/enable` | Enable an account. |
| `POST /api/v1/users/{name}/password` | Set `{"password": ...}` and end the account's sessions. `204`. |
| `GET /api/v1/access` | The group mapping from `[access]`, read-only, and whether OIDC is on. |

Validation errors are returned as `{"path": [...], "message": ...}`, where `path` names the option (list indexes as strings) and is omitted for problems that are not about one option.

Masked secrets are sent as `__podsync_secret_unchanged__`; sending that value back keeps the current secret.

State-changing requests must include an `X-Podsync-Admin` header and come from the same origin.
