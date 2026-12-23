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

-- rport_oidc_resolve with the identity's group (see migration 1700 for the outcomes). The pin is refused
-- ('mismatch') when the account has another identity of the same issuer or of the same group, and a pinned
-- identity confirms the account's email only when p_linkable. The four-argument
-- form stays for nodes of the previous release.
CREATE FUNCTION rport_oidc_resolve(p_issuer text, p_subject text, p_email text, p_linkable boolean, p_group text,
    OUT login text, OUT outcome text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    n integer;
    grp text := coalesce(nullif(p_group, ''), p_issuer);
BEGIN
    PERFORM rport_app_caller();
    SELECT i.username INTO login FROM account_identities i WHERE i.issuer = p_issuer AND i.subject = p_subject;
    IF FOUND THEN
        UPDATE account_identities i SET last_login_at = now(), email = p_email
            WHERE i.issuer = p_issuer AND i.subject = p_subject;
        -- only an email the provider vouches for confirms the account's (a Microsoft tenant that didn't verify the
        -- domain doesn't)
        IF p_linkable AND lower(login) = lower(p_email) THEN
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
    IF coalesce(p_email, '') = '' THEN
        login := NULL;
        outcome := 'unknown';
        RETURN;
    END IF;
    SELECT count(*), min(a.username) INTO n, login FROM accounts a WHERE lower(a.username) = lower(p_email);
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
    IF EXISTS (SELECT 1 FROM account_identities i WHERE i.issuer = p_issuer AND i.subject = p_subject AND i.username = login) THEN
        outcome := 'pinned';
        RETURN;
    END IF;
    IF EXISTS (SELECT 1 FROM account_identities i WHERE i.username = login
            AND (i.issuer = p_issuer OR coalesce(nullif(i.issuer_group, ''), i.issuer) = grp)) THEN
        login := NULL;
        outcome := 'mismatch';
        RETURN;
    END IF;
    INSERT INTO account_identities (issuer, subject, username, email, last_login_at, issuer_group)
        VALUES (p_issuer, p_subject, login, p_email, now(), grp);
    UPDATE accounts a SET email_verified_at = coalesce(a.email_verified_at, now()) WHERE a.username = login;
    outcome := 'linked';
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
        AND (coalesce(p_group, '') = '' OR coalesce(nullif(i.issuer_group, ''), i.issuer) = p_group);
    RETURN true;
END
$$;

REVOKE EXECUTE ON FUNCTION rport_oidc_resolve(text, text, text, boolean, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_oidc_unlink_group(text, text) FROM PUBLIC;
