CREATE TABLE signal_events (
    id TEXT PRIMARY KEY,
    type TEXT NOT NULL,
    severity TEXT NOT NULL,
    feed_id TEXT NOT NULL DEFAULT '',
    occurred_at TEXT NOT NULL
);
CREATE INDEX signal_events_recent ON signal_events (occurred_at DESC);

CREATE TABLE signal_rules (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    types TEXT NOT NULL,
    feed_id TEXT NOT NULL DEFAULT '',
    min_severity TEXT NOT NULL,
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1))
);

-- Match decisions are frozen at emission time, so later rule edits do not change old events.
CREATE TABLE signal_matches (
    event_id TEXT NOT NULL REFERENCES signal_events (id) ON DELETE CASCADE,
    rule_id INTEGER NOT NULL,
    rule_snapshot TEXT NOT NULL,
    PRIMARY KEY (event_id, rule_id)
);
