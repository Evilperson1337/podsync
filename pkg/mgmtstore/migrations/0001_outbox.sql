-- Outbox for writes that span the management store and Badger. A management write and its events
-- commit together; startup reconciliation applies each pending event exactly once.
CREATE TABLE outbox (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    kind       TEXT    NOT NULL,
    payload    BLOB    NOT NULL,
    status     TEXT    NOT NULL CHECK (status IN ('pending', 'done')),
    attempts   INTEGER NOT NULL DEFAULT 0,
    last_error TEXT,
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL
);

CREATE INDEX outbox_pending ON outbox (status, id);
