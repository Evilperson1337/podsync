ALTER TABLE metadata_overrides ADD COLUMN origin TEXT NOT NULL DEFAULT 'manual' CHECK (origin IN ('manual', 'review'));

CREATE TABLE metadata_review_feeds (
    feed_id TEXT PRIMARY KEY REFERENCES feeds (id) ON DELETE CASCADE,
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1))
);

CREATE TABLE metadata_reviews (
    feed_id TEXT NOT NULL REFERENCES feeds (id) ON DELETE CASCADE,
    episode_id TEXT NOT NULL,
    field TEXT NOT NULL CHECK (field IN ('title', 'description', 'artwork', 'author')),
    source_value TEXT NOT NULL,
    candidate_value TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    revision INTEGER NOT NULL DEFAULT 1,
    proposed_at TEXT NOT NULL,
    decided_at TEXT,
    decided_by TEXT,
    PRIMARY KEY (feed_id, episode_id, field)
);

CREATE INDEX metadata_reviews_pending ON metadata_reviews (status, feed_id, episode_id);
