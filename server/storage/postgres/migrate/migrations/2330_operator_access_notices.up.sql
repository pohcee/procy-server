-- Operator access notices: an organization's administrators learn of every way a platform operator gains access to
-- the organization's data or devices:
--
--   * a platform operator (a member of the system tenant "_system") joins it (at once, or by accepting an
--     invitation), gets more groups there, or a member of it becomes an operator;
--   * the operator API (or rportd org add-admin) adds or invites any login, operator or not (rport.access_by is set in
--     those transactions, and the invitation keeps it in invited_by), and again when such an invitation is accepted;
--   * an operator moves a device out of the organization, or into it (rport_operator_access_moved, in the move's
--     transaction; the organization it came from isn't named to the one it went to);
--   * an operator downloads the organization's export (rport_operator_access_exported, before it is handed out);
--   * the operator API (rportd org remove-admin) removes a member: the member is told with the remaining
--     administrators, and while an organization has no other administrator with an email address, its notices go to
--     the administrators an operator removed or demoted in the last 30 days (so removing them first doesn't silence
--     the rest);
--   * an operator changes how another member signs in (kind account): their login (a rename), password, second
--     factor or where its codes go, sign-in method, linked sign-in identities, API tokens or SSH keys. The member is
--     told with the administrators (a renamed one at their original and their new address). Only what changed is
--     kept, never a secret.
--
-- Administrators an operator pushed out (removed, demoted or renamed away) in the last 30 days keep getting the
-- organization's notices while no independent administrator is left (rport_operator_access_admins), so pushing them
-- out first doesn't silence what follows.
--
-- The operator API's transactions carry rport.access_by. So do a platform operator's membership changes inside an
-- organization through the ordinary user API (a session switched into it, or its API token): the server sets it
-- for them.
--
-- What the operator API does is known only from its transactions (rport.access_by), never from what a login or an
-- invitation's invited_by reads.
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
    -- member became an operator; moved: an operator moved a device out of the organization; moved_in: an operator
    -- moved a device into it; exported: an operator downloaded the organization's export; removed: the operator API
    -- removed the member; account: an operator changed how the member signs in
    kind            text        NOT NULL CHECK (kind IN ('joined', 'added', 'invited', 'groups', 'operator', 'moved',
                                    'moved_in', 'exported', 'removed', 'account')),
    -- the groups the membership gained (joined, added, invited, groups), has (operator, account) or had (removed)
    groups          text[]      NOT NULL DEFAULT '{}',
    -- account: what changed, in the order it changed: login, password, second_factor, second_factor_address,
    -- sign_in_method, identity, token, ssh_key
    changes         text[]      NOT NULL DEFAULT '{}',
    -- account: the login before the transaction renamed it ('' when it didn't), and the one before the operator
    -- renames of the last 30 days (a chain of renames: the first, not the ones in between)
    old_login       text        NOT NULL DEFAULT '',
    original_login  text        NOT NULL DEFAULT '',
    -- account: the rename pushed an administrator out (they were one, or an operator demoted them in the last 30 days)
    admin_out       boolean     NOT NULL DEFAULT false,
    -- an account notice is apart from the other notice of the same login and transaction
    account         boolean     GENERATED ALWAYS AS (kind = 'account') STORED,
    -- groups the same transaction removed first (a rewrite of the groups that puts back the same ones gains nothing)
    removed         text[]      NOT NULL DEFAULT '{}',
    -- who invited or added the login: "operator:<login>" through the operator API, "member:<login>" for an invitation
    -- of a member whose login starts with "operator:"
    invited_by      text        NOT NULL DEFAULT '',
    -- who made the change, when known: the operator of rport.access_by, or the login that accepted an invitation
    actor           text        NOT NULL DEFAULT '',
    -- the operator's reason, if given (rport.access_reason, or the accepted invitation's)
    reason          text        NOT NULL DEFAULT '',
    -- moved, moved_in: the device; moved: the organization it went to (moved_in: none, the source isn't named)
    device_id       text        NOT NULL DEFAULT '',
    device_name     text        NOT NULL DEFAULT '',
    target          text        NOT NULL DEFAULT '',
    target_name     text        NOT NULL DEFAULT '',
    -- the organization's administrators when the change was made, apart from the login (or the operator); removed:
    -- and the login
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
    -- summary: whom it goes to (the administrators when it was summed up, and those its notices removed)
    summary_to      text[]      NOT NULL DEFAULT '{}',
    UNIQUE (tenant_id, username, txid, device_id, account)
);
CREATE INDEX operator_access_notices_due ON operator_access_notices (next_try_at) WHERE state IN ('pending', 'dispatched');
CREATE INDEX operator_access_notices_login ON operator_access_notices (tenant_id, username, created_at);
CREATE INDEX operator_access_notices_summary ON operator_access_notices (summary_of) WHERE summary_of IS NOT NULL;
CREATE INDEX operator_access_notices_tx ON operator_access_notices (tenant_id, txid);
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
-- renewal by someone else without a reason drops the old one. operator_by is the operator API's "operator:<login>"
-- when its transaction made the invitation (rport.access_by), kept by later changes outside the operator API;
-- invited_by is only what the inviter's login reads. Invitations from before this migration have no transaction to
-- go by: those whose invited_by reads "operator:..." count as the operator API's (only released versions wrote them).
ALTER TABLE membership_invitations ADD COLUMN reason text NOT NULL DEFAULT '';
ALTER TABLE membership_invitations ADD COLUMN operator_by text NOT NULL DEFAULT '';
UPDATE membership_invitations SET operator_by = invited_by WHERE invited_by LIKE 'operator:_%';
CREATE FUNCTION rport_invitation_reason() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    r text := coalesce(current_setting('rport.access_reason', true), '');
    v text := rport_operator_access_by();
BEGIN
    IF TG_OP = 'INSERT' OR r <> '' OR NEW.invited_by IS DISTINCT FROM OLD.invited_by THEN
        NEW.reason := left(r, 500);
    END IF;
    IF v <> '' THEN
        NEW.operator_by := v;
    ELSIF TG_OP = 'INSERT' THEN
        NEW.operator_by := '';
    ELSE
        NEW.operator_by := OLD.operator_by;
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

-- rport_operator_access_original: the login p_login of p_tenant had before the operator renames of the last 30 days
-- (the first of a chain), else p_login.
CREATE FUNCTION rport_operator_access_original(p_tenant text, p_login text) RETURNS text
    LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT coalesce((SELECT n.original_login FROM operator_access_notices n
                      WHERE n.tenant_id = p_tenant AND n.kind = 'account' AND n.username = p_login AND n.original_login <> ''
                        AND n.created_at > now() - interval '30 days'
                      ORDER BY n.id DESC LIMIT 1), p_login)
$$;

-- rport_operator_access_outs: the administrators an operator pushed out of p_tenant in the last 30 days, by the
-- notice that did (removed; demoted, not by themselves; renamed away, by their original login).
CREATE FUNCTION rport_operator_access_outs(p_tenant text) RETURNS TABLE (id bigint, login text)
    LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT n.id, CASE WHEN n.kind = 'account' THEN n.original_login ELSE rport_operator_access_original(p_tenant, n.username) END
      FROM operator_access_notices n
     WHERE n.tenant_id = p_tenant AND n.created_at > now() - interval '30 days'
       AND ((n.kind = 'removed' AND 'Administrators' = ANY (n.groups) AND n.actor <> '')
            OR (n.kind = 'groups' AND 'Administrators' = ANY (n.removed) AND n.actor <> '' AND n.actor <> n.username)
            OR (n.kind = 'account' AND n.admin_out AND n.original_login <> ''))
$$;

-- rport_operator_access_admins: whom a notice of p_tenant goes to: its administrators other than p_except and the
-- operator of the transaction (rport.access_by); and, while no independent administrator is left, the
-- administrators an operator pushed out in the last 30 days (rport_operator_access_outs). An independent
-- administrator is a current one (not p_except, whom the change is about) with an email login who is no operator, whom no operator added or renamed in those
-- 30 days, and who was an administrator already at the first of those push-outs (its notice went to them). With one
-- left, the pushed-out don't hear of what follows (an organization may ask an operator to remove a former employee);
-- the notice of their own removal, demotion or rename still goes to them. Row-level security limits user_groups to
-- the transaction's tenant, so the caller sets it to p_tenant.
CREATE FUNCTION rport_operator_access_admins(p_tenant text, p_except text) RETURNS text[]
    LANGUAGE plpgsql STABLE SET search_path = public, pg_temp AS $$
DECLARE
    a text[];
    -- the operator making the change (a member, when they work inside the organization) isn't told of it
    v_actor text := substr(rport_operator_access_by(), 10);
    v_first bigint;
    v_first_to text[];
BEGIN
    SELECT coalesce(array_agg(username ORDER BY username), '{}') INTO a FROM user_groups
     WHERE tenant_id = p_tenant AND group_name = 'Administrators' AND username <> p_except AND username <> v_actor;
    SELECT min(o.id) INTO v_first FROM rport_operator_access_outs(p_tenant) o;
    IF v_first IS NULL THEN
        RETURN a;
    END IF;
    SELECT n.recipients INTO v_first_to FROM operator_access_notices n WHERE n.id = v_first;
    IF EXISTS (SELECT 1 FROM user_groups g JOIN users u ON u.tenant_id = g.tenant_id AND u.username = g.username
                WHERE g.tenant_id = p_tenant AND g.group_name = 'Administrators' AND g.username LIKE '%_@_%'
                  AND g.username <> p_except AND u.operator_added_by = '' AND NOT rport_is_operator(g.username)
                  AND g.username = ANY (v_first_to)
                  AND NOT EXISTS (SELECT 1 FROM operator_access_notices r
                                   WHERE r.tenant_id = p_tenant AND r.kind = 'account' AND r.old_login <> ''
                                     AND r.username = g.username AND r.created_at > now() - interval '30 days')) THEN
        RETURN a;
    END IF;
    RETURN a || coalesce((SELECT array_agg(DISTINCT o.login ORDER BY o.login) FROM rport_operator_access_outs(p_tenant) o
                           WHERE o.login <> p_except AND o.login <> v_actor AND NOT o.login = ANY (a)), '{}');
END
$$;

-- rport_operator_access_inviter: who made the invitation i, as a notice names it: the operator API's
-- "operator:<login>", or the inviter's login (prefixed "member:" when it would read like the operator API's).
CREATE FUNCTION rport_operator_access_inviter(i membership_invitations) RETURNS text
    LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT CASE WHEN i.operator_by <> '' THEN i.operator_by
                WHEN i.invited_by LIKE 'operator:%' THEN 'member:' || i.invited_by
                ELSE i.invited_by END
