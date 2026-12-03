-- rport_billing_set_policy with the upkeep's clock (p_now). The 11-argument version stamps transfer_state_at and
-- fail_open_at with the database's now(), while the upkeep decides whether a period that failed open is still held
-- open by comparing fail_open_at with its own clock: two clocks for one decision. The 11-argument version stays for
-- nodes not yet upgraded (a rolling upgrade); it can be dropped once every node passes p_now.
CREATE FUNCTION rport_billing_set_policy(p_id text, p_state text, p_allowance bigint, p_used bigint, p_soft bigint,
        p_hard bigint, p_overage_cents bigint, p_tunnel_rate bigint, p_throttle_rate bigint, p_max_clients integer,
        p_fail_open text, p_now timestamptz) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev integer; had boolean; unassigned boolean;
BEGIN
    PERFORM rport_billing_check();
    SELECT plan_max_clients, true, plan_unassigned INTO prev, had, unassigned FROM org_billing WHERE tenant_id = p_id;
    IF had THEN
        IF NOT unassigned AND prev IS DISTINCT FROM p_max_clients THEN
            UPDATE tenants SET max_clients = p_max_clients WHERE id = p_id AND max_clients IS NOT DISTINCT FROM prev;
        END IF;
        UPDATE org_billing SET transfer_state = p_state, transfer_state_at = p_now, allowance_bytes = p_allowance,
            used_bytes = p_used, soft_cap_bytes = p_soft, hard_cap_bytes = p_hard, overage_cents = p_overage_cents,
            tunnel_rate = p_tunnel_rate, throttle_rate = p_throttle_rate, plan_max_clients = p_max_clients,
            fail_open = coalesce(p_fail_open, ''),
            fail_open_at = CASE WHEN coalesce(p_fail_open, '') = '' THEN NULL ELSE coalesce(fail_open_at, p_now) END
        WHERE tenant_id = p_id;
    END IF;
    PERFORM rport_billing_done();
END
$$;

REVOKE EXECUTE ON FUNCTION
    rport_billing_set_policy(text, text, bigint, bigint, bigint, bigint, bigint, bigint, bigint, integer, text, timestamptz)
    FROM PUBLIC;

-- granted to the roles that may run the 11-argument version (the application role), so a plain "rportd migrate"
-- serves the upgraded upkeep before --grant-to runs again
DO $$
DECLARE r record;
BEGIN
    FOR r IN SELECT DISTINCT a.grantee::regrole AS role
             FROM pg_proc p, aclexplode(p.proacl) a
             WHERE p.oid = 'rport_billing_set_policy(text, text, bigint, bigint, bigint, bigint, bigint, bigint, bigint, integer, text)'::regprocedure
               AND a.grantee <> p.proowner AND a.grantee <> 0 AND a.privilege_type = 'EXECUTE'
    LOOP
        EXECUTE format('GRANT EXECUTE ON FUNCTION rport_billing_set_policy(text, text, bigint, bigint, bigint, bigint, '
            'bigint, bigint, bigint, integer, text, timestamptz) TO %s', r.role);
    END LOOP;
END
$$;
