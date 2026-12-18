CREATE TABLE metadata_overrides (
    feed_id TEXT NOT NULL REFERENCES feeds (id) ON DELETE CASCADE,
    episode_id TEXT NOT NULL DEFAULT '',
    field TEXT NOT NULL CHECK (field IN ('title', 'description', 'artwork', 'author', 'order')),
    value TEXT NOT NULL,
    source TEXT NOT NULL,
    set_at TEXT NOT NULL,
    PRIMARY KEY (feed_id, episode_id, field),
    CHECK (episode_id <> '' OR field <> 'order')
);

CREATE INDEX metadata_overrides_feed ON metadata_overrides (feed_id);