$$;

-- Before a membership is added to an organization: whether the operator API makes it.
CREATE FUNCTION rport_users_operator_added() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE v text := rport_operator_access_by();
BEGIN
    IF left(NEW.tenant_id, 1) = '_' THEN
        RETURN NEW;
    END IF;
    IF v = '' THEN
        SELECT operator_by INTO v FROM membership_invitations
         WHERE tenant_id = NEW.tenant_id AND username = NEW.username AND operator_by <> '';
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
    v_demoted boolean;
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
CREATE TRIGGER user_groups_operator_access
    AFTER INSERT OR DELETE ON user_groups
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_groups();

-- After the operator API invites a login (an operator inviting themselves joins at once, which the users trigger
-- tells): the administrators learn of the invitation already. A resend of an invitation that is the operator API's
-- already tells nothing new.
CREATE FUNCTION rport_operator_access_invitations() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
BEGIN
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
CREATE TRIGGER membership_invitations_operator_access
    AFTER INSERT OR UPDATE ON membership_invitations
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_invitations();

-- Before the operator API removes a member of an organization (rportd org remove-admin): the member and the
-- remaining administrators are told, and the removal counts for rport_operator_access_admins' fallback.
CREATE FUNCTION rport_operator_access_removed() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
    v_access text := rport_operator_access_by();
    v_groups text[];
