-- Operator access notices: an organization's administrators learn of every platform operator (a member of the system
-- tenant "_system") who gains access to the organization: a membership (an operator joining it themselves, or accepting
-- an invitation), more groups on a membership, or a member who becomes an operator. The triggers below write a notice
-- in the transaction that makes the change, so no code path can skip it, and an operator who removes themselves again
-- doesn't take it back. The API nodes send the notices (operatoraccess.Worker): an audit log entry in the organization
-- and an email to the administrators it had before the change.
CREATE TABLE operator_access_notices (
    id              bigserial   PRIMARY KEY,
    tenant_id       text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    -- the operator
    username        text        NOT NULL,
    -- joined: a new membership; groups: groups added to a membership; operator: a member became an operator
    kind            text        NOT NULL CHECK (kind IN ('joined', 'groups', 'operator')),
    -- the groups the membership gained (joined, groups) or has (operator)
    groups          text[]      NOT NULL DEFAULT '{}',
    -- groups the same transaction removed first (a rewrite of the groups that puts back the same ones gains nothing)
    removed         text[]      NOT NULL DEFAULT '{}',
    -- who invited the operator ("operator:<login>" through the operator API), from the accepted invitation
    invited_by      text        NOT NULL DEFAULT '',
    -- the operator's reason, if given (rport.access_reason, or the accepted invitation's)
    reason          text        NOT NULL DEFAULT '',
    -- the organization's administrators when the change was made, apart from the operator
    recipients      text[]      NOT NULL DEFAULT '{}',
    created_at      timestamptz NOT NULL DEFAULT now(),
    txid            bigint      NOT NULL DEFAULT txid_current(),
    -- pending, dispatched (handed to the notifications queue), sent, failed, no_mail, no_recipients, no_change
    state           text        NOT NULL DEFAULT 'pending',
    audited         boolean     NOT NULL DEFAULT false,
    notification_id text        NOT NULL DEFAULT '',
    tries           integer     NOT NULL DEFAULT 0,
    next_try_at     timestamptz NOT NULL DEFAULT now(),
    dispatched_at   timestamptz,
    detail          text        NOT NULL DEFAULT '',
    UNIQUE (tenant_id, username, txid)
);
CREATE INDEX operator_access_notices_due ON operator_access_notices (next_try_at) WHERE state IN ('pending', 'dispatched');
CREATE INDEX operator_access_notices_login ON operator_access_notices (tenant_id, username, created_at);
SELECT rport_enable_rls('operator_access_notices');
-- the functions below (owned by the schema owner, to which row-level security applies as well) read and write every
-- organization's notices while rport.operator_access_all is on; they turn it on only for their own statements
CREATE POLICY operator_access_functions ON operator_access_notices TO CURRENT_USER
    USING (current_setting('rport.operator_access_all', true) = 'on')
    WITH CHECK (current_setting('rport.operator_access_all', true) = 'on');

-- Written only by the triggers and functions: the application role may read its tenant's notices, nothing more. A
-- database upgraded with a plain "rportd migrate" gives the new table the default privileges an earlier "--grant-to"
-- set (writes included); they are taken back from every role but the owner (as migration 1450).
DO $$
DECLARE r record;
BEGIN
    FOR r IN SELECT DISTINCT a.grantee::regrole AS role
             FROM pg_class c, aclexplode(c.relacl) a
             WHERE c.oid = 'operator_access_notices'::regclass
               AND a.grantee <> c.relowner AND a.grantee <> 0
               AND a.privilege_type IN ('INSERT', 'UPDATE', 'DELETE', 'TRUNCATE')
    LOOP
        EXECUTE format('REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON operator_access_notices FROM %s', r.role);
    END LOOP;
END
$$;

-- An invitation keeps the reason its operator gave (rport.access_reason), for the notice when it is accepted. A
-- renewal by someone else without a reason drops the old one.
ALTER TABLE membership_invitations ADD COLUMN reason text NOT NULL DEFAULT '';
CREATE FUNCTION rport_invitation_reason() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE r text := coalesce(current_setting('rport.access_reason', true), '');
BEGIN
    IF TG_OP = 'INSERT' OR r <> '' OR NEW.invited_by IS DISTINCT FROM OLD.invited_by THEN
        NEW.reason := left(r, 500);
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER membership_invitations_reason
    BEFORE INSERT OR UPDATE ON membership_invitations
    FOR EACH ROW EXECUTE FUNCTION rport_invitation_reason();

-- rport_is_operator: the login is a member of the system tenant.
CREATE FUNCTION rport_is_operator(p_username text) RETURNS boolean
    LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT EXISTS (SELECT 1 FROM user_logins WHERE username = p_username AND tenant_id = '_system')
$$;

-- rport_operator_access_admins: the administrators of the transaction's tenant p_tenant other than p_except (row-level
-- security limits user_groups to the transaction's tenant, so the caller sets it to p_tenant).
CREATE FUNCTION rport_operator_access_admins(p_tenant text, p_except text) RETURNS text[]
    LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT coalesce(array_agg(username ORDER BY username), '{}') FROM user_groups
     WHERE tenant_id = p_tenant AND group_name = 'Administrators' AND username <> p_except
