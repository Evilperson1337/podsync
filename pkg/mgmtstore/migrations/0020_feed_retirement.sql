-- Retired feeds retain their configuration and published files. Runtime scheduling filters them.
ALTER TABLE feeds ADD COLUMN retired_at TEXT NOT NULL DEFAULT '';
