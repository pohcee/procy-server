-- Operator access notices: an organization's administrators learn of every way a platform operator gains access to
-- the organization's data or devices:
--
--   * a platform operator (a member of the system tenant "_system") joins it (at once, or by accepting an
--     invitation), gets more groups there, or a member of it becomes an operator;
--   * the operator API (or rportd org add-admin) adds or invites any login, operator or not (rport.access_by is set in
--     those transactions, and the invitation keeps it in invited_by), and again when such an invitation is accepted;
--   * an operator moves a device out of the organization (rport_operator_access_moved, in the move's transaction);
--   * an operator downloads the organization's export (rport_operator_access_exported, before it is handed out).
--
-- The triggers and functions below write a notice in the transaction that makes the change, so no code path can skip
-- it, and an operator who removes themselves again doesn't take it back. The API nodes send the notices
-- (operatoraccess.Worker): an audit log entry in the organization and an email to the administrators it had before
-- the change.
CREATE TABLE operator_access_notices (
    id              bigserial   PRIMARY KEY,
    tenant_id       text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    -- the login that gained access; moved, exported: the operator
    username        text        NOT NULL,
    -- joined: an operator's new membership; added: a membership the operator API made for a login that is no
    -- operator; invited: an invitation the operator API made; groups: groups added to such a membership; operator: a
    -- member became an operator; moved: an operator moved a device out of the organization; exported: an operator
    -- downloaded the organization's export
    kind            text        NOT NULL CHECK (kind IN ('joined', 'added', 'invited', 'groups', 'operator', 'moved', 'exported')),
    -- the groups the membership gained (joined, added, invited, groups) or has (operator)
    groups          text[]      NOT NULL DEFAULT '{}',
    -- groups the same transaction removed first (a rewrite of the groups that puts back the same ones gains nothing)
    removed         text[]      NOT NULL DEFAULT '{}',
    -- who invited or added the login ("operator:<login>" through the operator API)
    invited_by      text        NOT NULL DEFAULT '',
    -- who made the change, when known: the operator of rport.access_by, or the login that accepted an invitation
    actor           text        NOT NULL DEFAULT '',
    -- the operator's reason, if given (rport.access_reason, or the accepted invitation's)
    reason          text        NOT NULL DEFAULT '',
    -- moved: the device and the organization it went to
    device_id       text        NOT NULL DEFAULT '',
    device_name     text        NOT NULL DEFAULT '',
    target          text        NOT NULL DEFAULT '',
    target_name     text        NOT NULL DEFAULT '',
    -- the organization's administrators when the change was made, apart from the login (or the operator)
    recipients      text[]      NOT NULL DEFAULT '{}',
    created_at      timestamptz NOT NULL DEFAULT now(),
    txid            bigint      NOT NULL DEFAULT txid_current(),
    -- pending, dispatched (handed to the notifications queue), sent, failed, no_mail, no_recipients, no_change, or
    -- summarized (in the summary email of notice summary_of)
    state           text        NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'dispatched', 'sent', 'failed',
                                    'no_mail', 'no_recipients', 'no_change', 'summarized')),
    audited         boolean     NOT NULL DEFAULT false,
    notification_id text        NOT NULL DEFAULT '',
    tries           integer     NOT NULL DEFAULT 0,
    next_try_at     timestamptz NOT NULL DEFAULT now(),
    dispatched_at   timestamptz,
    detail          text        NOT NULL DEFAULT '',
    -- counts the claims: rport_operator_access_set takes an outcome only from the node of the latest claim
    claim           bigint      NOT NULL DEFAULT 0,
    -- summary: this notice's email sums up the older notices of its organization whose summary_of is its id
    summary         boolean     NOT NULL DEFAULT false,
    summary_of      bigint,
    UNIQUE (tenant_id, username, txid, device_id)
);
CREATE INDEX operator_access_notices_due ON operator_access_notices (next_try_at) WHERE state IN ('pending', 'dispatched');
CREATE INDEX operator_access_notices_login ON operator_access_notices (tenant_id, username, created_at);
CREATE INDEX operator_access_notices_summary ON operator_access_notices (summary_of) WHERE summary_of IS NOT NULL;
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

-- rport_operator_access_by: the operator API's "operator:<login>" of the transaction (rport.access_by), or ''.
CREATE FUNCTION rport_operator_access_by() RETURNS text
    LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT CASE WHEN s LIKE 'operator:_%' THEN s ELSE '' END
      FROM coalesce(current_setting('rport.access_by', true), '') AS s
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

