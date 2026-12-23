-- Several sign-in providers ([[oidc.providers]]; Postgres keeps the same in migration 2200). provider: the id of the
-- provider a pending sign-in, a sign-in code or a CLI approval went through ('' = the first provider, as written
-- by an earlier release). issuer_group: the group of a pinned identity (Google's issuer, "microsoft", or a generic provider's issuer; '' = the
-- issuer itself, as pinned by an earlier release); a login has at most one identity per group.
ALTER TABLE oidc_logins ADD COLUMN provider TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN provider TEXT NOT NULL DEFAULT '';
ALTER TABLE cli_logins ADD COLUMN auth_provider TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_identities ADD COLUMN issuer_group TEXT NOT NULL DEFAULT '';

-- Linking a provider from a signed-in session ("Connect Microsoft" in the profile): the pending sign-in names the
-- account and session that started it. A ticket's purpose: '' a sign-in code (POST /oidc/token), 'connect_start'
-- the one-time start of a connection, 'connect' a finished one waiting for that session to accept the identity
-- (id_*).
ALTER TABLE oidc_logins ADD COLUMN connect_user TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_logins ADD COLUMN connect_session INTEGER NOT NULL DEFAULT 0;
ALTER TABLE oidc_tickets ADD COLUMN purpose TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN session_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE oidc_tickets ADD COLUMN return_to TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_issuer TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_subject TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_email TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_group TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_tenant TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_account TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_name TEXT NOT NULL DEFAULT '';

-- oidc_confirmations: an address a provider didn't vouch for, confirmed by a code mailed to it before it links an
-- account. By the SHA-256 of the token the web UI holds; the code is kept as a hash with the token. Kept a day
-- after use for the rate limits (ip: an IPv6 address by its /64). account and display_name: the provider
-- account's sign-in name and name, shown on the code page and in the email.
CREATE TABLE oidc_confirmations (
    token_hash   TEXT PRIMARY KEY,
    code_hash    TEXT NOT NULL,
    binding_hash TEXT NOT NULL,
    provider     TEXT NOT NULL,
    issuer       TEXT NOT NULL,
    subject      TEXT NOT NULL,
    email        TEXT NOT NULL,
    issuer_group TEXT NOT NULL,
    idp_tenant   TEXT NOT NULL DEFAULT '',
    return_to    TEXT NOT NULL DEFAULT '',
    ip           TEXT NOT NULL DEFAULT '',
    account      TEXT NOT NULL DEFAULT '',
    display_name TEXT NOT NULL DEFAULT '',
    attempts     INTEGER NOT NULL DEFAULT 0,
    created_at   DATETIME NOT NULL,
    expires_at   DATETIME NOT NULL,
    used_at      DATETIME
) WITHOUT ROWID;
CREATE INDEX oidc_confirmations_created ON oidc_confirmations (created_at);
CREATE INDEX oidc_confirmations_email ON oidc_confirmations (email, created_at);
CREATE INDEX oidc_confirmations_identity ON oidc_confirmations (issuer, subject, created_at);
CREATE INDEX oidc_confirmations_ip ON oidc_confirmations (ip, created_at);
