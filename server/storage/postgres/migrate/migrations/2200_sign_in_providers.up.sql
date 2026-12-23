-- Several sign-in providers ([[oidc.providers]]: Google, Microsoft, others). Nodes of the previous release run with
-- this schema during an upgrade: every new column has a default, and their functions stay.

-- provider: the id of the provider a pending sign-in, a sign-in code or a CLI approval went through. '' is the first
-- provider (written by a node of the previous release, which has only one).
ALTER TABLE oidc_logins ADD COLUMN provider text NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN provider text NOT NULL DEFAULT '';
ALTER TABLE cli_logins ADD COLUMN auth_provider text NOT NULL DEFAULT '';

-- issuer_group: the group of a pinned identity, the provider's configured issuer ('' = the issuer itself, as pinned
-- by the previous release). Microsoft's issuer differs per tenant, its group doesn't: an account has at most one
-- identity per group, so a second tenant that gets hold of an account's email domain can't link the account too.
ALTER TABLE account_identities ADD COLUMN issuer_group text NOT NULL DEFAULT '';

-- how a signup's email was proven: the emailed link, or a sign-in with Google, Microsoft or another provider
ALTER TABLE signups DROP CONSTRAINT signups_method_check;
ALTER TABLE signups ADD CONSTRAINT signups_method_check CHECK (method IN ('email', 'google', 'microsoft', 'oidc'));
-- the provider identity of a signup through a provider: pinned to the account when the organization is created, and
-- shown to the operators (Microsoft: tenant and object id); email_confirmed: the provider didn't vouch for the email,
-- a code mailed to it confirmed it
ALTER TABLE signups ADD COLUMN idp_issuer text NOT NULL DEFAULT '';
ALTER TABLE signups ADD COLUMN idp_subject text NOT NULL DEFAULT '';
ALTER TABLE signups ADD COLUMN idp_group text NOT NULL DEFAULT '';
ALTER TABLE signups ADD COLUMN idp_tenant text NOT NULL DEFAULT '';
ALTER TABLE signups ADD COLUMN email_confirmed boolean NOT NULL DEFAULT false;

-- rport_oidc_group is the group of a pinned identity: its issuer_group, else (pinned by the previous release) its
-- issuer, Google's in one form (its ID tokens may name it without https://, and that release pinned the issuer as
-- the token had it).
CREATE FUNCTION rport_oidc_group(p_issuer text, p_group text) RETURNS text
    LANGUAGE sql IMMUTABLE SET search_path = public, pg_temp AS $$
    SELECT CASE coalesce(nullif(p_group, ''), p_issuer) WHEN 'accounts.google.com' THEN 'https://accounts.google.com'
        ELSE coalesce(nullif(p_group, ''), p_issuer) END
$$;

