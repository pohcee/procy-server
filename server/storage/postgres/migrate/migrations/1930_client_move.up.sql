-- Moving a device (client) to another organization (POST /clients/{id}/move): the application role moves the
-- client's rows and credential between the two tenants in one transaction, under row-level security of each in turn.
-- Two tables it may not write take part: the session registry (client_sessions, written only through the registry
-- functions, migration 1200) and client_admissions (written only by device_admit_client, 1350). This function does
-- that part.

-- rport_release_moved_client releases client p_client from tenant p_tenant, whose transaction this is (rport.tenant_id
-- must be p_tenant), after its credential moved to another tenant:
--   - its session in p_tenant is replaced by an expired one under a new id. The node that holds the connection
--     learns on its next renewal (rport_renew_sessions) that its session is no longer the client's and closes the
--     connection; the device then logs in again with the same credential, which names the new tenant now. Expired,
--     the row neither counts the client in p_tenant (rport_counted_clients) nor keeps its record from being purged,
--     and the renewal cleanup removes it after an hour. A row is written also when the client had no session, so a
--     node that holds a connection it never registered doesn't record it again on renewal;
--   - its admission in p_tenant (client_admissions) is dropped, so p_tenant no longer counts it.
-- SECURITY DEFINER: the application role has no write access to either table. It acts only in the caller's own
-- tenant. Not executable by PUBLIC (nor by the device role, whose check refuses SECURITY DEFINER functions it doesn't
-- know); granted to the application role (migrate.GrantApp).
CREATE FUNCTION rport_release_moved_client(p_tenant text, p_client text) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
    IF p_tenant IS NULL OR p_client IS NULL OR p_client = '' OR length(p_client) > 255 THEN
        RAISE EXCEPTION 'invalid tenant or client id' USING ERRCODE = '22023';
    END IF;
    IF p_tenant IS DISTINCT FROM current_setting('rport.tenant_id', true) THEN
        RAISE EXCEPTION 'rport_release_moved_client: not in tenant %''s transaction', p_tenant USING ERRCODE = '42501';
    END IF;
    INSERT INTO client_sessions (tenant_id, client_id, node_id, session_id, connected_at, lease_until)
    VALUES (p_tenant, p_client, '', 'moved-' || replace(gen_random_uuid()::text, '-', ''), now(), now())
    ON CONFLICT (tenant_id, client_id) DO UPDATE
        SET node_id = '', session_id = EXCLUDED.session_id, lease_until = EXCLUDED.lease_until;
    DELETE FROM client_admissions WHERE tenant_id = p_tenant AND client_id = p_client;
END
$$;

REVOKE EXECUTE ON FUNCTION rport_release_moved_client(text, text) FROM PUBLIC;

-- granted to the roles that run the operator functions (the application role), so a plain "rportd migrate" serves
-- moves before --grant-to runs again
DO $$
DECLARE r record;
BEGIN
    FOR r IN SELECT DISTINCT a.grantee::regrole AS role
             FROM pg_proc p, aclexplode(p.proacl) a
             WHERE p.oid = 'rport_operator_set_max_clients(text, integer)'::regprocedure
               AND a.grantee <> p.proowner AND a.grantee <> 0 AND a.privilege_type = 'EXECUTE'
    LOOP
        EXECUTE format('GRANT EXECUTE ON FUNCTION rport_release_moved_client(text, text) TO %s', r.role);
    END LOOP;
END
$$;
