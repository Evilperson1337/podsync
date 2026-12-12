# Podsync

Podsync turns video and audio channels from YouTube, Vimeo, SoundCloud, Twitch, and Rumble into podcast feeds. This glossary covers how its configuration is owned and who may access it, and it grows as the management redesign settles.

## Configuration

**Deployment setting**:
A setting that describes where and how the service runs, such as the listen address, storage location, database location, or log destination. It is owned by the file or environment and is read-only in the admin UI.
_Avoid_: Server config, system config

**Management setting**:
A setting that describes what Podsync does with content, such as a feed's source, filters, format, or schedule. It is owned by the management store and is editable in the admin UI.
_Avoid_: Feed config, runtime config

**Secret reference**:
A pointer to a credential, given as an environment variable name or a file path. The value itself is never shown in the UI or stored in the management store.
_Avoid_: API key setting, token value

**Named root**:
A deployment-defined directory that a feed can use, referenced by name with a relative subdirectory. Feeds never choose an absolute path.
_Avoid_: Path, directory setting

**Import record**:
The preserved original keys and values from a TOML feed, kept so an unchanged feed can be exported as it was written.
_Avoid_: Raw config, source copy

## Storage

**Management store**:
The database that holds management state: configuration, users, sessions, audit records, and operations. Episode and media data is not part of it.
_Avoid_: Metadata database, config database

## Access

**Administrator role**:
A user who can change management settings and operate the service. Granted installation-wide.
_Avoid_: Admin user, superuser

**Listener role**:
A user who can sign in to the player and manage their own subscriptions, with no configuration access. Granted installation-wide.
_Avoid_: Subscriber, viewer

**Recovery administrator**:
The local administrator account created on first run from `admin.password_hash`. It is the only account that can sign in when the identity provider is down. It follows `admin.password_hash` at each start until its password is first changed in Podsync.
_Avoid_: Break-glass account, root