BEGIN
    -- an operator leaving gives up access: nothing to tell
    IF v_access = '' OR left(OLD.tenant_id, 1) = '_' OR OLD.username = substr(v_access, 10) THEN
        RETURN OLD;
    END IF;
    PERFORM set_config('rport.tenant_id', OLD.tenant_id, true);
    SELECT coalesce(array_agg(group_name ORDER BY group_name), '{}') INTO v_groups FROM user_groups
     WHERE tenant_id = OLD.tenant_id AND username = OLD.username;
    INSERT INTO operator_access_notices (tenant_id, username, kind, groups, actor, reason, recipients)
        VALUES (OLD.tenant_id, OLD.username, 'removed', v_groups, substr(v_access, 10),
                left(coalesce(current_setting('rport.access_reason', true), ''), 500),
                rport_operator_access_union(rport_operator_access_admins(OLD.tenant_id, OLD.username),
                    ARRAY[OLD.username, rport_operator_access_original(OLD.tenant_id, OLD.username)]))
        ON CONFLICT (tenant_id, username, txid, device_id, account) DO NOTHING;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN OLD;
END
$$;
CREATE TRIGGER users_operator_access_removed
    BEFORE DELETE ON users
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_removed();

-- rport_operator_access_moved writes the notices of an operator's move of the device p_client (named p_name) from
-- p_from to p_to, in the move's transaction, after the device arrived in p_to: to p_from's administrators (moved,
-- naming p_to) and to p_to's (moved_in, not naming p_from). It returns the administrators of p_from who are told. The
-- move's own audit log entries are its audit.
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
    PERFORM set_config('rport.tenant_id', p_to, true);
    INSERT INTO operator_access_notices (tenant_id, username, kind, actor, reason, device_id, device_name, recipients, audited)
        VALUES (p_to, p_by, 'moved_in', p_by, left(coalesce(p_reason, ''), 500), p_client, left(coalesce(p_name, ''), 200),
                rport_operator_access_admins(p_to, p_by), true);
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
        ON CONFLICT (tenant_id, username, txid, device_id, account) DO NOTHING;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN v_recipients;
