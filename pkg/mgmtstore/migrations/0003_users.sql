-- Local accounts. Users who sign in through OIDC get their role from group mapping each time and
-- need no row here. The recovery administrator is the local account that works when the identity
-- provider is down.
CREATE TABLE users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    username      TEXT    NOT NULL UNIQUE,
    password_hash TEXT    NOT NULL,
    role          TEXT    NOT NULL CHECK (role IN ('administrator', 'listener')),
    recovery      INTEGER NOT NULL DEFAULT 0 CHECK (recovery IN (0, 1)),
    disabled      INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),
    created_at    TEXT    NOT NULL,
    updated_at    TEXT    NOT NULL
);

-- At most one recovery administrator, and it is always an administrator.
CREATE UNIQUE INDEX users_one_recovery ON users (recovery) WHERE recovery = 1;
CREATE TRIGGER users_recovery_is_administrator
BEFORE INSERT ON users
WHEN NEW.recovery = 1 AND NEW.role <> 'administrator'
BEGIN
    SELECT RAISE(ABORT, 'the recovery account must be an administrator');
END;