$$;

-- After a membership is added: an operator joined an organization, or (in the system tenant) a member of
-- organizations became an operator: one notice per organization.
CREATE FUNCTION rport_operator_access_users() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
    v_reason text := left(coalesce(current_setting('rport.access_reason', true), ''), 500);
    v_by text;
    v_inv_reason text;
    t text;
BEGIN
    IF left(NEW.tenant_id, 1) <> '_' THEN
        IF NOT rport_is_operator(NEW.username) THEN
            RETURN NULL;
        END IF;
        SELECT invited_by, reason INTO v_by, v_inv_reason FROM membership_invitations
         WHERE tenant_id = NEW.tenant_id AND username = NEW.username;
        PERFORM set_config('rport.tenant_id', NEW.tenant_id, true);
        INSERT INTO operator_access_notices (tenant_id, username, kind, invited_by, reason, recipients)
            VALUES (NEW.tenant_id, NEW.username, 'joined', coalesce(v_by, ''),
                    coalesce(nullif(v_reason, ''), v_inv_reason, ''), rport_operator_access_admins(NEW.tenant_id, NEW.username))
            ON CONFLICT (tenant_id, username, txid) DO UPDATE SET kind = 'joined';
        PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
        RETURN NULL;
    END IF;
    IF NEW.tenant_id <> '_system' THEN
        RETURN NULL;
    END IF;
    SELECT invited_by INTO v_by FROM membership_invitations WHERE tenant_id = '_system' AND username = NEW.username;
    FOR t IN SELECT tenant_id FROM user_logins WHERE username = NEW.username AND left(tenant_id, 1) <> '_' ORDER BY tenant_id LOOP
        PERFORM set_config('rport.tenant_id', t, true);
        INSERT INTO operator_access_notices (tenant_id, username, kind, groups, invited_by, reason, recipients)
            VALUES (t, NEW.username, 'operator',
                    coalesce((SELECT array_agg(group_name ORDER BY group_name) FROM user_groups
                               WHERE tenant_id = t AND username = NEW.username), '{}'),
                    coalesce(v_by, ''), v_reason, rport_operator_access_admins(t, NEW.username))
            ON CONFLICT (tenant_id, username, txid) DO NOTHING;
    END LOOP;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN NULL;
END
$$;
CREATE TRIGGER users_operator_access
    AFTER INSERT ON users
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_users();

-- After a group is added to or removed from an operator's membership: the notice of the transaction keeps the groups
-- it gained in the end. A removal by the membership's own removal (the cascade) gains nothing and is left out.
CREATE FUNCTION rport_operator_access_groups() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
    r record;
BEGIN
    IF TG_OP = 'INSERT' THEN
        r := NEW;
    ELSE
        r := OLD;
    END IF;
    IF left(r.tenant_id, 1) = '_' OR NOT rport_is_operator(r.username) THEN
        RETURN NULL;
    END IF;
    PERFORM set_config('rport.tenant_id', r.tenant_id, true);
    IF TG_OP = 'INSERT' THEN
        INSERT INTO operator_access_notices AS n (tenant_id, username, kind, groups, reason, recipients)
            VALUES (r.tenant_id, r.username, 'groups', ARRAY[r.group_name],
                    left(coalesce(current_setting('rport.access_reason', true), ''), 500),
                    rport_operator_access_admins(r.tenant_id, r.username))
            ON CONFLICT (tenant_id, username, txid) DO UPDATE SET
                removed = array_remove(n.removed, r.group_name),
                groups = CASE WHEN r.group_name = ANY (n.removed) THEN n.groups
                              ELSE array_append(array_remove(n.groups, r.group_name), r.group_name) END;
    ELSIF EXISTS (SELECT 1 FROM users WHERE tenant_id = r.tenant_id AND username = r.username) THEN
        INSERT INTO operator_access_notices AS n (tenant_id, username, kind, removed, recipients)
            VALUES (r.tenant_id, r.username, 'groups', ARRAY[r.group_name], rport_operator_access_admins(r.tenant_id, r.username))
            ON CONFLICT (tenant_id, username, txid) DO UPDATE SET
                groups = array_remove(n.groups, r.group_name),
                removed = CASE WHEN r.group_name = ANY (n.groups) THEN n.removed
                               ELSE array_append(array_remove(n.removed, r.group_name), r.group_name) END;
    END IF;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN NULL;
END
$$;
CREATE TRIGGER user_groups_operator_access
    AFTER INSERT OR DELETE ON user_groups
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_groups();