END
$$;

-- rport_operator_access_union: a, then what of b isn't in it, in order, without repeats.
CREATE FUNCTION rport_operator_access_union(a text[], b text[]) RETURNS text[]
    LANGUAGE sql IMMUTABLE SET search_path = public, pg_temp AS $$
    SELECT coalesce(array_agg(x ORDER BY o), '{}')
      FROM (SELECT x, min(o) AS o FROM unnest(coalesce(a, '{}') || coalesce(b, '{}')) WITH ORDINALITY AS u(x, o) GROUP BY x) AS d
$$;

-- rport_operator_access_account writes (or adds to) the notice of the transaction's operator (rport.access_by)
-- changing how the member p_username of p_tenant signs in: p_changes; p_old is the login before a rename (else '').
-- It goes to the member (at both logins) and the administrators. Nothing without rport.access_by, in a system
-- tenant, for the operator's own login, or for a login that is no member there (any more: a removal tells of itself).
CREATE FUNCTION rport_operator_access_account(p_tenant text, p_username text, p_changes text[], p_old text)
    RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
    v_access text := rport_operator_access_by();
    v_actor text := substr(rport_operator_access_by(), 10);
    v_old text := coalesce(p_old, '');
    v_groups text[];
    v_to text[];
    v_was text[] := '{}';
    v_was_out boolean;
    v_was_old text := '';
    v_original text := '';
    v_admin_out boolean := false;
BEGIN
    IF v_access = '' OR coalesce(p_tenant, '') = '' OR left(p_tenant, 1) = '_' OR p_username = v_actor OR v_old = v_actor THEN
        RETURN;
    END IF;
    PERFORM set_config('rport.tenant_id', p_tenant, true);
    IF NOT EXISTS (SELECT 1 FROM users WHERE tenant_id = p_tenant AND username IN (p_username, v_old)) THEN
        PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
        RETURN;
    END IF;
    SELECT coalesce(array_agg(DISTINCT group_name ORDER BY group_name), '{}') INTO v_groups FROM user_groups
     WHERE tenant_id = p_tenant AND username IN (p_username, v_old);
    -- a rename: the old login is whom the change is about (still in user_groups), not someone left
    v_to := rport_operator_access_admins(p_tenant, CASE WHEN v_old <> '' THEN v_old ELSE p_username END);
    IF v_old <> '' THEN
        -- a rename: the original login is told, not the ones in between (the operator's own, or a stranger's typo)
        v_original := rport_operator_access_original(p_tenant, v_old);
        -- they count as an administrator pushed out if they are one, or an operator demoted them in the last 30 days
        v_admin_out := 'Administrators' = ANY (v_groups) OR EXISTS (
            SELECT 1 FROM operator_access_notices d
             WHERE d.tenant_id = p_tenant AND d.kind = 'groups' AND d.username = v_old AND 'Administrators' = ANY (d.removed)
               AND d.actor <> '' AND d.actor <> d.username AND d.created_at > now() - interval '30 days');
        -- what the transaction changed under the old login goes with it
        DELETE FROM operator_access_notices n
         WHERE n.tenant_id = p_tenant AND n.username = v_old AND n.txid = txid_current() AND n.device_id = '' AND n.account
        RETURNING n.changes, n.old_login, n.admin_out INTO v_was, v_was_old, v_was_out;
        v_admin_out := v_admin_out OR coalesce(v_was_out, false);
        v_to := array_remove(v_to, v_original) || v_original;
    END IF;
    INSERT INTO operator_access_notices AS n (tenant_id, username, kind, groups, changes, old_login, original_login, admin_out,
                                              actor, reason, recipients)
        VALUES (p_tenant, p_username, 'account', v_groups, rport_operator_access_union(v_was, p_changes),
                coalesce(nullif(v_was_old, ''), v_old), v_original, v_admin_out, v_actor,
                left(coalesce(current_setting('rport.access_reason', true), ''), 500),
                rport_operator_access_union(v_to, ARRAY[p_username]))
        ON CONFLICT (tenant_id, username, txid, device_id, account) DO UPDATE SET
            changes = rport_operator_access_union(n.changes, EXCLUDED.changes),
            old_login = CASE WHEN n.old_login = '' THEN EXCLUDED.old_login ELSE n.old_login END,
            original_login = CASE WHEN n.original_login = '' THEN EXCLUDED.original_login ELSE n.original_login END,
            admin_out = n.admin_out OR EXCLUDED.admin_out,
            groups = EXCLUDED.groups,
            recipients = rport_operator_access_union(n.recipients, EXCLUDED.recipients);
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

