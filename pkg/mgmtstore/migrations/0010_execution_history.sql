CREATE TABLE history_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    retention_days INTEGER NOT NULL DEFAULT 90 CHECK (retention_days > 0)
);
INSERT INTO history_settings (id, retention_days) VALUES (1, 90);

CREATE TABLE execution_history (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    execution_id TEXT NOT NULL,
    feed_id TEXT NOT NULL,
    event TEXT NOT NULL CHECK (event IN ('started', 'succeeded', 'failed')),
    detail TEXT NOT NULL DEFAULT '',
    recorded_at INTEGER NOT NULL
);
CREATE INDEX execution_history_feed_time ON execution_history (feed_id, recorded_at DESC);
CREATE INDEX execution_history_execution ON execution_history (execution_id, id);

CREATE TABLE episode_decision_history (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    execution_id TEXT NOT NULL,
    feed_id TEXT NOT NULL,
    episode_id TEXT NOT NULL,
    reason_code TEXT NOT NULL,
    reason TEXT NOT NULL,
    source TEXT NOT NULL,
    recorded_at INTEGER NOT NULL
);
CREATE INDEX episode_decision_history_episode_time ON episode_decision_history (feed_id, episode_id, recorded_at DESC);
CREATE INDEX episode_decision_history_execution ON episode_decision_history (execution_id, id);
