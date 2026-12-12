-- Feeds imported from the configuration file. Settings are stored as TOML documents, so TOML types
-- (integer, float, string, array) survive exactly.
CREATE TABLE feeds (
    id         TEXT    PRIMARY KEY,
    settings   TEXT    NOT NULL, -- canonical keys only
    revision   INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT    NOT NULL
);

-- What the configuration file said when each feed was last imported, aliases included.
CREATE TABLE feed_import_records (
    feed_id     TEXT    PRIMARY KEY REFERENCES feeds (id) ON DELETE CASCADE,
    raw         TEXT    NOT NULL, -- the feed table as written
    present     TEXT    NOT NULL, -- JSON array of key paths present in the file
    revision    INTEGER NOT NULL, -- the feed revision this import produced
    imported_at TEXT    NOT NULL
);

-- One row per import or applied re-import.
CREATE TABLE import_runs (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    kind        TEXT    NOT NULL CHECK (kind IN ('import', 'reimport')),
    source      TEXT    NOT NULL,
    feed_count  INTEGER NOT NULL,
    imported_at TEXT    NOT NULL
);