-- A membership remembers that the operator API made it ("operator:<login>"), directly or by an invitation that was
-- accepted, for the member list's mark "Added by a platform operator".
ALTER TABLE users ADD COLUMN operator_added_by text NOT NULL DEFAULT '';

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

-- Before a membership is added to an organization: whether the operator API makes it.
CREATE FUNCTION rport_users_operator_added() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE v text := rport_operator_access_by();
BEGIN
    IF left(NEW.tenant_id, 1) = '_' THEN
        RETURN NEW;
    END IF;
    IF v = '' THEN
        SELECT invited_by INTO v FROM membership_invitations
         WHERE tenant_id = NEW.tenant_id AND username = NEW.username AND invited_by LIKE 'operator:_%';
    END IF;
    NEW.operator_added_by := coalesce(v, '');
    RETURN NEW;
END
$$;
CREATE TRIGGER users_operator_added
    BEFORE INSERT ON users
    FOR EACH ROW EXECUTE FUNCTION rport_users_operator_added();

-- After a membership is added: an operator joined an organization, the operator API added a login to one, or (in the
-- system tenant) a member of organizations became an operator: one notice per organization.
CREATE FUNCTION rport_operator_access_users() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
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
        SELECT invited_by, reason INTO v_by, v_inv_reason FROM membership_invitations
         WHERE tenant_id = NEW.tenant_id AND username = NEW.username;
        PERFORM set_config('rport.tenant_id', NEW.tenant_id, true);
        INSERT INTO operator_access_notices (tenant_id, username, kind, invited_by, actor, reason, recipients)
            VALUES (NEW.tenant_id, NEW.username, CASE WHEN v_operator THEN 'joined' ELSE 'added' END,
                    coalesce(nullif(v_access, ''), v_by, ''), v_actor, coalesce(nullif(v_reason, ''), v_inv_reason, ''),
                    rport_operator_access_admins(NEW.tenant_id, NEW.username))
            ON CONFLICT (tenant_id, username, txid, device_id) DO UPDATE SET kind = EXCLUDED.kind,
                invited_by = EXCLUDED.invited_by, actor = EXCLUDED.actor, reason = EXCLUDED.reason, recipients = EXCLUDED.recipients;
        PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
        RETURN NULL;
    END IF;
    IF NEW.tenant_id <> '_system' THEN
        RETURN NULL;
    END IF;
    SELECT invited_by INTO v_by FROM membership_invitations WHERE tenant_id = '_system' AND username = NEW.username;
    FOR t IN SELECT tenant_id FROM user_logins WHERE username = NEW.username AND left(tenant_id, 1) <> '_' ORDER BY tenant_id LOOP
        PERFORM set_config('rport.tenant_id', t, true);
        INSERT INTO operator_access_notices (tenant_id, username, kind, groups, invited_by, actor, reason, recipients)
            VALUES (t, NEW.username, 'operator',
                    coalesce((SELECT array_agg(group_name ORDER BY group_name) FROM user_groups
                               WHERE tenant_id = t AND username = NEW.username), '{}'),
                    coalesce(nullif(v_access, ''), v_by, ''), v_actor, v_reason, rport_operator_access_admins(t, NEW.username))
            ON CONFLICT (tenant_id, username, txid, device_id) DO NOTHING;
    END LOOP;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN NULL;
END
$$;
CREATE TRIGGER users_operator_access
    AFTER INSERT ON users
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_users();

-- After a group is added to or removed from a membership of an operator, in a transaction of the operator API, or of a
-- membership whose notice the transaction wrote: the notice of the transaction keeps the groups it gained in the end. A removal by the membership's own removal (the
-- cascade) gains nothing and is left out.
CREATE FUNCTION rport_operator_access_groups() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
    v_access text := rport_operator_access_by();
    r record;
