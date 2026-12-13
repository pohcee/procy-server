-- CLI sign-in ("procy login", device authorization; standalone servers keep the same in api_sessions 005): a pending
-- sign-in the CLI polls with its device code until a session of the web UI approves (or denies) its user code. Both
-- codes are stored as SHA-256 only. Like oidc_logins (migration 1700) a pending sign-in has no tenant: not tenant
-- data, no row-level security; any node serves any step. The approval sets tenant_id (the organization of the
-- approving session), approved_by and auth_method; the session is issued once (used).
CREATE TABLE cli_logins (
    device_code_hash text        PRIMARY KEY,
    user_code_hash   text        NOT NULL UNIQUE,
    client_name      text        NOT NULL DEFAULT '',
    ip               text        NOT NULL DEFAULT '',
    user_agent       text        NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL,
    expires_at       timestamptz NOT NULL,
    poll_interval    integer     NOT NULL CHECK (poll_interval > 0),
    last_poll_at     timestamptz NULL,
    approved_by      text        NOT NULL DEFAULT '',
    tenant_id        text        NULL REFERENCES tenants (id) ON DELETE CASCADE,
    auth_method      text        NOT NULL DEFAULT '',
    denied           boolean     NOT NULL DEFAULT false,
    used             boolean     NOT NULL DEFAULT false,
    CHECK (approved_by = '' OR tenant_id IS NOT NULL),
    CHECK (NOT (denied AND approved_by <> ''))
);
CREATE INDEX cli_logins_expires ON cli_logins (expires_at);
