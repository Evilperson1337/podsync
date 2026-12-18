CREATE TABLE webhook_destinations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    url_ref TEXT NOT NULL,
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1))
);

CREATE TABLE webhook_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    max_attempts INTEGER NOT NULL CHECK (max_attempts BETWEEN 1 AND 32)
);
INSERT INTO webhook_settings (id, max_attempts) VALUES (1, 8);

-- Destination references are frozen when the event is written. They contain only env/file refs.
CREATE TABLE signal_event_targets (
    event_id TEXT NOT NULL REFERENCES signal_events (id) ON DELETE CASCADE,
    destination_id INTEGER NOT NULL,
    url_ref TEXT NOT NULL,
    PRIMARY KEY (event_id, destination_id)
);

CREATE TABLE signal_deliveries (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id TEXT NOT NULL REFERENCES signal_events (id) ON DELETE CASCADE,
    destination_id INTEGER NOT NULL,
    url_ref TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'delivered', 'exhausted')),
    attempts INTEGER NOT NULL DEFAULT 0,
    next_at TEXT NOT NULL,
    last_error_code TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (event_id, destination_id)
);
CREATE INDEX signal_deliveries_due ON signal_deliveries (status, next_at);

CREATE TABLE signal_delivery_attempts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    delivery_id INTEGER NOT NULL REFERENCES signal_deliveries (id) ON DELETE CASCADE,
    number INTEGER NOT NULL,
    started_at TEXT NOT NULL,
    finished_at TEXT NOT NULL DEFAULT '',
    http_status INTEGER NOT NULL DEFAULT 0,
    error_code TEXT NOT NULL DEFAULT '',
    UNIQUE (delivery_id, number)
);
CREATE INDEX signal_delivery_attempts_age ON signal_delivery_attempts (started_at);
