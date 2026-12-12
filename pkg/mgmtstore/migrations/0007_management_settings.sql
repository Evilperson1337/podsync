-- The global management settings (cleanup, downloader.self_update, downloader.timeout), as one TOML
-- document with only the keys that are set. There is one row, written by the first import.
CREATE TABLE management_settings (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    settings   TEXT    NOT NULL, -- current, canonical keys only
    imported   TEXT    NOT NULL, -- what the configuration file said at the last import
    revision   INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT    NOT NULL
);
