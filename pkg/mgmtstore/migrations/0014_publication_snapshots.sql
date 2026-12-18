CREATE TABLE publication_snapshots (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    feed_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('rss', 'opml')),
    content TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    state TEXT NOT NULL DEFAULT 'staged' CHECK (state IN ('staged', 'published', 'failed')),
    created_at INTEGER NOT NULL
);
CREATE INDEX publication_snapshots_feed_time ON publication_snapshots (feed_id, kind, id DESC);
