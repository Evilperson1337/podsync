-- Set when a retired feed's permanent deletion starts. The feed stays retired, and cannot be restored,
-- until the deletion finishes and removes the row.
ALTER TABLE feeds ADD COLUMN deleting_at TEXT NOT NULL DEFAULT '';
