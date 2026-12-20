CREATE TABLE audio_profiles (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE COLLATE NOCASE CHECK (trim(name) <> ''),
    settings TEXT NOT NULL,
    revision INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT NOT NULL
);

-- Provenance only: which profile a feed's processing settings were last copied from. The settings
-- themselves live in the feed's own table, so editing or deleting a profile never changes a feed.
CREATE TABLE feed_profiles (
    feed_id TEXT PRIMARY KEY REFERENCES feeds (id) ON DELETE CASCADE,
    profile_id INTEGER NOT NULL REFERENCES audio_profiles (id) ON DELETE CASCADE,
    profile_revision INTEGER NOT NULL,
    copied_at TEXT NOT NULL
);