BEGIN
    IF TG_OP = 'INSERT' THEN
        r := NEW;
    ELSE
        r := OLD;
    END IF;
    IF left(r.tenant_id, 1) = '_' THEN
        RETURN NULL;
    END IF;
    PERFORM set_config('rport.tenant_id', r.tenant_id, true);
    -- an operator's membership, a change of the operator API, or the groups of a membership whose notice this
    -- transaction wrote (an invitation of the operator API accepted)
    IF v_access = '' AND NOT rport_is_operator(r.username) AND NOT EXISTS (
            SELECT 1 FROM operator_access_notices n
             WHERE n.tenant_id = r.tenant_id AND n.username = r.username AND n.txid = txid_current() AND n.device_id = '') THEN
        PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
        RETURN NULL;
    END IF;
    IF TG_OP = 'INSERT' THEN
        INSERT INTO operator_access_notices AS n (tenant_id, username, kind, groups, actor, reason, recipients)
            VALUES (r.tenant_id, r.username, 'groups', ARRAY[r.group_name], substr(v_access, 10),
                    left(coalesce(current_setting('rport.access_reason', true), ''), 500),
                    rport_operator_access_admins(r.tenant_id, r.username))
            ON CONFLICT (tenant_id, username, txid, device_id) DO UPDATE SET
                removed = array_remove(n.removed, r.group_name),
                groups = CASE WHEN r.group_name = ANY (n.removed) THEN n.groups
                              ELSE array_append(array_remove(n.groups, r.group_name), r.group_name) END;
    ELSIF EXISTS (SELECT 1 FROM users WHERE tenant_id = r.tenant_id AND username = r.username) THEN
        INSERT INTO operator_access_notices AS n (tenant_id, username, kind, removed, actor, recipients)
            VALUES (r.tenant_id, r.username, 'groups', ARRAY[r.group_name], substr(v_access, 10),
                    rport_operator_access_admins(r.tenant_id, r.username))
            ON CONFLICT (tenant_id, username, txid, device_id) DO UPDATE SET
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

-- After the operator API invites a login (an operator inviting themselves joins at once, which the users trigger
-- tells): the administrators learn of the invitation already. A resend (no rport.access_by) tells nothing new.
CREATE FUNCTION rport_operator_access_invitations() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
BEGIN
    IF left(NEW.tenant_id, 1) = '_' OR NEW.invited_by NOT LIKE 'operator:_%' OR NEW.invited_by = 'operator:' || NEW.username
       OR (TG_OP = 'UPDATE' AND rport_operator_access_by() = '') THEN
        RETURN NULL;
    END IF;
    PERFORM set_config('rport.tenant_id', NEW.tenant_id, true);
    INSERT INTO operator_access_notices (tenant_id, username, kind, groups, invited_by, actor, reason, recipients)
        VALUES (NEW.tenant_id, NEW.username, 'invited',
                coalesce((SELECT array_agg(g ORDER BY g) FROM jsonb_array_elements_text(NEW.groups::jsonb) AS g), '{}'),
                NEW.invited_by, substr(NEW.invited_by, 10), NEW.reason, rport_operator_access_admins(NEW.tenant_id, NEW.username))
        ON CONFLICT (tenant_id, username, txid, device_id) DO NOTHING;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN NULL;
END
$$;
CREATE TRIGGER membership_invitations_operator_access
    AFTER INSERT OR UPDATE ON membership_invitations
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_invitations();

-- rport_operator_access_moved writes the notice of an operator's move of the device p_client (named p_name) from
-- p_from to p_to, in the move's transaction, after the device arrived in p_to. It returns the administrators of
-- p_from who are told. The move's own audit log entries are its audit.
CREATE FUNCTION rport_operator_access_moved(p_from text, p_client text, p_name text, p_to text, p_by text, p_reason text)
    RETURNS text[] LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
    v_recipients text[];
    v_moved boolean;
BEGIN
    IF left(p_from, 1) = '_' OR left(p_to, 1) = '_' OR p_from = p_to OR coalesce(p_by, '') = '' THEN
        RAISE EXCEPTION 'not a move between organizations' USING ERRCODE = 'invalid_parameter_value';
    END IF;
    PERFORM set_config('rport.tenant_id', p_to, true);
    SELECT EXISTS (SELECT 1 FROM client_records WHERE tenant_id = p_to AND id = p_client) INTO v_moved;
    IF NOT v_moved THEN
        RAISE EXCEPTION 'client % is not in %', p_client, p_to USING ERRCODE = 'invalid_parameter_value';
    END IF;
    PERFORM set_config('rport.tenant_id', p_from, true);
    v_recipients := rport_operator_access_admins(p_from, p_by);
    INSERT INTO operator_access_notices (tenant_id, username, kind, actor, reason, device_id, device_name, target,
                                         target_name, recipients, audited)
        VALUES (p_from, p_by, 'moved', p_by, left(coalesce(p_reason, ''), 500), p_client, left(coalesce(p_name, ''), 200), p_to,
                coalesce((SELECT name FROM tenants WHERE id = p_to), p_to), v_recipients, true);
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN v_recipients;
END
$$;