-- An account's login, password, second factor or where its codes go changed (the account is the transaction
-- tenant's member's: the user store changes it only through a membership there).
CREATE FUNCTION rport_operator_access_accounts() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    c text[] := '{}';
BEGIN
    IF rport_operator_access_by() = '' THEN
        RETURN NULL;
    END IF;
    IF NEW.username IS DISTINCT FROM OLD.username THEN
        c := c || 'login'::text;
    END IF;
    IF NEW.password IS DISTINCT FROM OLD.password THEN
        c := c || 'password'::text;
    END IF;
    IF NEW.totp_secret IS DISTINCT FROM OLD.totp_secret THEN
        c := c || 'second_factor'::text;
    END IF;
    IF NEW.two_fa_send_to IS DISTINCT FROM OLD.two_fa_send_to THEN
        c := c || 'second_factor_address'::text;
    END IF;
    IF c <> '{}' THEN
        PERFORM rport_operator_access_account(current_setting('rport.tenant_id', true), NEW.username, c,
                                              CASE WHEN NEW.username IS DISTINCT FROM OLD.username THEN OLD.username ELSE '' END);
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER accounts_operator_access
    AFTER UPDATE ON accounts
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_accounts();

-- A member's sign-in method (users.sign_in) changed.
CREATE FUNCTION rport_operator_access_sign_in() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
    IF NEW.sign_in IS DISTINCT FROM OLD.sign_in AND rport_operator_access_by() <> '' THEN
        PERFORM rport_operator_access_account(NEW.tenant_id, NEW.username, ARRAY['sign_in_method'], '');
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER users_operator_access_sign_in
    AFTER UPDATE OF sign_in ON users
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_sign_in();

-- A sign-in identity (Google, Microsoft, …) was unpinned from an account.
CREATE FUNCTION rport_operator_access_identities() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
    IF rport_operator_access_by() <> '' THEN
        PERFORM rport_operator_access_account(current_setting('rport.tenant_id', true), OLD.username, ARRAY['identity'], '');
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER account_identities_operator_access
    AFTER DELETE ON account_identities
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_identities();

-- An API token was made, extended or revoked (a service account's: a person's tokens are their own).
CREATE FUNCTION rport_operator_access_tokens() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    r record;
BEGIN
    IF rport_operator_access_by() = '' THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        r := OLD;
    ELSE
        r := NEW;
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.token IS NOT DISTINCT FROM OLD.token AND NEW.expires_at IS NOT DISTINCT FROM OLD.expires_at
       AND NEW.scope IS NOT DISTINCT FROM OLD.scope THEN
        RETURN NULL;
    END IF;
    PERFORM rport_operator_access_account(r.tenant_id, r.username, ARRAY['token'], '');
    RETURN NULL;
