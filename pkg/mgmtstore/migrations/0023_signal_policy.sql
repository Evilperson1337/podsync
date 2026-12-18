ALTER TABLE signal_events ADD COLUMN reason TEXT NOT NULL DEFAULT '';

ALTER TABLE signal_rules ADD COLUMN policy TEXT NOT NULL DEFAULT 'immediate';
ALTER TABLE signal_rules ADD COLUMN group_window_seconds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE signal_rules ADD COLUMN cooldown_seconds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE signal_rules ADD COLUMN reason TEXT NOT NULL DEFAULT '';

ALTER TABLE signal_event_targets ADD COLUMN deliver_at TEXT NOT NULL DEFAULT '';
ALTER TABLE signal_deliveries ADD COLUMN batch_id INTEGER NOT NULL DEFAULT 0;

CREATE TABLE signal_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    quiet_hours_enabled INTEGER NOT NULL CHECK (quiet_hours_enabled IN (0, 1)),
    quiet_start_minute INTEGER NOT NULL CHECK (quiet_start_minute BETWEEN 0 AND 1439),
    quiet_end_minute INTEGER NOT NULL CHECK (quiet_end_minute BETWEEN 0 AND 1439),
    critical_fallback INTEGER NOT NULL CHECK (critical_fallback IN (0, 1)),
    digest_hour INTEGER NOT NULL CHECK (digest_hour BETWEEN 0 AND 23)
);
INSERT INTO signal_settings (id, quiet_hours_enabled, quiet_start_minute, quiet_end_minute, critical_fallback, digest_hour)
VALUES (1, 0, 1320, 420, 1, 8);

CREATE TABLE signal_cooldowns (
    rule_id INTEGER NOT NULL,
    feed_id TEXT NOT NULL DEFAULT '',
    type TEXT NOT NULL,
    last_notified_at TEXT NOT NULL,
    PRIMARY KEY (rule_id, feed_id, type)
);

CREATE TABLE signal_batches (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    rule_id INTEGER NOT NULL,
    feed_id TEXT NOT NULL DEFAULT '',
    policy TEXT NOT NULL CHECK (policy IN ('aggregate', 'daily_digest')),
    event_type TEXT NOT NULL,
    severity TEXT NOT NULL,
    opened_at TEXT NOT NULL,
    due_at TEXT NOT NULL,
    cooldown_seconds INTEGER NOT NULL DEFAULT 0,
    flushed_at TEXT NOT NULL DEFAULT '',
    delivery_event_id TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX signal_batches_open ON signal_batches (rule_id, feed_id, policy) WHERE flushed_at = '';
CREATE INDEX signal_batches_due ON signal_batches (flushed_at, due_at);

CREATE TABLE signal_batch_events (
    batch_id INTEGER NOT NULL REFERENCES signal_batches (id) ON DELETE CASCADE,
    event_id TEXT NOT NULL UNIQUE REFERENCES signal_events (id) ON DELETE CASCADE,
    PRIMARY KEY (batch_id, event_id)
);

CREATE TABLE signal_batch_targets (
    batch_id INTEGER NOT NULL REFERENCES signal_batches (id) ON DELETE CASCADE,
    destination_id INTEGER NOT NULL,
    url_ref TEXT NOT NULL,
    PRIMARY KEY (batch_id, destination_id)
);
