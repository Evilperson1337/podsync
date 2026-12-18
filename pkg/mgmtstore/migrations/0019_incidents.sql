CREATE TABLE incident_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    window_seconds INTEGER NOT NULL CHECK (window_seconds BETWEEN 1 AND 604800)
);
INSERT INTO incident_settings (id, window_seconds) VALUES (1, 3600);

CREATE TABLE signal_incidents (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    feed_id TEXT NOT NULL DEFAULT '',
    type TEXT NOT NULL,
    severity TEXT NOT NULL,
    opened_at TEXT NOT NULL,
    last_at TEXT NOT NULL,
    event_count INTEGER NOT NULL CHECK (event_count > 0),
    alerted_event_id TEXT NOT NULL DEFAULT '',
    closed_at TEXT NOT NULL DEFAULT '',
    close_reason TEXT NOT NULL DEFAULT '' CHECK (close_reason IN ('', 'success', 'manual'))
);
CREATE INDEX signal_incidents_group ON signal_incidents (feed_id, type, id DESC);

CREATE TABLE signal_incident_events (
    incident_id INTEGER NOT NULL REFERENCES signal_incidents (id),
    event_id TEXT NOT NULL UNIQUE REFERENCES signal_events (id),
    PRIMARY KEY (incident_id, event_id)
);
