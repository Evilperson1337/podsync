-- How each session's user signed in, so the Account page can say so and only a session started with
-- a local password can change that password. Sessions stored before this have no method ('').
ALTER TABLE sessions ADD COLUMN method TEXT NOT NULL DEFAULT '' CHECK (method IN ('', 'password', 'oidc'));
