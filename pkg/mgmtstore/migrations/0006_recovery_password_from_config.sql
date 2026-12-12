-- Whether the recovery administrator's password still comes from admin.password_hash. Each start
-- copies a changed admin.password_hash into the account while this is 1, so first-run setup's new
-- password reaches the sign-in page. The first password change in the store sets it to 0 for good.
-- A recovery account stored before this follows the configuration only if it was never updated, so a
-- password someone already changed is kept.
ALTER TABLE users ADD COLUMN password_from_config INTEGER NOT NULL DEFAULT 0 CHECK (password_from_config IN (0, 1));
UPDATE users SET password_from_config = 1 WHERE recovery = 1 AND updated_at = created_at;
