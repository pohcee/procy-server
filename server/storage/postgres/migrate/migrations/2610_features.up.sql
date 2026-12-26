-- Operator-enabled features (server/features, part of pohcee/procy#91): features that cost the platform operators per
-- organization (Procy storage, desktop recordings) are turned on per organization by the operators; an organization's
-- administrators see that and may ask for one. A server without operators (no member in _system) has every feature on
-- and never reads these tables.
--
-- organization_features: one row per organization and feature an operator set (or this migration); no row is off.
-- limit_bytes is the feature's size limit for that organization (Procy storage), NULL for the server's default.
CREATE TABLE organization_features (
    tenant_id   text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    key         text        NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{0,62}$'),
    enabled     boolean     NOT NULL DEFAULT false,
    limit_bytes bigint      NULL CHECK (limit_bytes IS NULL OR limit_bytes >= 0),
    changed_at  timestamptz NOT NULL DEFAULT now(),
    changed_by  text        NOT NULL DEFAULT '' CHECK (length(changed_by) <= 255),
    PRIMARY KEY (tenant_id, key)
);
SELECT rport_enable_rls('organization_features');

-- feature_requests: an organization's requests for a feature, one open at a time per feature; open, declined (by an
-- operator, with an answer), approved (the feature turned on) or withdrawn.
CREATE TABLE feature_requests (
    tenant_id  text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id         text        NOT NULL CHECK (length(id) BETWEEN 1 AND 64),
    key        text        NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{0,62}$'),
    status     text        NOT NULL CHECK (status IN ('open', 'declined', 'approved', 'withdrawn')),
    message    text        NOT NULL DEFAULT '' CHECK (length(message) <= 4000),
    answer     text        NOT NULL DEFAULT '' CHECK (length(answer) <= 4000),
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by text        NOT NULL CHECK (length(created_by) <= 255),
    decided_at timestamptz NULL,
    decided_by text        NOT NULL DEFAULT '' CHECK (length(decided_by) <= 255),
    PRIMARY KEY (tenant_id, id)
);
CREATE UNIQUE INDEX feature_requests_open ON feature_requests (tenant_id, key) WHERE status = 'open';
CREATE INDEX feature_requests_key ON feature_requests (tenant_id, key, created_at);
SELECT rport_enable_rls('feature_requests');

-- rport_operator_feature_requests: every organization's requests with status p_status, for the operator console.
-- Only in the system tenant (rport_operator_reader).
CREATE POLICY cross_tenant_read ON feature_requests FOR SELECT TO CURRENT_USER
    USING (current_setting('rport.cross_tenant_read', true) = 'on');
CREATE FUNCTION rport_operator_feature_requests(p_status text)
    RETURNS TABLE (org text, id text, key text, status text, message text, answer text, created_at timestamptz,
                   created_by text, decided_at timestamptz, decided_by text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.cross_tenant_read', true);
BEGIN
    PERFORM rport_operator_reader();
    PERFORM set_config('rport.cross_tenant_read', 'on', true);
    RETURN QUERY SELECT r.tenant_id, r.id, r.key, r.status, r.message, r.answer, r.created_at, r.created_by,
                        r.decided_at, r.decided_by
                 FROM feature_requests r
                 WHERE left(r.tenant_id, 1) <> '_' AND (p_status = '' OR r.status = p_status)
                 ORDER BY r.created_at, r.tenant_id, r.id;
    PERFORM set_config('rport.cross_tenant_read', coalesce(prev, ''), true);
END
$$;
REVOKE EXECUTE ON FUNCTION rport_operator_feature_requests(text) FROM PUBLIC;
-- the application roles (those that run the operator reads of migration 1750) get it now, as in 2050
DO $$
DECLARE r record;
BEGIN
    FOR r IN SELECT DISTINCT a.grantee::regrole AS role
             FROM pg_proc p, aclexplode(p.proacl) a
             WHERE p.oid = 'rport_operator_usage_days(date, date)'::regprocedure
               AND a.grantee <> p.proowner AND a.grantee <> 0 AND a.privilege_type = 'EXECUTE'
    LOOP
        EXECUTE format('GRANT EXECUTE ON FUNCTION rport_operator_feature_requests(text) TO %s', r.role);
    END LOOP;
END
$$;

-- Organizations that record remote desktops now keep doing so: desktop recordings are on for every organization with
-- a desktop mode other than off. The others ask for it. Row-level security is forced, also for the schema owner: one
-- tenant at a time.
DO $$
DECLARE r record; prev text := current_setting('rport.tenant_id', true);
BEGIN
    FOR r IN SELECT id FROM tenants WHERE left(id, 1) <> '_' LOOP
        PERFORM set_config('rport.tenant_id', r.id, true);
        INSERT INTO organization_features (tenant_id, key, enabled, changed_by)
            SELECT s.tenant_id, 'desktop_recordings', true, 'migration'
            FROM recording_settings s WHERE s.tenant_id = r.id AND s.desktop_mode <> 'off'
            ON CONFLICT (tenant_id, key) DO NOTHING;
    END LOOP;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;
