-- The Engine Room: downloader binaries kept on disk, which one runs, and what changed.
-- An active of NULL means the deployment's own binary (custom_binary, or yt-dlp on PATH). The
-- foreign key keeps the active version from being pruned, and pinned needs an active version
-- or the deployment binary, so a pin always names what runs.
CREATE TABLE engine_versions (
    id TEXT PRIMARY KEY,
    sha256 TEXT NOT NULL,
    installed_at INTEGER NOT NULL
);

CREATE TABLE engine_state (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    active TEXT REFERENCES engine_versions (id),
    pinned INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1))
);
INSERT INTO engine_state (id, active, pinned) VALUES (1, NULL, 0);

CREATE TABLE engine_history (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    action TEXT NOT NULL CHECK (action IN ('installed', 'pruned', 'rolled_back', 'pinned', 'unpinned')),
    version TEXT NOT NULL,
    previous TEXT NOT NULL DEFAULT '',
    detail TEXT NOT NULL DEFAULT '',
    actor TEXT NOT NULL DEFAULT '',
    recorded_at INTEGER NOT NULL
);
CREATE INDEX engine_history_time ON engine_history (recorded_at DESC);
