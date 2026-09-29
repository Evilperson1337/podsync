# Rumble

Podsync turns Rumble channels into podcast feeds:

```toml
[feeds.example]
url = "https://rumble.com/c/Example"   # also /user/<name> and /c/<name>/livestreams
```

Rumble has no public API. Podsync reads the channel's listing pages and downloads each episode with
yt-dlp.

## Premium episodes

Rumble channels can mix public episodes with **Rumble Premium** ones. Premium episodes are listed
publicly, so Podsync always sees them. It only downloads them when a Rumble account entitled to
Premium is configured.

| Setup | Public episodes | Premium episodes |
|---|---|---|
| No session | downloaded | skipped (reason `entitlement_required`) |
| Session with Premium | downloaded | downloaded |
| Session without Premium, or expired | downloaded | skipped, and a warning is logged |

A skipped episode is not a failure. It does not affect `/health`, and it is checked again on every
update. If you add a session later, or Rumble makes an early-access episode public, it is picked up
automatically.

Episodes whose tier Rumble doesn't report, or reports as something Podsync doesn't recognize, are
also skipped (reason `access_level_unknown`), rather than risk downloading content the account may
not be entitled to.

## Setting up a session

1. Sign in to rumble.com in a browser.
2. Export the site's cookies as a **Netscape `cookies.txt`** file with a browser extension. Some
   extensions export JSON by default; choose the Netscape / cookies.txt format.
3. Store the file privately (`chmod 600`). It contains your login session: treat it like a
   password, and never commit it.
4. Point Podsync at it:

```toml
[providers.rumble]
cookies_file = "/run/secrets/rumble.cookies.txt"
```

The setting can also come from the environment:
`PODSYNC__PROVIDERS__RUMBLE__COOKIES_FILE=/run/secrets/rumble.cookies.txt`.

Podsync uses only the file's rumble.com cookies; cookies for other sites in the export are ignored.
Cookie values are never logged. Podsync only reads the file, so it can be mounted read-only:

```yaml
services:
  podsync:
    volumes:
      - ./secrets/rumble.cookies.txt:/run/secrets/rumble.cookies.txt:ro
```

## When the session expires

Rumble sessions last a few weeks. An expired session doesn't produce an error from Rumble; pages are
simply rendered as for a signed-out visitor. Podsync notices because Rumble stops reporting Premium
access, and logs:

```
rumble session is configured but Rumble reports no premium access: the session may have expired or the account has no Premium
```

Premium episodes are then skipped until you export a fresh `cookies.txt` over the old file. The file
is read on every update, so no restart is needed.

The admin dashboard shows the session's state, cookie expiry and last check; see
[Admin interface](admin.md#dashboard).

At startup and on configuration reload, Podsync also warns when the file contains only expired
rumble.com cookies, or is readable by other users.

## Troubleshooting

- **Every Rumble download fails with `HTTP Error 403: Forbidden`.** Rumble's Cloudflare protection
  rejects clients that claim to be a web browser without being one. Podsync identifies its yt-dlp
  downloads honestly (`PodsyncRumble/1.0`), which Rumble serves normally. If a feed's
  `youtube_dl_args` set `--user-agent` or a `User-Agent` header, Podsync keeps yours instead; remove
  it if you see 403s.
- **The configuration is rejected with "not a Netscape cookies.txt file".** The export is JSON or
  another format. Re-export in Netscape format.
- **Premium episodes stay skipped with a session configured.** Look for the "no premium access"
  warning. Re-export the cookies while signed in, and confirm the account has Rumble Premium.

For how discovery and entitlement checks work internally, see
[rumble-auth-investigation.md](rumble-auth-investigation.md).