-- rport_oidc_resolve with the identity's group and p_pin (see migration 1700 for the outcomes). Emails compare in
-- ASCII lower case only: an address with any other character matches no account, so a look-alike letter (the
-- Kelvin sign for K) that lower() would fold can't reach another account. An email links an account only while it
-- has no identity of another group ('other_provider', naming the login: the person connects the provider from a
-- session), and never one with another identity of the same issuer or group ('mismatch'). Without p_pin, an
-- identity the email would link is only reported ('linkable'), so the caller can check the sign-in policy before
-- anything is pinned. A pinned identity confirms the account's email only when p_linkable. Only identities of the
-- groups of p_groups (the providers configured now; NULL: all) count as another provider: an account whose
-- identities are all of providers no longer configured is linked by the email only when p_confirmed (an emailed
-- code confirmed the address), else 'confirm'; or when p_released (the legacy provider, vouching for the email by
-- the previous release's rules) and every one of them was pinned by the previous release (no issuer_group): that
-- release linked such accounts by email, and an unchanged configuration keeps its sign-ins. Google's issuer is one
-- with or without https:// (rport_oidc_group). The four-argument form stays for nodes of the previous release.
CREATE FUNCTION rport_oidc_resolve(p_issuer text, p_subject text, p_email text, p_linkable boolean, p_group text,
    p_pin boolean, p_groups text[], p_confirmed boolean, p_released boolean, OUT login text, OUT outcome text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    n integer;
    iss text := rport_oidc_group(p_issuer, '');
    bare text := CASE iss WHEN 'https://accounts.google.com' THEN 'accounts.google.com' ELSE iss END;
    grp text := rport_oidc_group(iss, p_group);
    v_email text := translate(btrim(coalesce(p_email, '')), 'ABCDEFGHIJKLMNOPQRSTUVWXYZ', 'abcdefghijklmnopqrstuvwxyz');
    ascii boolean;
BEGIN
    PERFORM rport_app_caller();
    ascii := v_email ~ '^[\x20-\x7e]+$';
    SELECT i.username INTO login FROM account_identities i WHERE i.issuer IN (iss, bare) AND i.subject = p_subject
        LIMIT 1;
    IF FOUND THEN
        UPDATE account_identities i SET last_login_at = now(), email = p_email
            WHERE i.issuer IN (iss, bare) AND i.subject = p_subject;
        -- only an email the provider vouches for confirms the account's
        IF p_linkable AND ascii AND translate(login, 'ABCDEFGHIJKLMNOPQRSTUVWXYZ', 'abcdefghijklmnopqrstuvwxyz') = v_email THEN
            UPDATE accounts a SET email_verified_at = coalesce(a.email_verified_at, now()) WHERE a.username = login;
        END IF;
        outcome := 'pinned';
        RETURN;
    END IF;
    IF NOT p_linkable THEN
        login := NULL;
        outcome := 'unlinkable';
        RETURN;
    END IF;
    IF NOT ascii THEN
        login := NULL;
        outcome := 'unknown';
        RETURN;
    END IF;
    -- lower() for the index; the ASCII comparison decides
    SELECT count(*), min(a.username) INTO n, login FROM accounts a WHERE lower(a.username) = v_email
        AND translate(a.username, 'ABCDEFGHIJKLMNOPQRSTUVWXYZ', 'abcdefghijklmnopqrstuvwxyz') = v_email;
    IF n = 0 THEN
        login := NULL;
        outcome := 'unknown';
        RETURN;
    ELSIF n > 1 THEN
        login := NULL;
        outcome := 'ambiguous';
        RETURN;
    END IF;
    PERFORM 1 FROM accounts a WHERE a.username = login FOR UPDATE;
    -- a concurrent first sign-in of the same identity may have pinned it meanwhile
    IF EXISTS (SELECT 1 FROM account_identities i WHERE i.issuer IN (iss, bare) AND i.subject = p_subject
            AND i.username = login) THEN
        outcome := 'pinned';
        RETURN;
    END IF;
    IF EXISTS (SELECT 1 FROM account_identities i WHERE i.username = login
            AND (i.issuer IN (iss, bare) OR rport_oidc_group(i.issuer, i.issuer_group) = grp)) THEN
        login := NULL;
        outcome := 'mismatch';
        RETURN;
    END IF;
    IF EXISTS (SELECT 1 FROM account_identities i WHERE i.username = login
            AND (p_groups IS NULL OR rport_oidc_group(i.issuer, i.issuer_group) = ANY (p_groups))) THEN
        outcome := 'other_provider';
        RETURN;
    END IF;
    IF NOT coalesce(p_confirmed, false) AND EXISTS (SELECT 1 FROM account_identities i WHERE i.username = login)
            AND NOT (coalesce(p_released, false)
                AND NOT EXISTS (SELECT 1 FROM account_identities i WHERE i.username = login AND i.issuer_group <> '')) THEN
        outcome := 'confirm';
        RETURN;
    END IF;
    IF NOT p_pin THEN
        outcome := 'linkable';
        RETURN;
    END IF;
    INSERT INTO account_identities (issuer, subject, username, email, last_login_at, issuer_group)
        VALUES (iss, p_subject, login, p_email, now(), grp);
    UPDATE accounts a SET email_verified_at = coalesce(a.email_verified_at, now()) WHERE a.username = login;
    outcome := 'linked';
END
$$;

-- rport_oidc_link pins an identity to an account whatever its email: a provider connected from a signed-in session
-- of the account ("Connect" in the profile). Returns 'linked', 'pinned' (to this account already), 'mismatch' (the
-- identity is another account's, or the account has another identity of the same issuer or group) or 'unknown'.
CREATE FUNCTION rport_oidc_link(p_username text, p_issuer text, p_subject text, p_email text, p_group text) RETURNS text
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    owner text;
    iss text := rport_oidc_group(p_issuer, '');
    bare text := CASE iss WHEN 'https://accounts.google.com' THEN 'accounts.google.com' ELSE iss END;
    grp text := rport_oidc_group(iss, p_group);
BEGIN
    PERFORM rport_app_caller();
    PERFORM 1 FROM accounts a WHERE a.username = p_username FOR UPDATE;
    IF NOT FOUND THEN
        RETURN 'unknown';
    END IF;
    SELECT i.username INTO owner FROM account_identities i WHERE i.issuer IN (iss, bare) AND i.subject = p_subject LIMIT 1;
    IF FOUND THEN
        RETURN CASE WHEN owner = p_username THEN 'pinned' ELSE 'mismatch' END;
    END IF;
    IF EXISTS (SELECT 1 FROM account_identities i WHERE i.username = p_username
            AND (i.issuer IN (iss, bare) OR rport_oidc_group(i.issuer, i.issuer_group) = grp)) THEN
        RETURN 'mismatch';
    END IF;
    INSERT INTO account_identities (issuer, subject, username, email, last_login_at, issuer_group)
        VALUES (iss, p_subject, p_username, p_email, now(), grp);
    RETURN 'linked';
END
$$;

-- rport_oidc_unlink_group removes the identities of one group ('' = all) pinned to a member of the transaction's
-- tenant. Returns false when the login isn't a member there.
CREATE FUNCTION rport_oidc_unlink_group(p_username text, p_group text) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
    PERFORM rport_app_caller();
    IF NOT EXISTS (SELECT 1 FROM users WHERE username = p_username AND tenant_id = current_setting('rport.tenant_id', true)) THEN
        RETURN false;
    END IF;
    DELETE FROM account_identities i WHERE i.username = p_username
        AND (coalesce(p_group, '') = '' OR rport_oidc_group(i.issuer, i.issuer_group) = p_group);
    RETURN true;
END
$$;

REVOKE EXECUTE ON FUNCTION rport_oidc_resolve(text, text, text, boolean, text, boolean, text[], boolean, boolean) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_oidc_link(text, text, text, text, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_oidc_group(text, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_oidc_unlink_group(text, text) FROM PUBLIC;

-- Connecting a provider from a signed-in session ("Connect Microsoft" in the profile): the pending sign-in names the
-- account and session that started it. A ticket's purpose: '' a sign-in code (POST /oidc/token), 'connect_start'
-- the one-time start of a connection, 'connect' a finished one waiting for that session to accept the identity
-- (id_*). Nodes of the previous release write the defaults: plain sign-ins.
ALTER TABLE oidc_logins ADD COLUMN connect_user text NOT NULL DEFAULT '';
ALTER TABLE oidc_logins ADD COLUMN connect_session bigint NOT NULL DEFAULT 0;
ALTER TABLE oidc_tickets ADD COLUMN purpose text NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN session_id bigint NOT NULL DEFAULT 0;
ALTER TABLE oidc_tickets ADD COLUMN return_to text NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_issuer text NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_subject text NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_email text NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_group text NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_tenant text NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_account text NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN id_name text NOT NULL DEFAULT '';

-- oidc_confirmations: an address a provider didn't vouch for (or a work address the person typed because the
-- provider sent none), confirmed by a code mailed to it before it links or signs up an account. By the SHA-256 of
-- the token the web UI holds; the code is kept as a hash with the token. Like oidc_logins it comes before any
-- organization (the sign-in has none yet): not tenant data, no row-level security; the application role reads and
-- writes it, the device role can't. idp_tenant is the provider's tenant (Microsoft's tid), not an organization.
-- Kept a day after it expires, for the rate limits (ip: an IPv6 address by its /64; a count and its insert run
-- under a transaction-level advisory lock, so parallel requests on several nodes never pass a limit). account and
-- display_name: the provider account's sign-in name and name, shown on the code page and in the email.
CREATE TABLE oidc_confirmations (
    token_hash   text        PRIMARY KEY,
    code_hash    text        NOT NULL,
    binding_hash text        NOT NULL,
    provider     text        NOT NULL,
    issuer       text        NOT NULL,
    subject      text        NOT NULL,
    email        text        NOT NULL,
    issuer_group text        NOT NULL,
    idp_tenant   text        NOT NULL DEFAULT '',
    return_to    text        NOT NULL DEFAULT '',
    ip           text        NOT NULL DEFAULT '',
    account      text        NOT NULL DEFAULT '',
    display_name text        NOT NULL DEFAULT '',
    attempts     integer     NOT NULL DEFAULT 0,
    created_at   timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL,
    used_at      timestamptz NULL
);
CREATE INDEX oidc_confirmations_expires ON oidc_confirmations (expires_at);
CREATE INDEX oidc_confirmations_email ON oidc_confirmations (email, created_at);
CREATE INDEX oidc_confirmations_identity ON oidc_confirmations (issuer, subject, created_at);
CREATE INDEX oidc_confirmations_ip ON oidc_confirmations (ip, created_at);