END
$$;
CREATE TRIGGER api_tokens_operator_access
    AFTER INSERT OR UPDATE OR DELETE ON api_tokens
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_tokens();

-- A member's SSH key was added or deleted.
CREATE FUNCTION rport_operator_access_ssh_keys() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    r record;
BEGIN
    IF rport_operator_access_by() = '' THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        r := OLD;
    ELSE
        r := NEW;
    END IF;
    PERFORM rport_operator_access_account(r.tenant_id, r.username, ARRAY['ssh_key'], '');
    RETURN NULL;
END
$$;
CREATE TRIGGER user_ssh_keys_operator_access
    AFTER INSERT OR DELETE ON user_ssh_keys
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_ssh_keys();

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

-- rport_operator_access_claim returns up to p_limit due notices (pending, or dispatched and due for a check), and the
-- other untried pending notices of their transactions (for one email, rport_operator_access_gather), and holds them
-- for p_lease, so the other nodes skip them meanwhile. Each claim counts up the notice's claim.
CREATE FUNCTION rport_operator_access_claim(p_limit integer, p_lease interval)
    RETURNS TABLE (id bigint, tenant_id text, organization_name text, username text, kind text, groups text[],
                   invited_by text, actor text, reason text, device_id text, device_name text, target text, target_name text,
                   recipients text[], created_at timestamptz, state text, audited boolean, notification_id text,
                   tries integer, dispatched_at timestamptz, claim bigint, summary boolean, summary_to text[], removed text[],
                   txid bigint, changes text[], old_login text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
#variable_conflict use_column
BEGIN
    PERFORM rport_operator_access_check();
    RETURN QUERY
        WITH due AS (
            SELECT d.id FROM operator_access_notices d
             WHERE d.state IN ('pending', 'dispatched') AND d.next_try_at <= clock_timestamp()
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

-- rport_operator_access_summarize makes the claimed pending notice p_id (claim p_claim) the summary of its
-- organization's other pending notices made before p_before that nobody tried yet: they are summarized (their claim
-- counts up, so a node that holds one of them drops it), and their
-- audit entries and the one email go out with p_id, to summary_to: the organization's administrators now (not the
-- logins the notices are about) and the members its notices removed. It returns p_id and the notices it sums up, oldest first;
-- nothing when p_id isn't so claimed any more. Called again (another try, or of a notice that is already the email of
-- its transaction, rport_operator_access_gather) it returns the same.
CREATE FUNCTION rport_operator_access_summarize(p_id bigint, p_claim bigint, p_before timestamptz)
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
        v_to := rport_operator_access_admins(v_tenant, '');
        PERFORM set_config('rport.tenant_id', '_system', true);
        SELECT coalesce(array_agg(x ORDER BY x), '{}') INTO v_to FROM (
            SELECT unnest(v_to) AS x
            EXCEPT SELECT o.username FROM operator_access_notices o WHERE (o.id = p_id OR o.summary_of = p_id) AND o.kind <> 'removed'
            UNION SELECT o.username FROM operator_access_notices o WHERE (o.id = p_id OR o.summary_of = p_id) AND o.kind = 'removed') AS r;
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

