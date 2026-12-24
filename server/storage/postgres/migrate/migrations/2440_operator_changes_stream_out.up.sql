-- Release 3, two things:
--
-- 1. The platform operators are emailed when an operator is added, invited or removed, through the outbox of the
--    operator access notices (migration 2330), as notices of the system tenant "_system":
--
--      * added: a login becomes an administrator of the system tenant (an operator): a new member with the group, an
--        invitation accepted (actor: the login itself; invited_by: who invited them), or a member given the group
--        (changes: administrators);
--      * invited: an invitation to the system tenant with Administrators is made (a resend, a revocation: nothing);
--      * removed: an operator stops being one: the membership removed, or Administrators taken (changes:
--        administrators). The removed login is told too. A signup that takes over an operator's unproven account
--        (actor "signup:take-over") turns the membership into an invitation; it never takes the last operator's;
--      * account (changes: login): an operator's login renamed (old_login: the one before). The old and the new
--        address are told too. Renamed back in the same transaction: nothing.
--
--    Whichever way the change is made (the operator API, rportd org add-admin / remove-admin, the user API in the
--    system tenant, accepting an invitation), the triggers write the notice in its transaction. It goes to the
--    operators other than the login and the one who made the change (rport.access_by; the inviter of an invitation;
--    the login accepting); a change of the command line ("cli:<user>") goes to every operator. A notice without
--    anybody to tell (the first operator) isn't written. Taking Administrators and giving it back in one transaction
--    (a rewrite of the groups) tells nothing.
--
--    A node of the previous release (0.37, as 0.36) beside this one doesn't know these notices:
--    rport_operator_access_claim hands them out only in a transaction with rport.operator_access_operators on, which
--    only this release sets, so the older nodes leave them to the others. Its changes in the system tenant are told as well (its user API doesn't name the operator:
--    actor '').
--
-- 2. The operator overview's "Out" and the traffic per server counted the website's terminals and desktops twice:
--    their bytes come from the device (tunnel_bytes_to_user) and go on to the browser (api_bytes_out). Since
--    migration 2400 the nodes count that part as stream_bytes_to_user; it is subtracted now (never below 0), and
--    ingest_usage keeps it per node too. Days metered before have none, and stay as they were.
--
-- No table, grant or new SECURITY DEFINER function: the functions replaced keep their owner and grants. One trigger is
-- new: user_groups_operator_renamed, as a rename reaches user_groups as an UPDATE (the foreign key's cascade).

-- rport_operator_change_to: the operators (administrators of the system tenant) to tell of a change about p_login
-- made by p_actor: all but p_login and p_actor; all but p_login when the command line made it (p_actor "cli:...").
-- The caller has set rport.tenant_id to '_system'.
CREATE FUNCTION rport_operator_change_to(p_login text, p_actor text) RETURNS text[]
    LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT coalesce(array_agg(g.username ORDER BY g.username), '{}') FROM user_groups g
     WHERE g.tenant_id = '_system' AND g.group_name = 'Administrators' AND g.username <> p_login
       AND (coalesce(p_actor, '') LIKE 'cli:%' OR g.username <> coalesce(p_actor, ''))
$$;

-- rport_operator_change_group writes the notice of p_login gaining (p_added) or losing Administrators in the system
-- tenant. The caller has set rport.tenant_id to '_system'.
CREATE FUNCTION rport_operator_change_group(p_added boolean, p_login text) RETURNS void
    LANGUAGE plpgsql SET search_path = public, pg_temp AS $$
DECLARE
    v_actor text := substr(rport_operator_access_by(), 10);
    v_by text := '';
    v_reason text := left(coalesce(current_setting('rport.access_reason', true), ''), 500);
    v_changes text[] := '{}';
    v_to text[];
    v_inv membership_invitations;
BEGIN
    IF p_added THEN
        -- taken and given back in this transaction (a rewrite of the groups): nothing changed
        DELETE FROM operator_access_notices n
         WHERE n.tenant_id = '_system' AND n.username = p_login AND n.txid = txid_current() AND n.kind = 'removed'
           AND NOT n.account;
        IF FOUND THEN
            RETURN;
        END IF;
        SELECT * INTO v_inv FROM membership_invitations i WHERE i.tenant_id = '_system' AND i.username = p_login;
        IF FOUND THEN
            -- an invitation accepted (it is deleted after the membership is made): by the login itself
            v_by := rport_operator_access_inviter(v_inv);
            v_actor := p_login;
            v_reason := coalesce(nullif(v_reason, ''), v_inv.reason);
        END IF;
        IF NOT coalesce(nullif(current_setting('rport.operator_new_members', true), ''), '[]')::jsonb ? p_login THEN
            v_changes := ARRAY['administrators'];
        END IF;
        v_to := rport_operator_change_to(p_login, v_actor);
    ELSE
        DELETE FROM operator_access_notices n
         WHERE n.tenant_id = '_system' AND n.username = p_login AND n.txid = txid_current() AND n.kind = 'added'
           AND NOT n.account;
        IF FOUND THEN
            RETURN;
        END IF;
        IF EXISTS (SELECT 1 FROM users u WHERE u.tenant_id = '_system' AND u.username = p_login) THEN
            v_changes := ARRAY['administrators'];
        ELSIF EXISTS (SELECT 1 FROM membership_invitations i
                       WHERE i.tenant_id = '_system' AND i.username = p_login AND i.invited_by = 'signup:take-over') THEN
            -- rport_account_take_over: the membership became an invitation of the mailbox owner
            v_actor := 'signup:take-over';
        END IF;
        v_to := rport_operator_change_to(p_login, v_actor);
        IF v_actor LIKE 'cli:%' OR p_login <> v_actor THEN
            v_to := v_to || p_login;
        END IF;
    END IF;
    IF v_to = '{}' THEN
        RETURN;
    END IF;
    INSERT INTO operator_access_notices (tenant_id, username, kind, groups, changes, invited_by, actor, reason, recipients)
        VALUES ('_system', p_login, CASE WHEN p_added THEN 'added' ELSE 'removed' END, ARRAY['Administrators'], v_changes,
                v_by, v_actor, v_reason, v_to)
        ON CONFLICT (tenant_id, username, txid, device_id, account) DO NOTHING;
END
$$;

-- rport_operator_change_login writes the notice of the operator p_old renamed p_new (kind account, changes login):
-- to the other operators, the first login of the transaction and the new one, but not who did it (unless the command
-- line did). A chain of renames in one transaction is one notice; renamed back, none. The caller has set
-- rport.tenant_id to '_system'.
CREATE FUNCTION rport_operator_change_login(p_old text, p_new text) RETURNS void
    LANGUAGE plpgsql SET search_path = public, pg_temp AS $$
DECLARE
    v_actor text := substr(rport_operator_access_by(), 10);
    v_from text;
    v_to text[];
BEGIN
    DELETE FROM operator_access_notices n
     WHERE n.tenant_id = '_system' AND n.username = p_old AND n.txid = txid_current() AND n.device_id = '' AND n.account
    RETURNING n.old_login INTO v_from;
    v_from := coalesce(nullif(v_from, ''), p_old);
    IF v_from = p_new THEN
        RETURN;
    END IF;
    v_to := rport_operator_access_union(rport_operator_change_to(p_new, v_actor), ARRAY[v_from, p_new]);
    IF v_actor NOT LIKE 'cli:%' THEN
        v_to := array_remove(v_to, v_actor);
    END IF;
    IF v_to = '{}' THEN
        RETURN;
    END IF;
    INSERT INTO operator_access_notices (tenant_id, username, kind, groups, changes, old_login, original_login, actor,
                                         reason, recipients)
        VALUES ('_system', p_new, 'account', ARRAY['Administrators'], ARRAY['login'], v_from, v_from, v_actor,
                left(coalesce(current_setting('rport.access_reason', true), ''), 500), v_to)
        ON CONFLICT (tenant_id, username, txid, device_id, account) DO NOTHING;
END
$$;

-- As 2330, and a new member of the system tenant is remembered for the transaction (rport.operator_new_members), so
-- the notice of their Administrators tells them apart from a member given the group.
CREATE OR REPLACE FUNCTION rport_operator_access_users() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
    v_reason text := left(coalesce(current_setting('rport.access_reason', true), ''), 500);
    v_access text := rport_operator_access_by();
    v_actor text;
    v_by text;
    v_inv_reason text;
    v_operator boolean;
    t text;
BEGIN
    v_actor := CASE WHEN v_access <> '' THEN substr(v_access, 10) ELSE NEW.username END;
    IF left(NEW.tenant_id, 1) <> '_' THEN
        v_operator := rport_is_operator(NEW.username);
        IF NOT v_operator AND NEW.operator_added_by = '' THEN
            RETURN NULL;
        END IF;
        SELECT rport_operator_access_inviter(i), reason INTO v_by, v_inv_reason FROM membership_invitations i
         WHERE tenant_id = NEW.tenant_id AND username = NEW.username;
        PERFORM set_config('rport.tenant_id', NEW.tenant_id, true);
        INSERT INTO operator_access_notices (tenant_id, username, kind, invited_by, actor, reason, recipients)
            VALUES (NEW.tenant_id, NEW.username, CASE WHEN v_operator THEN 'joined' ELSE 'added' END,
                    coalesce(nullif(v_access, ''), v_by, ''), v_actor, coalesce(nullif(v_reason, ''), v_inv_reason, ''),
                    rport_operator_access_admins(NEW.tenant_id, NEW.username))
            ON CONFLICT (tenant_id, username, txid, device_id, account) DO UPDATE SET kind = EXCLUDED.kind,
                invited_by = EXCLUDED.invited_by, actor = EXCLUDED.actor, reason = EXCLUDED.reason, recipients = EXCLUDED.recipients;
        PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
        RETURN NULL;
    END IF;
    IF NEW.tenant_id <> '_system' THEN
        RETURN NULL;
    END IF;
    PERFORM set_config('rport.operator_new_members',
        (coalesce(nullif(current_setting('rport.operator_new_members', true), ''), '[]')::jsonb || to_jsonb(NEW.username))::text, true);
    SELECT rport_operator_access_inviter(i) INTO v_by FROM membership_invitations i WHERE tenant_id = '_system' AND username = NEW.username;
    FOR t IN SELECT tenant_id FROM user_logins WHERE username = NEW.username AND left(tenant_id, 1) <> '_' ORDER BY tenant_id LOOP
        PERFORM set_config('rport.tenant_id', t, true);
        INSERT INTO operator_access_notices (tenant_id, username, kind, groups, invited_by, actor, reason, recipients)
            VALUES (t, NEW.username, 'operator',
                    coalesce((SELECT array_agg(group_name ORDER BY group_name) FROM user_groups
                               WHERE tenant_id = t AND username = NEW.username), '{}'),
                    coalesce(nullif(v_access, ''), v_by, ''), v_actor, v_reason, rport_operator_access_admins(t, NEW.username))
            ON CONFLICT (tenant_id, username, txid, device_id, account) DO NOTHING;
    END LOOP;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN NULL;
END
$$;

-- As 2330, and Administrators added to or removed from a membership of the system tenant tells the operators
-- (rport_operator_change_group).
CREATE OR REPLACE FUNCTION rport_operator_access_groups() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
    v_access text := rport_operator_access_by();
    v_demoted boolean;
    r record;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        -- a login renamed (the foreign key's cascade), or a row changed in the database itself: only the operators
        IF OLD.tenant_id = '_system' OR NEW.tenant_id = '_system' THEN
            PERFORM set_config('rport.tenant_id', '_system', true);
            IF OLD.tenant_id = NEW.tenant_id AND OLD.group_name = 'Administrators' AND NEW.group_name = 'Administrators' THEN
                IF OLD.username <> NEW.username THEN
                    PERFORM rport_operator_change_login(OLD.username, NEW.username);
                END IF;
            ELSE
                IF OLD.tenant_id = '_system' AND OLD.group_name = 'Administrators' THEN
                    PERFORM rport_operator_change_group(false, OLD.username);
                END IF;
                IF NEW.tenant_id = '_system' AND NEW.group_name = 'Administrators' THEN
                    PERFORM rport_operator_change_group(true, NEW.username);
                END IF;
            END IF;
            PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
        END IF;
        RETURN NULL;
    END IF;
    IF TG_OP = 'INSERT' THEN
        r := NEW;
    ELSE
        r := OLD;
    END IF;
    IF r.tenant_id = '_system' AND r.group_name = 'Administrators' THEN
        PERFORM set_config('rport.tenant_id', '_system', true);
        PERFORM rport_operator_change_group(TG_OP = 'INSERT', r.username);
        PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
        RETURN NULL;
    END IF;
    IF left(r.tenant_id, 1) = '_' THEN
        RETURN NULL;
    END IF;
    PERFORM set_config('rport.tenant_id', r.tenant_id, true);
    -- an operator's membership, a change of the operator API, or the groups of a membership whose notice this
    -- transaction wrote (an invitation of the operator API accepted)
    IF v_access = '' AND NOT rport_is_operator(r.username) AND NOT EXISTS (
            SELECT 1 FROM operator_access_notices n
             WHERE n.tenant_id = r.tenant_id AND n.username = r.username AND n.txid = txid_current() AND n.device_id = ''
               AND NOT n.account) THEN
        PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
        RETURN NULL;
    END IF;
    IF TG_OP = 'INSERT' THEN
        INSERT INTO operator_access_notices AS n (tenant_id, username, kind, groups, actor, reason, recipients)
            VALUES (r.tenant_id, r.username, 'groups', ARRAY[r.group_name], substr(v_access, 10),
                    left(coalesce(current_setting('rport.access_reason', true), ''), 500),
                    rport_operator_access_admins(r.tenant_id, r.username))
            ON CONFLICT (tenant_id, username, txid, device_id, account) DO UPDATE SET
                removed = array_remove(n.removed, r.group_name),
                groups = CASE WHEN r.group_name = ANY (n.removed) THEN n.groups
                              ELSE array_append(array_remove(n.groups, r.group_name), r.group_name) END,
                -- Administrators given back in the same transaction: the member wasn't demoted after all
                recipients = CASE WHEN r.group_name = 'Administrators' AND n.kind = 'groups'
                                  THEN array_remove(n.recipients, r.username) ELSE n.recipients END;
    ELSIF EXISTS (SELECT 1 FROM users WHERE tenant_id = r.tenant_id AND username = r.username) THEN
        -- an administrator an operator demotes (not themselves) is told too, like one removed
        v_demoted := r.group_name = 'Administrators' AND v_access <> '' AND r.username <> substr(v_access, 10);
        INSERT INTO operator_access_notices AS n (tenant_id, username, kind, removed, actor, recipients)
            VALUES (r.tenant_id, r.username, 'groups', ARRAY[r.group_name], substr(v_access, 10),
                    rport_operator_access_union(rport_operator_access_admins(r.tenant_id, r.username),
                        CASE WHEN v_demoted THEN ARRAY[r.username, rport_operator_access_original(r.tenant_id, r.username)]
                             ELSE '{}'::text[] END))
            ON CONFLICT (tenant_id, username, txid, device_id, account) DO UPDATE SET
                groups = array_remove(n.groups, r.group_name),
                removed = CASE WHEN r.group_name = ANY (n.groups) THEN n.removed
                               ELSE array_append(array_remove(n.removed, r.group_name), r.group_name) END,
                recipients = CASE WHEN v_demoted AND n.kind = 'groups'
                                  THEN rport_operator_access_union(n.recipients,
                                           ARRAY[r.username, rport_operator_access_original(r.tenant_id, r.username)])
                                  ELSE n.recipients END;
    END IF;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN NULL;
END
$$;

CREATE TRIGGER user_groups_operator_renamed
    AFTER UPDATE ON user_groups
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_groups();

-- As 2330, and an invitation to the system tenant with Administrators (made, or a renewal that adds the group) tells
-- the operators. Its inviter made it: the operator of the operator API or the command line (operator_by), else the
-- member who invited.
CREATE OR REPLACE FUNCTION rport_operator_access_invitations() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
    v_actor text;
    v_to text[];
BEGIN
    IF NEW.tenant_id = '_system' THEN
        -- a take-over's invitation: the removal's notice says so (rport_operator_change_group)
        IF NOT NEW.groups::jsonb ? 'Administrators' OR (TG_OP = 'UPDATE' AND OLD.groups::jsonb ? 'Administrators')
           OR NEW.invited_by = 'signup:take-over' THEN
            RETURN NULL;
        END IF;
        v_actor := CASE WHEN NEW.operator_by <> '' THEN substr(NEW.operator_by, 10) ELSE NEW.invited_by END;
        PERFORM set_config('rport.tenant_id', '_system', true);
        v_to := rport_operator_change_to(NEW.username, v_actor);
        IF v_to <> '{}' THEN
            INSERT INTO operator_access_notices (tenant_id, username, kind, groups, invited_by, actor, reason, recipients)
                VALUES ('_system', NEW.username, 'invited', ARRAY['Administrators'], rport_operator_access_inviter(NEW),
                        v_actor, NEW.reason, v_to)
                ON CONFLICT (tenant_id, username, txid, device_id, account) DO NOTHING;
        END IF;
        PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
        RETURN NULL;
    END IF;
    IF left(NEW.tenant_id, 1) = '_' OR NEW.operator_by = '' OR NEW.operator_by = 'operator:' || NEW.username
       OR (TG_OP = 'UPDATE' AND OLD.operator_by <> '') THEN
        RETURN NULL;
    END IF;
    PERFORM set_config('rport.tenant_id', NEW.tenant_id, true);
    INSERT INTO operator_access_notices (tenant_id, username, kind, groups, invited_by, actor, reason, recipients)
        VALUES (NEW.tenant_id, NEW.username, 'invited',
                coalesce((SELECT array_agg(g ORDER BY g) FROM jsonb_array_elements_text(NEW.groups::jsonb) AS g), '{}'),
                NEW.operator_by, substr(NEW.operator_by, 10), NEW.reason, rport_operator_access_admins(NEW.tenant_id, NEW.username))
        ON CONFLICT (tenant_id, username, txid, device_id, account) DO NOTHING;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN NULL;
END
$$;

-- As 2330, but the system tenant's notices only in a transaction with rport.operator_access_operators on (this
-- release's nodes): a node of an older release (0.37, 0.36) can't write their emails.
CREATE OR REPLACE FUNCTION rport_operator_access_claim(p_limit integer, p_lease interval)
    RETURNS TABLE (id bigint, tenant_id text, organization_name text, username text, kind text, groups text[],
                   invited_by text, actor text, reason text, device_id text, device_name text, target text, target_name text,
                   recipients text[], created_at timestamptz, state text, audited boolean, notification_id text,
                   tries integer, dispatched_at timestamptz, claim bigint, summary boolean, summary_to text[], removed text[],
                   txid bigint, changes text[], old_login text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
#variable_conflict use_column
DECLARE
    v_operators boolean := current_setting('rport.operator_access_operators', true) = 'on';
BEGIN
    PERFORM rport_operator_access_check();
    RETURN QUERY
        WITH due AS (
            SELECT d.id FROM operator_access_notices d
             WHERE d.state IN ('pending', 'dispatched') AND d.next_try_at <= clock_timestamp()
               AND (v_operators OR d.tenant_id <> '_system')
             ORDER BY d.next_try_at, d.id LIMIT p_limit FOR UPDATE SKIP LOCKED),
        siblings AS (
            SELECT o.id FROM operator_access_notices o
             WHERE (o.tenant_id, o.txid) IN (SELECT d.tenant_id, d.txid FROM operator_access_notices d WHERE d.id IN (SELECT id FROM due))
               AND o.state = 'pending' AND o.tries = 0 AND NOT o.summary AND o.id NOT IN (SELECT id FROM due)
               FOR UPDATE SKIP LOCKED),
        claimed AS (SELECT id FROM due UNION SELECT id FROM siblings)
        UPDATE operator_access_notices n SET next_try_at = clock_timestamp() + p_lease, claim = n.claim + 1
          FROM claimed, tenants t
         WHERE n.id = claimed.id AND t.id = n.tenant_id
        RETURNING n.id, n.tenant_id, t.name, n.username, n.kind, n.groups, n.invited_by, n.actor, n.reason, n.device_id,
                  n.device_name, n.target, n.target_name, n.recipients, n.created_at, n.state, n.audited,
                  n.notification_id, n.tries, n.dispatched_at, n.claim, n.summary, n.summary_to, n.removed, n.txid,
                  n.changes, n.old_login;
    PERFORM set_config('rport.operator_access_all', '', true);
END
$$;

-- As 2330; a summary of the system tenant's notices goes to its operators now (rport_operator_change_to), the
-- operators its notices removed, and both logins of an operator renamed.
CREATE OR REPLACE FUNCTION rport_operator_access_summarize(p_id bigint, p_claim bigint, p_before timestamptz)
    RETURNS TABLE (id bigint, tenant_id text, organization_name text, username text, kind text, groups text[],
                   invited_by text, actor text, reason text, device_id text, device_name text, target text, target_name text,
                   recipients text[], created_at timestamptz, state text, audited boolean, notification_id text,
                   tries integer, dispatched_at timestamptz, claim bigint, summary boolean, summary_to text[], removed text[],
                   txid bigint, changes text[], old_login text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
#variable_conflict use_column
DECLARE
    v_tenant text;
    v_state text;
    v_summary boolean;
    v_to text[];
BEGIN
    PERFORM rport_operator_access_check();
    SELECT l.tenant_id, l.state, l.summary INTO v_tenant, v_state, v_summary FROM operator_access_notices l
     WHERE l.id = p_id AND l.claim = p_claim AND l.state IN ('pending', 'dispatched') FOR UPDATE;
    IF NOT FOUND THEN
        PERFORM set_config('rport.operator_access_all', '', true);
        RETURN;
    END IF;
    IF v_state = 'pending' AND NOT v_summary THEN
        UPDATE operator_access_notices l SET summary = true WHERE l.id = p_id;
        UPDATE operator_access_notices m SET state = 'summarized', summary_of = p_id, claim = m.claim + 1,
               detail = 'in the summary email of notice ' || p_id
         WHERE m.id IN (SELECT o.id FROM operator_access_notices o
                         WHERE o.tenant_id = v_tenant AND o.id <> p_id AND o.state = 'pending' AND NOT o.summary
                           AND o.tries = 0 AND o.created_at < p_before
                           FOR UPDATE SKIP LOCKED);
        PERFORM set_config('rport.tenant_id', v_tenant, true);
        IF v_tenant = '_system' THEN
            v_to := rport_operator_change_to('', '');
        ELSE
            v_to := rport_operator_access_admins(v_tenant, '');
        END IF;
        PERFORM set_config('rport.tenant_id', '_system', true);
        SELECT coalesce(array_agg(x ORDER BY x), '{}') INTO v_to FROM (
            SELECT unnest(v_to) AS x
            EXCEPT SELECT o.username FROM operator_access_notices o
                    WHERE (o.id = p_id OR o.summary_of = p_id) AND o.kind NOT IN ('removed', 'account')
            UNION SELECT o.username FROM operator_access_notices o
                   WHERE (o.id = p_id OR o.summary_of = p_id) AND o.kind IN ('removed', 'account')
            UNION SELECT o.old_login FROM operator_access_notices o
                   WHERE (o.id = p_id OR o.summary_of = p_id) AND o.kind = 'account' AND o.old_login <> '') AS r;
        UPDATE operator_access_notices l SET summary_to = v_to WHERE l.id = p_id;
    END IF;
    RETURN QUERY
        SELECT n.id, n.tenant_id, t.name, n.username, n.kind, n.groups, n.invited_by, n.actor, n.reason, n.device_id,
               n.device_name, n.target, n.target_name, n.recipients, n.created_at, n.state, n.audited,
               n.notification_id, n.tries, n.dispatched_at, n.claim, n.summary, n.summary_to, n.removed, n.txid,
                  n.changes, n.old_login
          FROM operator_access_notices n JOIN tenants t ON t.id = n.tenant_id
         WHERE n.id = p_id OR n.summary_of = p_id
         ORDER BY n.created_at, n.id;
    PERFORM set_config('rport.operator_access_all', '', true);
END
$$;

-- As 1980, and the last operator's unproven account isn't taken over (false: the signup says the address has an
-- account). The operators' rows are locked first, as the user store does, so two take-overs can't each count on the
-- other's operator. Another operator's membership becomes an invitation as before; its notice says so.
CREATE OR REPLACE FUNCTION rport_account_take_over(p_username text, p_password text, p_org text) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    t text;
    v_operators text[];
BEGIN
    PERFORM rport_signup_check();
    PERFORM rport_operator_check(p_org);
    PERFORM 1 FROM accounts WHERE username = p_username AND email_verified_at IS NULL FOR UPDATE;
    IF NOT FOUND THEN
        RETURN false;
    END IF;
    SELECT coalesce(array_agg(g.username), '{}') INTO v_operators FROM (
        SELECT username FROM user_groups WHERE tenant_id = '_system' AND group_name = 'Administrators'
         ORDER BY username FOR UPDATE) AS g;
    IF v_operators = ARRAY[p_username] THEN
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

REVOKE EXECUTE ON FUNCTION rport_operator_change_to(text, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_change_group(boolean, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_change_login(text, text) FROM PUBLIC;

-- 2. ingest_usage as 1800, and stream_bytes_to_user is kept per node too (usage_node_daily).
CREATE OR REPLACE FUNCTION ingest_usage(batch jsonb) RETURNS TABLE (out_key text, out_status text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev_tenant text := current_setting('rport.tenant_id', true); it jsonb; d jsonb; why text;
        v_tenant text; v_hour timestamptz; v_metric text; v_value bigint; v_ceiling bigint; v_client text;
        v_day date; v_ids jsonb; v_node text;
BEGIN
    PERFORM rport_ingest_batch(batch);
    FOR it IN SELECT e FROM jsonb_array_elements(batch) AS e LOOP
        out_key := coalesce(it ->> 'key', '');
        out_status := 'applied';
        why := NULL;
        v_tenant := it ->> 'tenant_id';
        IF jsonb_typeof(it) IS DISTINCT FROM 'object' THEN
            why := 'item is not an object';
        ELSIF out_key = '' OR length(out_key) > 200 THEN
            why := 'key must have 1 to 200 characters';
        ELSIF v_tenant IS NULL OR NOT EXISTS (SELECT 1 FROM tenants WHERE id = v_tenant AND status <> 'reserved') THEN
            why := 'unknown or reserved tenant';
        END IF;
        IF why IS NULL THEN
            v_node := it ->> 'node_id';
            IF v_node IS NOT NULL AND v_node !~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$' THEN
                v_node := NULL;
            END IF;
            PERFORM set_config('rport.tenant_id', v_tenant, true);
            BEGIN
                IF jsonb_typeof(coalesce(it -> 'deltas', '[]')) <> 'array'
                        OR jsonb_typeof(coalesce(it -> 'devices', '[]')) <> 'array' THEN
                    RAISE EXCEPTION 'deltas and devices must be arrays' USING ERRCODE = 'data_exception';
                END IF;
                IF jsonb_array_length(coalesce(it -> 'deltas', '[]')) > 100000 THEN
                    RAISE EXCEPTION 'at most 100000 deltas per item' USING ERRCODE = 'data_exception';
                END IF;
                IF NOT rport_ingest_claim(it, 'usage') THEN
                    out_status := 'duplicate';
                ELSE
                    FOR d IN SELECT e FROM jsonb_array_elements(coalesce(it -> 'deltas', '[]')) AS e LOOP
                        v_hour := (d ->> 'hour')::timestamptz;
                        v_metric := d ->> 'metric';
                        v_value := (d ->> 'value')::bigint;
                        v_ceiling := rport_usage_ceiling(v_metric);
                        v_client := coalesce(d ->> 'client_id', '');
                        IF v_hour IS NULL OR v_hour <> date_trunc('hour', v_hour, 'UTC') THEN
                            RAISE EXCEPTION 'hour % is not on the hour', d ->> 'hour' USING ERRCODE = 'data_exception';
                        END IF;
                        IF v_hour > now() + interval '1 hour' OR v_hour < now() - interval '7 days' THEN
                            RAISE EXCEPTION 'hour % is too far from now', v_hour USING ERRCODE = 'data_exception';
                        END IF;
                        IF v_ceiling IS NULL THEN
                            RAISE EXCEPTION 'unknown metric %', v_metric USING ERRCODE = 'data_exception';
                        END IF;
                        IF v_value IS NULL OR v_value < 0 OR v_value > v_ceiling THEN
                            RAISE EXCEPTION 'value % of % out of range', v_value, v_metric USING ERRCODE = 'data_exception';
                        END IF;
                        IF length(v_client) > 200 THEN
                            RAISE EXCEPTION 'client_id too long' USING ERRCODE = 'data_exception';
                        END IF;
                        INSERT INTO usage_hourly AS u (tenant_id, hour, metric, value)
                        VALUES (v_tenant, v_hour, v_metric, v_value)
                        ON CONFLICT (tenant_id, hour, metric) DO UPDATE SET value = CASE
                            WHEN rport_usage_is_gauge(u.metric) THEN greatest(u.value, EXCLUDED.value)
                            ELSE u.value + EXCLUDED.value END;
                        IF v_client <> '' AND v_metric IN ('tunnel_bytes_to_user', 'tunnel_bytes_to_device', 'upload_bytes_to_devices')
                                AND (EXISTS (SELECT 1 FROM client_state s WHERE s.tenant_id = v_tenant AND s.client_id = v_client)
                                     OR EXISTS (SELECT 1 FROM clients c WHERE c.tenant_id = v_tenant AND c.id = v_client)) THEN
                            INSERT INTO usage_client_daily AS u (tenant_id, day, client_id, metric, value)
                            VALUES (v_tenant, (v_hour AT TIME ZONE 'UTC')::date, v_client, v_metric, v_value)
                            ON CONFLICT (tenant_id, day, client_id, metric) DO UPDATE SET value = u.value + EXCLUDED.value;
                        END IF;
                        IF v_node IS NOT NULL AND v_value > 0
                                AND v_metric IN ('tunnel_bytes_to_user', 'tunnel_bytes_to_device', 'upload_bytes_to_devices', 'api_bytes_out',
                                                 'stream_bytes_to_user') THEN
                            INSERT INTO usage_node_daily AS u (node_id, day, metric, value)
                            VALUES (v_node, (v_hour AT TIME ZONE 'UTC')::date, v_metric, v_value)
                            ON CONFLICT (node_id, day, metric) DO UPDATE SET value = u.value + EXCLUDED.value;
                        END IF;
                    END LOOP;
                    FOR d IN SELECT e FROM jsonb_array_elements(coalesce(it -> 'devices', '[]')) AS e LOOP
                        v_day := (d ->> 'day')::date;
                        v_ids := d -> 'client_ids';
                        IF v_day IS NULL OR v_day > (now() AT TIME ZONE 'UTC')::date + 1 OR v_day < (now() AT TIME ZONE 'UTC')::date - 7 THEN
                            RAISE EXCEPTION 'day % is too far from now', d ->> 'day' USING ERRCODE = 'data_exception';
                        END IF;
                        IF jsonb_typeof(v_ids) IS DISTINCT FROM 'array' OR jsonb_array_length(v_ids) > 1000000 THEN
                            RAISE EXCEPTION 'client_ids must be an array of at most 1000000 ids' USING ERRCODE = 'data_exception';
                        END IF;
                        INSERT INTO usage_device_days (tenant_id, day, client_id)
                        SELECT v_tenant, v_day, e.cid
                        FROM jsonb_array_elements_text(v_ids) AS e(cid)
                        WHERE length(e.cid) BETWEEN 1 AND 200
                          AND (EXISTS (SELECT 1 FROM client_state s WHERE s.tenant_id = v_tenant AND s.client_id = e.cid)
                               OR EXISTS (SELECT 1 FROM clients c WHERE c.tenant_id = v_tenant AND c.id = e.cid))
                        ON CONFLICT DO NOTHING;
                    END LOOP;
                END IF;
            EXCEPTION WHEN data_exception OR integrity_constraint_violation OR program_limit_exceeded THEN
                why := SQLERRM;
            END;
        END IF;
        IF why IS NOT NULL THEN
            out_status := 'rejected: ' || why;
        END IF;
        RETURN NEXT;
    END LOOP;
    PERFORM set_config('rport.tenant_id', coalesce(prev_tenant, ''), true);
END
$$;

-- The transfer out of the operator reads is tunnel_bytes_to_user + api_bytes_out - stream_bytes_to_user (never below
-- 0): what came from the devices and what the API sent, without counting a website terminal's or desktop's bytes twice.
-- As 1750 otherwise.
CREATE OR REPLACE FUNCTION rport_operator_usage_days(p_from date, p_to date)
    RETURNS TABLE (day date, bytes_in bigint, bytes_out bigint, devices bigint)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.cross_tenant_read', true);
BEGIN
    PERFORM rport_operator_reader();
    PERFORM set_config('rport.cross_tenant_read', 'on', true);
    RETURN QUERY
    WITH tr AS (
        SELECT (p.hour AT TIME ZONE 'UTC')::date AS d,
               sum(p.value) FILTER (WHERE p.metric IN ('tunnel_bytes_to_device', 'upload_bytes_to_devices')) AS bin,
               greatest(coalesce(sum(p.value) FILTER (WHERE p.metric IN ('tunnel_bytes_to_user', 'api_bytes_out')), 0)
                        - coalesce(sum(p.value) FILTER (WHERE p.metric = 'stream_bytes_to_user'), 0), 0) AS bout
        FROM usage_periods p
        WHERE p.hour >= (p_from::timestamp AT TIME ZONE 'UTC') AND p.hour < (p_to::timestamp AT TIME ZONE 'UTC')
          AND left(p.tenant_id, 1) <> '_'
        GROUP BY 1
    ), dv AS (
        SELECT x.day AS d, count(*) AS n FROM usage_device_days x
        WHERE x.day >= p_from AND x.day < p_to AND left(x.tenant_id, 1) <> '_'
        GROUP BY x.day
    )
    SELECT coalesce(tr.d, dv.d), coalesce(tr.bin, 0)::bigint, coalesce(tr.bout, 0)::bigint, coalesce(dv.n, 0)::bigint
    FROM tr FULL JOIN dv ON dv.d = tr.d
    ORDER BY 1;
    PERFORM set_config('rport.cross_tenant_read', coalesce(prev, ''), true);
END
$$;

-- As 1800, with out as rport_operator_usage_days: each day never below 0, the period their sum.
CREATE OR REPLACE FUNCTION rport_operator_nodes(p_from date, p_to date)
    RETURNS TABLE (node_id text, region text, peer_address text, version text, roles text[], started_at timestamptz,
                   heartbeat_at timestamptz, age_seconds double precision, n_online bigint, n_orgs bigint,
                   n_connects bigint, n_disconnects bigint, today_in bigint, today_out bigint, period_in bigint,
                   period_out bigint, metered_since date)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.cross_tenant_read', true);
BEGIN
    PERFORM rport_operator_reader();
    PERFORM set_config('rport.cross_tenant_read', 'on', true);
    RETURN QUERY
    WITH live AS (
        SELECT s.node_id AS nid, count(*) AS n, count(DISTINCT s.tenant_id) AS orgs
        FROM client_sessions s WHERE s.lease_until > now() GROUP BY s.node_id
    )
    -- per node (few), so the indexes by node serve the events and the transfer
    SELECT n.node_id, n.region, n.peer_address, n.version, n.roles, n.started_at, n.heartbeat_at,
           greatest(extract(epoch FROM now() - n.heartbeat_at), 0)::double precision,
           coalesce(live.n, 0), coalesce(live.orgs, 0), ev.c, ev.dc,
           coalesce(tr.tin, 0)::bigint, coalesce(tr.tout, 0)::bigint, coalesce(tr.pin, 0)::bigint,
           coalesce(tr.pout, 0)::bigint,
           (SELECT min(u.day) FROM usage_node_daily u WHERE u.node_id = n.node_id)
    FROM nodes n
    LEFT JOIN live ON live.nid = n.node_id
    CROSS JOIN LATERAL (
        SELECT count(*) FILTER (WHERE e.event = 'connected') AS c, count(*) FILTER (WHERE e.event = 'disconnected') AS dc
        FROM client_connection_events e WHERE e.node_id = n.node_id AND e.at > now() - interval '24 hours'
    ) ev
    CROSS JOIN LATERAL (
        SELECT sum(x.din) FILTER (WHERE x.day = p_to - 1) AS tin, sum(x.dout) FILTER (WHERE x.day = p_to - 1) AS tout,
               sum(x.din) AS pin, sum(x.dout) AS pout
        FROM (SELECT u.day,
                     sum(u.value) FILTER (WHERE u.metric IN ('tunnel_bytes_to_device', 'upload_bytes_to_devices')) AS din,
                     greatest(coalesce(sum(u.value) FILTER (WHERE u.metric IN ('tunnel_bytes_to_user', 'api_bytes_out')), 0)
                              - coalesce(sum(u.value) FILTER (WHERE u.metric = 'stream_bytes_to_user'), 0), 0) AS dout
              FROM usage_node_daily u WHERE u.node_id = n.node_id AND u.day >= p_from AND u.day < p_to
              GROUP BY u.day) x
    ) tr
    ORDER BY n.node_id;
    PERFORM set_config('rport.cross_tenant_read', coalesce(prev, ''), true);
END
$$;

-- As 1800, with out as rport_operator_usage_days.
CREATE OR REPLACE FUNCTION rport_operator_node_days(p_node text, p_from date, p_to date)
    RETURNS TABLE (day date, bytes_in bigint, bytes_out bigint, n_connects bigint, n_disconnects bigint)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.cross_tenant_read', true);
BEGIN
    PERFORM rport_operator_reader();
    PERFORM set_config('rport.cross_tenant_read', 'on', true);
    RETURN QUERY
    WITH tr AS (
        SELECT u.day AS d,
               sum(u.value) FILTER (WHERE u.metric IN ('tunnel_bytes_to_device', 'upload_bytes_to_devices')) AS bin,
               greatest(coalesce(sum(u.value) FILTER (WHERE u.metric IN ('tunnel_bytes_to_user', 'api_bytes_out')), 0)
                        - coalesce(sum(u.value) FILTER (WHERE u.metric = 'stream_bytes_to_user'), 0), 0) AS bout
        FROM usage_node_daily u WHERE u.node_id = p_node AND u.day >= p_from AND u.day < p_to
        GROUP BY u.day
    ), ev AS (
        SELECT (e.at AT TIME ZONE 'UTC')::date AS d, count(*) FILTER (WHERE e.event = 'connected') AS c,
               count(*) FILTER (WHERE e.event = 'disconnected') AS dc
        FROM client_connection_events e
        WHERE e.node_id = p_node AND e.at >= (p_from::timestamp AT TIME ZONE 'UTC') AND e.at < (p_to::timestamp AT TIME ZONE 'UTC')
        GROUP BY 1
    )
    SELECT coalesce(tr.d, ev.d), coalesce(tr.bin, 0)::bigint, coalesce(tr.bout, 0)::bigint, coalesce(ev.c, 0)::bigint,
           coalesce(ev.dc, 0)::bigint
    FROM tr FULL JOIN ev ON ev.d = tr.d
    ORDER BY 1;
    PERFORM set_config('rport.cross_tenant_read', coalesce(prev, ''), true);
END
$$;
