-- Personal SSH keys of users (clients.db 006_ssh_keys). Only api processes use them: the device role gets no function
-- that reads them.

-- secret is encrypted with the organization's vault key; everything else is readable without it. A key belongs to a
-- membership: leaving the organization, deleting the user and deleting the organization delete it.
CREATE TABLE user_ssh_keys (
    tenant_id      text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id             bigserial   NOT NULL,
    username       text        NOT NULL,
    name           text        NOT NULL,
    login          text        NOT NULL DEFAULT '',
    public_key     text        NOT NULL,
    fingerprint    text        NOT NULL,
    has_passphrase boolean     NOT NULL DEFAULT false,
    is_default     boolean     NOT NULL DEFAULT false,
    secret         text        NOT NULL CHECK (secret <> ''),
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL,
    last_used_at   timestamptz NULL,
    PRIMARY KEY (tenant_id, id),
    CONSTRAINT user_ssh_keys_fingerprint UNIQUE (tenant_id, username, fingerprint),
    FOREIGN KEY (tenant_id, username) REFERENCES users (tenant_id, username) ON DELETE CASCADE ON UPDATE CASCADE
);
-- at most one default per user
CREATE UNIQUE INDEX user_ssh_keys_default ON user_ssh_keys (tenant_id, username) WHERE is_default;
SELECT rport_enable_rls('user_ssh_keys');

-- The username a user last chose to sign in with, per device and target.
CREATE TABLE user_ssh_logins (
    tenant_id text    NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    username  text    NOT NULL,
    client_id text    NOT NULL,
    host      text    NOT NULL,
    port      integer NOT NULL,
    login     text    NOT NULL,
    PRIMARY KEY (tenant_id, username, client_id, host, port),
    FOREIGN KEY (tenant_id, username) REFERENCES users (tenant_id, username) ON DELETE CASCADE ON UPDATE CASCADE,
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX user_ssh_logins_client ON user_ssh_logins (tenant_id, client_id);
SELECT rport_enable_rls('user_ssh_logins');

-- Whose the current password of the login is, with a digest of its stored hash (sshkeys.passwordOf). Unless its owner
-- is known to have chosen it, they can't store an SSH key without a passphrase in any organization.
ALTER TABLE accounts ADD COLUMN foreign_password text NOT NULL DEFAULT '';

-- rport_set_foreign_password sets it for a member of the transaction's tenant (see rport_set_account). Returns false
-- when the login isn't a member there.
CREATE FUNCTION rport_set_foreign_password(p_username text, p_mark text) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
    PERFORM rport_app_caller();
    IF NOT EXISTS (SELECT 1 FROM users WHERE username = p_username
                   AND tenant_id = current_setting('rport.tenant_id', true)) THEN
        RETURN false;
    END IF;
    UPDATE accounts SET foreign_password = p_mark WHERE username = p_username;
    RETURN FOUND;
END
$$;
REVOKE EXECUTE ON FUNCTION rport_set_foreign_password(text, text) FROM PUBLIC;
