-- The sources of connections through a local door are addresses in the organizations' own networks: the same address in two
-- organizations means nothing, so the operator views don't compare or count them. Both functions are as in migration 1910
-- otherwise, replaced in place (same signature), so their grants stay.

CREATE OR REPLACE FUNCTION rport_operator_tunnel_cross_org(p_from timestamptz)
    RETURNS TABLE (org text, org_name text, source_ip text, connections bigint, first_at timestamptz,
                   last_at timestamptz, tunnel_ids text[], client_ids text[], other_orgs jsonb)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.cross_tenant_read', true);
BEGIN
    PERFORM rport_operator_reader();
    PERFORM set_config('rport.cross_tenant_read', 'on', true);
    RETURN QUERY
    WITH sess AS (
        SELECT DISTINCT s.tenant_id AS tid, s.ip
        FROM rport_signin_addresses(p_from) s
        WHERE s.tenant_id = '_system' OR left(s.tenant_id, 1) <> '_'
    ), conns AS (
        SELECT c.tenant_id AS tid, rport_ip(host(c.source_ip)) AS ip, count(*) AS n, min(c.started_at) AS first_at,
               max(c.started_at) AS last_at, array_agg(DISTINCT c.tunnel_id ORDER BY c.tunnel_id) AS tunnels,
               array_agg(DISTINCT c.client_id ORDER BY c.client_id) AS clients
        FROM tunnel_connections c
        WHERE c.status = 'allowed' AND c.protocol <> 'door' AND c.started_at >= p_from AND left(c.tenant_id, 1) <> '_'
        GROUP BY 1, 2
    )
    SELECT k.tid, t.name, host(k.ip), k.n, k.first_at, k.last_at, k.tunnels, k.clients, o.others
    FROM conns k
    JOIN tenants t ON t.id = k.tid
    CROSS JOIN LATERAL (
        SELECT jsonb_agg(jsonb_build_object('org', x.tid,
                                            'org_name', CASE WHEN x.tid = '_system' THEN 'Operators' ELSE ot.name END)
                         ORDER BY x.tid) AS others
        FROM sess x JOIN tenants ot ON ot.id = x.tid
        WHERE x.ip = k.ip AND x.tid <> k.tid
    ) o
    WHERE o.others IS NOT NULL AND NOT EXISTS (SELECT 1 FROM sess x WHERE x.tid = k.tid AND x.ip = k.ip)
    ORDER BY k.last_at DESC, k.tid, host(k.ip);
    PERFORM set_config('rport.cross_tenant_read', coalesce(prev, ''), true);
END
$$;

CREATE OR REPLACE FUNCTION rport_operator_tunnel_summary(p_from timestamptz, p_to timestamptz)
    RETURNS TABLE (kind text, key text, name text, allowed bigint, denied bigint, denied_attempts bigint,
                   failed bigint, active bigint, distinct_sources bigint, open_tunnels bigint, last_at timestamptz)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.cross_tenant_read', true);
BEGIN
    PERFORM rport_operator_reader();
    PERFORM set_config('rport.cross_tenant_read', 'on', true);
    RETURN QUERY
    WITH w AS (
        SELECT c.* FROM tunnel_connections c
        WHERE c.started_at >= p_from AND c.started_at < p_to AND left(c.tenant_id, 1) <> '_'
    ), act AS (
        SELECT c.tenant_id AS tid, count(*) AS n
        FROM tunnel_connections c JOIN nodes n ON n.node_id = c.node_id
        WHERE c.ended_at IS NULL AND c.status = 'allowed' AND n.started_at <= c.started_at
          AND n.heartbeat_at > now() - rport_node_live_for() AND left(c.tenant_id, 1) <> '_'
        GROUP BY 1
    ), opn AS (
        SELECT o.org AS tid, count(*) AS n FROM rport_operator_open_tunnels() o GROUP BY 1
    ), per_org AS (
        SELECT w.tenant_id AS tid, count(*) FILTER (WHERE w.status = 'allowed') AS a,
               count(*) FILTER (WHERE w.status = 'denied') AS d,
               coalesce(sum(w.attempts) FILTER (WHERE w.status = 'denied'), 0) AS da,
               count(*) FILTER (WHERE w.status = 'failed') AS f, count(DISTINCT w.source_ip) FILTER (WHERE w.protocol <> 'door') AS ds,
               max(w.started_at) AS last
        FROM w GROUP BY 1
    )
    SELECT 'total'::text, ''::text, ''::text,
           count(*) FILTER (WHERE w.status = 'allowed'), count(*) FILTER (WHERE w.status = 'denied'),
           coalesce(sum(w.attempts) FILTER (WHERE w.status = 'denied'), 0)::bigint,
           count(*) FILTER (WHERE w.status = 'failed'), (SELECT coalesce(sum(act.n), 0) FROM act)::bigint,
           count(DISTINCT w.source_ip) FILTER (WHERE w.protocol <> 'door'), (SELECT coalesce(sum(opn.n), 0) FROM opn)::bigint, max(w.started_at)
    FROM w
    UNION ALL
    SELECT 'org', t.id, t.name, coalesce(p.a, 0), coalesce(p.d, 0), coalesce(p.da, 0)::bigint, coalesce(p.f, 0),
           coalesce(act.n, 0), coalesce(p.ds, 0), coalesce(opn.n, 0), p.last
    FROM tenants t
    LEFT JOIN per_org p ON p.tid = t.id
    LEFT JOIN act ON act.tid = t.id
    LEFT JOIN opn ON opn.tid = t.id
    WHERE left(t.id, 1) <> '_' AND (p.tid IS NOT NULL OR opn.tid IS NOT NULL OR act.tid IS NOT NULL)
    UNION ALL
    SELECT 'node', w.node_id, '', count(*) FILTER (WHERE w.status = 'allowed'),
           count(*) FILTER (WHERE w.status = 'denied'),
           coalesce(sum(w.attempts) FILTER (WHERE w.status = 'denied'), 0)::bigint,
           count(*) FILTER (WHERE w.status = 'failed'), 0::bigint, count(DISTINCT w.source_ip) FILTER (WHERE w.protocol <> 'door'), 0::bigint,
           max(w.started_at)
    FROM w GROUP BY w.node_id
    ORDER BY 1, 2;
    PERFORM set_config('rport.cross_tenant_read', coalesce(prev, ''), true);
END
$$;
