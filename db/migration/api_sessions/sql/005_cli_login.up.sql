-- CLI sign-in ("procy login", device authorization; Postgres keeps the same in migration 1950): a pending sign-in
-- the CLI polls with its device code until a session of the web UI approves (or denies) its user code. Both codes are
-- stored as SHA-256 only. tenant_id, approved_by and auth_method are set by the approval.
CREATE TABLE cli_logins (
    device_code_hash TEXT PRIMARY KEY,
    user_code_hash   TEXT NOT NULL UNIQUE,
    client_name      TEXT NOT NULL DEFAULT '',
    ip               TEXT NOT NULL DEFAULT '',
    user_agent       TEXT NOT NULL DEFAULT '',
    created_at       DATETIME NOT NULL,
    expires_at       DATETIME NOT NULL,
    poll_interval    INTEGER NOT NULL,
    last_poll_at     DATETIME,
    approved_by      TEXT NOT NULL DEFAULT '',
    tenant_id        TEXT NOT NULL DEFAULT '',
    auth_method      TEXT NOT NULL DEFAULT '',
    denied           BOOLEAN NOT NULL DEFAULT false,
    used             BOOLEAN NOT NULL DEFAULT false
) WITHOUT ROWID;
CREATE INDEX cli_logins_expires ON cli_logins (expires_at);
