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
    -- a key without a passphrase is good only as long as the mark of the account (below) has this id
    choice         text        NOT NULL DEFAULT '',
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

-- Who chose how the login signs in, with digests of its name, password hash and second factor (sshkeys.choice): after any
-- change of those that this doesn't know of, or that somebody else made, SSH keys without a passphrase are useless.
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

-- The session that approved a CLI sign-in, and when its user signed in (Unix milliseconds).
ALTER TABLE cli_logins ADD COLUMN approved_session bigint NOT NULL DEFAULT 0;
ALTER TABLE cli_logins ADD COLUMN approver_signed_in_at bigint NOT NULL DEFAULT 0;

-- rport_account_take_over (migration 1550) ends approved CLI sign-ins and sign-in codes too.
CREATE OR REPLACE FUNCTION rport_account_take_over(p_username text, p_password text, p_org text) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    t text;
BEGIN
    PERFORM rport_signup_check();
    PERFORM rport_operator_check(p_org);
    PERFORM 1 FROM accounts WHERE username = p_username AND email_verified_at IS NULL FOR UPDATE;
    IF NOT FOUND THEN
        RETURN false;
    END IF;
    -- sign-ins that whoever used the account approved or started, for any organization: first, so that one that becomes
    -- a session meanwhile either fails or is deleted with the others
    UPDATE cli_logins SET used = true WHERE approved_by = p_username AND NOT used;
    UPDATE oidc_tickets SET used_at = now() WHERE username = p_username AND used_at IS NULL;
    -- the other memberships become invitations
    FOR t IN SELECT tenant_id FROM user_logins WHERE username = p_username AND tenant_id <> p_org LOOP
        PERFORM set_config('rport.tenant_id', t, true);
        INSERT INTO membership_invitations (tenant_id, username, groups, invited_by)
            SELECT t, p_username, coalesce((SELECT json_agg(group_name ORDER BY group_name)::text FROM user_groups
                                            WHERE tenant_id = t AND username = p_username), '[]'), 'signup:take-over'
            ON CONFLICT (tenant_id, username) DO NOTHING;
        DELETE FROM api_sessions WHERE tenant_id = t AND username = p_username;
        DELETE FROM api_tokens WHERE tenant_id = t AND username = p_username;
    END LOOP;
    -- join the new organization first, so removing the other memberships doesn't remove the account
    PERFORM set_config('rport.tenant_id', p_org, true);
    PERFORM set_config('rport.join_account', p_username, true);
    INSERT INTO users (tenant_id, username) VALUES (p_org, p_username);
    INSERT INTO user_groups (tenant_id, username, group_name) VALUES (p_org, p_username, 'Administrators');
    DELETE FROM membership_invitations WHERE tenant_id = p_org AND username = p_username;
    PERFORM set_config('rport.join_account', '', true);
    FOR t IN SELECT tenant_id FROM user_logins WHERE username = p_username AND tenant_id <> p_org LOOP
        PERFORM set_config('rport.tenant_id', t, true);
        DELETE FROM users WHERE tenant_id = t AND username = p_username;
    END LOOP;
    UPDATE accounts SET password = p_password, password_expired = false, totp_secret = '', two_fa_send_to = p_username,
        email_verified_at = now()
        WHERE username = p_username;
    PERFORM set_config('rport.tenant_id', '_system', true);
    RETURN true;
END
$$;
