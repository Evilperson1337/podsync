CREATE TABLE episode_policies (
    feed_id TEXT NOT NULL REFERENCES feeds (id) ON DELETE CASCADE,
    episode_id TEXT NOT NULL,
    protected INTEGER NOT NULL DEFAULT 0 CHECK (protected IN (0, 1)),
    unpublished INTEGER NOT NULL DEFAULT 0 CHECK (unpublished IN (0, 1)),
    revision INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (feed_id, episode_id)
);
