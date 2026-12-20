-- Historical evidence for failed and successful downloads and hook runs, keyed by execution ID.
-- Payload is redacted JSON: downloader dependency/version, actual arguments, effective feed
-- settings snapshot, or hook index/name/mode/timeout/outcome/error. Retention follows history.
CREATE TABLE execution_evidence (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    execution_id TEXT NOT NULL,
    feed_id TEXT NOT NULL,
    episode_id TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL CHECK (kind IN ('download', 'hook')),
    outcome TEXT NOT NULL CHECK (outcome IN ('succeeded', 'failed')),
    payload TEXT NOT NULL,
    recorded_at INTEGER NOT NULL
);
CREATE INDEX execution_evidence_episode_time ON execution_evidence (feed_id, episode_id, recorded_at DESC);
CREATE INDEX execution_evidence_execution ON execution_evidence (execution_id, id);

-- Hook failures are recorded as decisions with their category; other decisions leave it empty.
ALTER TABLE episode_decision_history ADD COLUMN failure_category TEXT NOT NULL DEFAULT '';
