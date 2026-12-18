CREATE TABLE finished_signature_jobs (
    id TEXT PRIMARY KEY,
    feed_id TEXT NOT NULL,
    finished_at INTEGER NOT NULL,
    payload TEXT NOT NULL
);
CREATE INDEX finished_signature_jobs_feed_time ON finished_signature_jobs (feed_id, finished_at DESC);