-- The sending functions run in a transaction of the system tenant (the API nodes' worker) and see every
-- organization's notices.
CREATE FUNCTION rport_operator_access_check() RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF current_setting('rport.tenant_id', true) IS DISTINCT FROM '_system' THEN
        RAISE EXCEPTION 'operator access notices are sent only from the system tenant' USING ERRCODE = 'insufficient_privilege';
    END IF;
    PERFORM set_config('rport.operator_access_all', 'on', true);
END
$$;

-- rport_operator_access_claim returns up to p_limit due notices (pending, or dispatched and due for a check) and
-- holds them for p_lease, so the other nodes skip them meanwhile.
CREATE FUNCTION rport_operator_access_claim(p_limit integer, p_lease interval)
    RETURNS TABLE (id bigint, tenant_id text, organization_name text, username text, kind text, groups text[],
                   invited_by text, reason text, recipients text[], created_at timestamptz, state text, audited boolean,
                   notification_id text, tries integer, dispatched_at timestamptz)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
#variable_conflict use_column
BEGIN
    PERFORM rport_operator_access_check();
    RETURN QUERY
        WITH due AS (
            SELECT d.id FROM operator_access_notices d
             WHERE d.state IN ('pending', 'dispatched') AND d.next_try_at <= clock_timestamp()
             ORDER BY d.next_try_at, d.id LIMIT p_limit FOR UPDATE SKIP LOCKED)
        UPDATE operator_access_notices n SET next_try_at = clock_timestamp() + p_lease
          FROM due, tenants t
         WHERE n.id = due.id AND t.id = n.tenant_id
        RETURNING n.id, n.tenant_id, t.name, n.username, n.kind, n.groups, n.invited_by, n.reason, n.recipients,
                  n.created_at, n.state, n.audited, n.notification_id, n.tries, n.dispatched_at;
    PERFORM set_config('rport.operator_access_all', '', true);
END
$$;

-- rport_operator_access_set records the outcome of a try.
CREATE FUNCTION rport_operator_access_set(p_id bigint, p_state text, p_notification_id text, p_tries integer,
                                          p_next_try timestamptz, p_dispatched_at timestamptz, p_detail text)
    RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
    PERFORM rport_operator_access_check();
    IF p_state NOT IN ('pending', 'dispatched', 'sent', 'failed', 'no_mail', 'no_recipients', 'no_change') THEN
        RAISE EXCEPTION 'invalid state %', p_state USING ERRCODE = 'check_violation';
    END IF;
    UPDATE operator_access_notices SET state = p_state, notification_id = coalesce(p_notification_id, ''),
           tries = p_tries, next_try_at = coalesce(p_next_try, clock_timestamp()), dispatched_at = p_dispatched_at,
           detail = left(coalesce(p_detail, ''), 2000)
     WHERE id = p_id;
    PERFORM set_config('rport.operator_access_all', '', true);
END
$$;

-- rport_operator_access_audit writes the notice's entry in its organization's audit log, once (false: written
-- already). It is dated when the change was made.
CREATE FUNCTION rport_operator_access_audit(p_id bigint, p_request text) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    n operator_access_notices;
BEGIN
    PERFORM rport_operator_access_check();
    SELECT * INTO n FROM operator_access_notices WHERE id = p_id FOR UPDATE;
    IF NOT FOUND OR n.audited THEN
        PERFORM set_config('rport.operator_access_all', '', true);
        RETURN false;
    END IF;
    PERFORM set_config('rport.tenant_id', n.tenant_id, true);
    INSERT INTO auditlog (tenant_id, timestamp, username, remote_ip, application, action, affected_id, request)
        VALUES (n.tenant_id, n.created_at, n.username, '', 'organization.operator_access',
                CASE n.kind WHEN 'joined' THEN 'join' WHEN 'groups' THEN 'update' ELSE 'operator' END, n.username, p_request);
    PERFORM set_config('rport.tenant_id', '_system', true);
    UPDATE operator_access_notices SET audited = true WHERE id = p_id;
    PERFORM set_config('rport.operator_access_all', '', true);
    RETURN true;
END
$$;

-- rport_operator_access_latest returns the newest notice about p_username in p_tenant made at or after p_since (the
-- operator API's answer).
CREATE FUNCTION rport_operator_access_latest(p_tenant text, p_username text, p_since timestamptz)
    RETURNS TABLE (id bigint, kind text, groups text[], recipients text[], state text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
#variable_conflict use_column
BEGIN
    PERFORM rport_operator_access_check();
    RETURN QUERY SELECT n.id, n.kind, n.groups, n.recipients, n.state FROM operator_access_notices n
                  WHERE n.tenant_id = p_tenant AND n.username = p_username AND n.created_at >= p_since
                  ORDER BY n.id DESC LIMIT 1;
    PERFORM set_config('rport.operator_access_all', '', true);
END
$$;

-- the triggers run as the owner; nothing else needs these
REVOKE EXECUTE ON FUNCTION rport_is_operator(text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_admins(text, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_check() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_claim(integer, interval) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_set(bigint, text, text, integer, timestamptz, timestamptz, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_audit(bigint, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_latest(text, text, timestamptz) FROM PUBLIC;