-- rport_operator_access_gather makes the claimed untried pending notice p_id (claim p_claim) the one email of the
-- notices p_ids (claims p_claims) of its transaction that are still untried and pending: they are summarized into it,
-- to all of their recipients (each administrator gets one email for the transaction). Every recipient sees every
-- change of the transaction: a route that changes several members in one transaction and tells a member of their
-- own change must not have its notices gathered, or that member sees the others' changes. It returns p_id and those,
-- oldest first; only p_id when none is left (it stays a notice of its own); nothing when p_id isn't so claimed.
CREATE FUNCTION rport_operator_access_gather(p_id bigint, p_claim bigint, p_ids bigint[], p_claims bigint[])
    RETURNS TABLE (id bigint, tenant_id text, organization_name text, username text, kind text, groups text[],
                   invited_by text, actor text, reason text, device_id text, device_name text, target text, target_name text,
                   recipients text[], created_at timestamptz, state text, audited boolean, notification_id text,
                   tries integer, dispatched_at timestamptz, claim bigint, summary boolean, summary_to text[], removed text[],
                   txid bigint, changes text[], old_login text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
#variable_conflict use_column
DECLARE
    v_tenant text;
    v_txid bigint;
BEGIN
    PERFORM rport_operator_access_check();
    SELECT l.tenant_id, l.txid INTO v_tenant, v_txid FROM operator_access_notices l
     WHERE l.id = p_id AND l.claim = p_claim AND l.state = 'pending' AND l.tries = 0 AND NOT l.summary FOR UPDATE;
    IF NOT FOUND THEN
        PERFORM set_config('rport.operator_access_all', '', true);
        RETURN;
    END IF;
    UPDATE operator_access_notices m SET state = 'summarized', summary_of = p_id, claim = m.claim + 1,
           detail = 'in the email of notice ' || p_id
     WHERE m.id IN (SELECT o.id FROM operator_access_notices o
                     JOIN unnest(p_ids, p_claims) AS c(cid, cclaim) ON c.cid = o.id AND c.cclaim = o.claim
                     WHERE o.tenant_id = v_tenant AND o.txid = v_txid AND o.id <> p_id AND o.state = 'pending'
                       AND o.tries = 0 AND NOT o.summary
                       FOR UPDATE OF o SKIP LOCKED);
    IF FOUND THEN
        UPDATE operator_access_notices l SET summary = true,
               summary_to = (SELECT coalesce(array_agg(DISTINCT x ORDER BY x), '{}')
                               FROM operator_access_notices o, unnest(o.recipients) AS x
                              WHERE o.id = p_id OR o.summary_of = p_id)
         WHERE l.id = p_id;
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

-- rport_operator_access_set records the outcome of a try of notice p_id by the node of claim p_claim: false (nothing
-- changed) when another node claimed it since. Only these changes are allowed: pending to pending (another try),
-- dispatched, failed, no_mail, no_recipients, or no_change (only a groups notice that gained no group, and lost
-- none an operator took away); dispatched to
-- dispatched (checked again), sent, failed or
-- pending (another try). The other states are final.
CREATE FUNCTION rport_operator_access_set(p_id bigint, p_claim bigint, p_state text, p_notification_id text, p_tries integer,
                                          p_next_try timestamptz, p_dispatched_at timestamptz, p_detail text)
    RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    v_state text;
    v_claim bigint;
    v_kind text;
    v_groups text[];
    v_removed text[];
    v_actor text;
BEGIN
    PERFORM rport_operator_access_check();
    SELECT n.state, n.claim, n.kind, n.groups, n.removed, n.actor INTO v_state, v_claim, v_kind, v_groups, v_removed, v_actor
      FROM operator_access_notices n
     WHERE n.id = p_id FOR UPDATE;
    IF NOT FOUND OR v_claim <> p_claim THEN
        PERFORM set_config('rport.operator_access_all', '', true);
        RETURN false;
    END IF;
    IF NOT ((v_state = 'pending' AND p_state IN ('pending', 'dispatched', 'failed', 'no_mail', 'no_recipients'))
            OR (v_state = 'pending' AND p_state = 'no_change' AND v_kind = 'groups' AND v_groups = '{}'
                AND (v_removed = '{}' OR v_actor = ''))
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
                            WHEN 'groups' THEN 'update' WHEN 'moved' THEN 'move' WHEN 'moved_in' THEN 'move'
                            WHEN 'exported' THEN 'export' WHEN 'removed' THEN 'remove' WHEN 'account' THEN 'sign_in'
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
                  WHERE n.tenant_id = p_tenant AND n.username = p_username AND n.kind NOT IN ('moved', 'moved_in', 'exported', 'removed', 'account')
                    AND n.created_at >= p_since
                  ORDER BY n.id DESC LIMIT 1;
    PERFORM set_config('rport.operator_access_all', '', true);
END
$$;

-- the triggers run as the owner; nothing else needs these
REVOKE EXECUTE ON FUNCTION rport_operator_access_by() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_is_operator(text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_admins(text, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_original(text, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_outs(text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_inviter(membership_invitations) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_check() FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_union(text[], text[]) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_account(text, text, text[], text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_gather(bigint, bigint, bigint[], bigint[]) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_moved(text, text, text, text, text, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_exported(text, text, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_claim(integer, interval) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_summarize(bigint, bigint, timestamptz) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_set(bigint, bigint, text, text, integer, timestamptz, timestamptz, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_audit(bigint, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_latest(text, text, timestamptz) FROM PUBLIC;