-- rport_operator_access_exported writes the notice of an operator's download of p_tenant's export, before the
-- export is handed out (no notice, no export). It returns the administrators who are told.
CREATE FUNCTION rport_operator_access_exported(p_tenant text, p_by text, p_reason text)
    RETURNS text[] LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
    v_recipients text[];
BEGIN
    IF left(p_tenant, 1) = '_' OR coalesce(p_by, '') = '' OR NOT EXISTS (SELECT 1 FROM tenants WHERE id = p_tenant) THEN
        RAISE EXCEPTION 'not an organization''s export' USING ERRCODE = 'invalid_parameter_value';
    END IF;
    PERFORM set_config('rport.tenant_id', p_tenant, true);
    v_recipients := rport_operator_access_admins(p_tenant, p_by);
    INSERT INTO operator_access_notices (tenant_id, username, kind, actor, reason, recipients)
        VALUES (p_tenant, p_by, 'exported', p_by, left(coalesce(p_reason, ''), 500), v_recipients)
        ON CONFLICT (tenant_id, username, txid, device_id) DO NOTHING;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN v_recipients;
END
$$;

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
-- holds them for p_lease, so the other nodes skip them meanwhile. Each claim counts up the notice's claim.
CREATE FUNCTION rport_operator_access_claim(p_limit integer, p_lease interval)
    RETURNS TABLE (id bigint, tenant_id text, organization_name text, username text, kind text, groups text[],
                   invited_by text, actor text, reason text, device_id text, device_name text, target text, target_name text,
                   recipients text[], created_at timestamptz, state text, audited boolean, notification_id text,
                   tries integer, dispatched_at timestamptz, claim bigint, summary boolean)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
#variable_conflict use_column
BEGIN
    PERFORM rport_operator_access_check();
    RETURN QUERY
        WITH due AS (
            SELECT d.id FROM operator_access_notices d
             WHERE d.state IN ('pending', 'dispatched') AND d.next_try_at <= clock_timestamp()
             ORDER BY d.next_try_at, d.id LIMIT p_limit FOR UPDATE SKIP LOCKED)
        UPDATE operator_access_notices n SET next_try_at = clock_timestamp() + p_lease, claim = n.claim + 1
          FROM due, tenants t
         WHERE n.id = due.id AND t.id = n.tenant_id
        RETURNING n.id, n.tenant_id, t.name, n.username, n.kind, n.groups, n.invited_by, n.actor, n.reason, n.device_id,
                  n.device_name, n.target, n.target_name, n.recipients, n.created_at, n.state, n.audited,
                  n.notification_id, n.tries, n.dispatched_at, n.claim, n.summary;
    PERFORM set_config('rport.operator_access_all', '', true);
END
$$;

-- rport_operator_access_summarize makes the claimed pending notice p_id (claim p_claim) the summary of its
-- organization's other pending notices made before p_before that nobody tried yet: they are summarized (their claim
-- counts up, so a node that holds one of them drops it), and their
-- audit entries and the one email go out with p_id. It returns p_id and the notices it sums up, oldest first;
-- nothing when p_id isn't so claimed any more. Called again it returns the same, with any further old notices while
-- p_id is pending (a dispatched p_id that is sent again sums up the same).
CREATE FUNCTION rport_operator_access_summarize(p_id bigint, p_claim bigint, p_before timestamptz)
    RETURNS TABLE (id bigint, tenant_id text, organization_name text, username text, kind text, groups text[],
                   invited_by text, actor text, reason text, device_id text, device_name text, target text, target_name text,
                   recipients text[], created_at timestamptz, state text, audited boolean, notification_id text,
                   tries integer, dispatched_at timestamptz, claim bigint, summary boolean)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
#variable_conflict use_column
DECLARE
    v_tenant text;
    v_state text;
