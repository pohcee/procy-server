-- The session that approved a CLI sign-in, and when its user signed in (Unix milliseconds).
ALTER TABLE cli_logins ADD COLUMN approved_session INTEGER NOT NULL DEFAULT 0;
ALTER TABLE cli_logins ADD COLUMN approver_signed_in_at INTEGER NOT NULL DEFAULT 0;
