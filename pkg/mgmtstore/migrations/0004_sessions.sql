-- Signed-in sessions, shared by the admin and listener servers. Only a hash of each token is kept.
CREATE TABLE sessions (
    token_hash   TEXT PRIMARY KEY,
    username     TEXT NOT NULL,
    role         TEXT NOT NULL CHECK (role IN ('', 'administrator', 'listener')),
    audience     TEXT NOT NULL CHECK (audience IN ('admin', 'listener')),
    created_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL
);

CREATE INDEX sessions_username ON sessions (username);