BEGIN
    PERFORM rport_operator_access_check();
    SELECT l.tenant_id, l.state INTO v_tenant, v_state FROM operator_access_notices l
     WHERE l.id = p_id AND l.claim = p_claim AND l.state IN ('pending', 'dispatched') FOR UPDATE;
    IF NOT FOUND THEN
        PERFORM set_config('rport.operator_access_all', '', true);
        RETURN;
    END IF;
    IF v_state = 'pending' THEN
        UPDATE operator_access_notices l SET summary = true WHERE l.id = p_id;
        UPDATE operator_access_notices m SET state = 'summarized', summary_of = p_id, claim = m.claim + 1,
               detail = 'in the summary email of notice ' || p_id
         WHERE m.id IN (SELECT o.id FROM operator_access_notices o
                         WHERE o.tenant_id = v_tenant AND o.id <> p_id AND o.state = 'pending' AND NOT o.summary
                           AND o.tries = 0 AND o.created_at < p_before
                           FOR UPDATE SKIP LOCKED);
    END IF;
    RETURN QUERY
        SELECT n.id, n.tenant_id, t.name, n.username, n.kind, n.groups, n.invited_by, n.actor, n.reason, n.device_id,
               n.device_name, n.target, n.target_name, n.recipients, n.created_at, n.state, n.audited,
               n.notification_id, n.tries, n.dispatched_at, n.claim, n.summary
          FROM operator_access_notices n JOIN tenants t ON t.id = n.tenant_id
         WHERE n.id = p_id OR n.summary_of = p_id
         ORDER BY n.created_at, n.id;
    PERFORM set_config('rport.operator_access_all', '', true);
END
$$;

-- rport_operator_access_set records the outcome of a try of notice p_id by the node of claim p_claim: false (nothing
-- changed) when another node claimed it since. Only these changes are allowed: pending to pending (another try),
-- dispatched, failed, no_mail, no_recipients or no_change; dispatched to dispatched (checked again), sent, failed or
-- pending (another try). The other states are final.
CREATE FUNCTION rport_operator_access_set(p_id bigint, p_claim bigint, p_state text, p_notification_id text, p_tries integer,
                                          p_next_try timestamptz, p_dispatched_at timestamptz, p_detail text)
    RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    v_state text;
    v_claim bigint;
BEGIN
    PERFORM rport_operator_access_check();
    SELECT n.state, n.claim INTO v_state, v_claim FROM operator_access_notices n WHERE n.id = p_id FOR UPDATE;
    IF NOT FOUND OR v_claim <> p_claim THEN
        PERFORM set_config('rport.operator_access_all', '', true);
        RETURN false;
    END IF;
    IF NOT ((v_state = 'pending' AND p_state IN ('pending', 'dispatched', 'failed', 'no_mail', 'no_recipients', 'no_change'))
            OR (v_state = 'dispatched' AND p_state IN ('dispatched', 'sent', 'failed', 'pending'))) THEN
        RAISE EXCEPTION 'operator access notice %: invalid state change from % to %', p_id, v_state, p_state
            USING ERRCODE = 'check_violation';
    END IF;
    UPDATE operator_access_notices SET state = p_state, notification_id = coalesce(p_notification_id, ''),
           tries = p_tries, next_try_at = coalesce(p_next_try, clock_timestamp()), dispatched_at = p_dispatched_at,
           detail = left(coalesce(p_detail, ''), 2000)
     WHERE id = p_id;
    PERFORM set_config('rport.operator_access_all', '', true);
    RETURN true;
END
$$;

-- rport_operator_access_audit writes the notice's entry in its organization's audit log, once (false: written
-- already). It is dated when the change was made, by whoever made it when that is known.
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
        VALUES (n.tenant_id, n.created_at, coalesce(nullif(n.actor, ''), n.username), '', 'organization.operator_access',
                CASE n.kind WHEN 'joined' THEN 'join' WHEN 'added' THEN 'add' WHEN 'invited' THEN 'invite'
                            WHEN 'groups' THEN 'update' WHEN 'moved' THEN 'move' WHEN 'exported' THEN 'export'
                            ELSE 'operator' END,
                n.username, p_request);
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
                  WHERE n.tenant_id = p_tenant AND n.username = p_username AND n.kind NOT IN ('moved', 'exported')
                    AND n.created_at >= p_since
                  ORDER BY n.id DESC LIMIT 1;
    PERFORM set_config('rport.operator_access_all', '', true);
END
$$;

-- the triggers run as the owner; nothing else needs these
REVOKE EXECUTE ON FUNCTION rport_operator_access_by() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_is_operator(text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_admins(text, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_check() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_moved(text, text, text, text, text, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_exported(text, text, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_claim(integer, interval) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_summarize(bigint, bigint, timestamptz) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_set(bigint, bigint, text, text, integer, timestamptz, timestamptz, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_audit(bigint, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_latest(text, text, timestamptz) FROM PUBLIC;
