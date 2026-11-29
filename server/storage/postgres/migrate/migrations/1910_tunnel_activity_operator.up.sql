-- Tunnel activity, the read side (spec 2026-11-28-tunnel-activity-design): what the organization API and the
-- operator console read from tunnel_connections (migration 1900). Only addresses, ports, counts and timing leave
-- these functions, never anything from inside a connection.

-- rport_ip: the address an API session was made from (api_sessions.ip_address, text) as an inet, or NULL when it
-- isn't one. Sessions store the bare address (chshare.RemoteIP), but older rows may carry a port ("203.0.113.7:4321",
-- "[2001:db8::1]:4321"), brackets or a zone; an IPv4 address mapped into IPv6 ("::ffff:203.0.113.7") is the IPv4
-- address. Networks ("203.0.113.0/24") are not addresses. IMMUTABLE: it serves the index below.
CREATE FUNCTION rport_ip(p text) RETURNS inet
    LANGUAGE plpgsql IMMUTABLE STRICT PARALLEL SAFE SET search_path = pg_catalog AS $$
DECLARE s text := btrim(p); a inet;
BEGIN
    IF s ~ '^\[[^]]*\](:[0-9]{1,5})?$' THEN
        s := substring(s FROM '^\[([^]]*)\]');
    ELSIF s ~ '^[0-9.]+:[0-9]{1,5}$' THEN
        s := split_part(s, ':', 1);
    END IF;
    s := split_part(s, '%', 1);
    IF s = '' OR position('/' IN s) > 0 THEN
        RETURN NULL;
    END IF;
    a := s::inet;
    IF family(a) = 6 AND a << inet '::ffff:0:0/96' THEN
        a := inet '0.0.0.0' + (a - inet '::ffff:0.0.0.0');
    END IF;
    RETURN a;
EXCEPTION WHEN invalid_text_representation OR data_exception THEN
    RETURN NULL;
END
$$;

-- rport_doc: a stored client document (text) as jsonb, or NULL when it can't be read as jsonb: one bad document
-- doesn't fail a whole list (as rport_admin_groups, migration 1100).
CREATE FUNCTION rport_doc(doc text) RETURNS jsonb
    LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE SET search_path = pg_catalog AS $$
BEGIN
    RETURN doc::jsonb;
EXCEPTION WHEN invalid_text_representation OR data_exception THEN
    RETURN NULL;
END
$$;

-- The sources familiar to an organization: its API sessions by address, and its sign-ins in the audit log (password
-- and OIDC, which outlive the sessions: those are deleted when they expire).
CREATE INDEX api_sessions_tenant_ip ON api_sessions (tenant_id, rport_ip(ip_address), last_access_at);
CREATE INDEX auditlog_signin_ip ON auditlog (tenant_id, rport_ip(remote_ip), timestamp)
    WHERE application IN ('auth.login', 'auth.oidc') AND action = 'success';

-- rport_signin_addresses: the addresses the members of each organization used the API from since p_since: API
-- sessions last used since then, and successful sign-ins (audit log). Not SECURITY DEFINER: it sees what the
-- caller's row-level security lets it see (an organization: its own; the operator functions below: every tenant).
CREATE FUNCTION rport_signin_addresses(p_since timestamptz) RETURNS TABLE (tenant_id text, ip inet)
    LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT s.tenant_id, rport_ip(s.ip_address) FROM api_sessions s
    WHERE s.last_access_at >= p_since AND rport_ip(s.ip_address) IS NOT NULL
    UNION ALL
    SELECT a.tenant_id, rport_ip(a.remote_ip) FROM auditlog a
    WHERE a.application IN ('auth.login', 'auth.oidc') AND a.action = 'success' AND a.timestamp >= p_since
      AND rport_ip(a.remote_ip) IS NOT NULL
$$;
-- The allowed connections by address (cross-organization sources) and the filter by source.
CREATE INDEX tunnel_connections_source ON tunnel_connections (source_ip, started_at DESC);

-- rport_node_live_for: how old a node's heartbeat may be for the connections it holds to count as active; the
-- operator console's rule for a live node (operator.NodeLiveFor, three heartbeat intervals).
CREATE FUNCTION rport_node_live_for() RETURNS interval LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT interval '60 seconds'
$$;

-- The operator functions below read the connections and the API sessions across tenants (as 1100's
-- cross_tenant_read: only the schema owner, which they run as, and only while rport.cross_tenant_read is 'on').
DO $$
DECLARE tbl text;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['tunnel_connections', 'api_sessions', 'auditlog'] LOOP
        EXECUTE format('CREATE POLICY cross_tenant_read ON %I FOR SELECT TO CURRENT_USER '
                       'USING (current_setting(''rport.cross_tenant_read'', true) = ''on'')', tbl);
    END LOOP;
END
$$;

-- rport_operator_tunnel_connections: a page (p_limit 1 to 500 rows from p_offset) of the tunnel connections of
-- every organization, newest first, with the organization's and the device's name, the state (closed: ended, or
-- denied or failed, which hold nothing open; active: not ended, on a node that heartbeats and whose process started
-- before the connection; lost: otherwise),
-- whether the source had an API session with that organization in the last 30 days, and in total how many match.
-- NULL arguments don't filter; p_status is a list of statuses.
CREATE FUNCTION rport_operator_tunnel_connections(p_org text, p_node text, p_client text, p_status text[],
                                                  p_state text, p_source inet, p_limit integer, p_offset integer)
    RETURNS TABLE (org text, org_name text, conn_key text, node_id text, client_id text, client_name text,
                   tunnel_id text, protocol text, scheme text, local_port integer, remote text, source_ip text,
                   source_port integer, status text, reason text, attempts integer, started_at timestamptz,
                   ended_at timestamptz, bytes_to_device bigint, bytes_to_user bigint, state text,
                   source_familiar boolean, total bigint)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.cross_tenant_read', true);
BEGIN
    PERFORM rport_operator_reader();
    PERFORM set_config('rport.cross_tenant_read', 'on', true);
    RETURN QUERY
    WITH m AS (
        SELECT c.*, CASE WHEN c.ended_at IS NOT NULL OR c.status <> 'allowed' THEN 'closed'
                         WHEN n.started_at <= c.started_at AND n.heartbeat_at > now() - rport_node_live_for() THEN 'active'
                         ELSE 'lost' END AS st
        FROM tunnel_connections c
        LEFT JOIN nodes n ON n.node_id = c.node_id
        WHERE left(c.tenant_id, 1) <> '_'
          AND (p_org IS NULL OR c.tenant_id = p_org)
          AND (p_node IS NULL OR c.node_id = p_node)
          AND (p_client IS NULL OR c.client_id = p_client)
          AND (p_status IS NULL OR c.status = ANY (p_status))
          AND (p_source IS NULL OR c.source_ip = p_source)
    ), f AS (
        SELECT m.*, count(*) OVER () AS n_total FROM m WHERE p_state IS NULL OR m.st = p_state
        ORDER BY m.started_at DESC, m.tenant_id, m.id DESC
        LIMIT least(greatest(coalesce(p_limit, 50), 1), 500) OFFSET greatest(coalesce(p_offset, 0), 0)
    )
    SELECT f.tenant_id, t.name, f.conn_key, f.node_id, f.client_id,
           coalesce((SELECT rport_doc(r.details) ->> 'name' FROM client_records r
                     WHERE r.tenant_id = f.tenant_id AND r.id = f.client_id LIMIT 1), ''),
           f.tunnel_id, f.protocol, f.scheme, f.local_port, f.remote, host(f.source_ip), f.source_port, f.status,
           f.reason, f.attempts, f.started_at, f.ended_at, f.bytes_to_device, f.bytes_to_user, f.st,
           EXISTS (SELECT 1 FROM rport_signin_addresses(now() - interval '30 days') s
                   WHERE s.tenant_id = f.tenant_id AND s.ip = rport_ip(host(f.source_ip))),
           f.n_total
    FROM f JOIN tenants t ON t.id = f.tenant_id
    ORDER BY f.started_at DESC, f.tenant_id, f.id DESC;
    PERFORM set_config('rport.cross_tenant_read', coalesce(prev, ''), true);
END
$$;

-- rport_operator_open_tunnels: the tunnels without an ACL (any address may use them) of the devices with a live
-- session, from the device's reported document (the tunnels of client_records.details: id, lport, rhost, rport,
-- scheme, protocol and acl as clienttunnel.Tunnel marshals them), with the node holding the session.
CREATE FUNCTION rport_operator_open_tunnels()
    RETURNS TABLE (org text, org_name text, client_id text, client_name text, tunnel_id text, node_id text,
                   local_port integer, remote text, scheme text, protocol text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.cross_tenant_read', true);
BEGIN
    PERFORM rport_operator_reader();
    PERFORM set_config('rport.cross_tenant_read', 'on', true);
    RETURN QUERY
    WITH tu AS (
        SELECT t.id AS tid, t.name AS tname, s.client_id AS cid, coalesce(r.doc ->> 'name', '') AS cname,
               s.node_id AS nid, x.tun
        FROM client_sessions s
        JOIN tenants t ON t.id = s.tenant_id
        JOIN LATERAL (SELECT rport_doc(y.details) AS doc FROM client_records y
                      WHERE y.tenant_id = s.tenant_id AND y.id = s.client_id LIMIT 1) r ON true
        CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(r.doc -> 'tunnels') = 'array'
                                                     THEN r.doc -> 'tunnels' ELSE '[]'::jsonb END) AS x(tun)
        WHERE s.lease_until > now() AND left(t.id, 1) <> '_' AND jsonb_typeof(x.tun) = 'object'
          AND btrim(coalesce(x.tun ->> 'acl', '')) = ''
    )
    SELECT tu.tid, tu.tname, tu.cid, tu.cname, coalesce(tu.tun ->> 'id', ''), tu.nid,
           CASE WHEN tu.tun ->> 'lport' ~ '^[0-9]{1,5}$' AND (tu.tun ->> 'lport')::integer <= 65535
                THEN (tu.tun ->> 'lport')::integer ELSE 0 END,
           CASE WHEN position(':' IN coalesce(tu.tun ->> 'rhost', '')) > 0
                THEN '[' || (tu.tun ->> 'rhost') || ']:' || coalesce(tu.tun ->> 'rport', '')
                ELSE coalesce(tu.tun ->> 'rhost', '') || ':' || coalesce(tu.tun ->> 'rport', '') END,
           coalesce(tu.tun ->> 'scheme', ''), coalesce(tu.tun ->> 'protocol', '')
    FROM tu
    ORDER BY tu.tid, lower(tu.cname), tu.cid, coalesce(tu.tun ->> 'id', '');
    PERFORM set_config('rport.cross_tenant_read', coalesce(prev, ''), true);
END
$$;

-- rport_operator_tunnel_cross_org: per organization A and source address, the allowed connections to A's tunnels
-- since p_from from an address that had API sessions or sign-ins (rport_signin_addresses) in other organizations, the system
-- tenant included (shown as "Operators"), but none in A: a hint that one organization's people use another's
-- tunnels. other_orgs is a JSON array of {"org", "org_name"}. Newest last connection first.
CREATE FUNCTION rport_operator_tunnel_cross_org(p_from timestamptz)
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
        WHERE c.status = 'allowed' AND c.started_at >= p_from AND left(c.tenant_id, 1) <> '_'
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

-- rport_operator_tunnel_summary: the tunnel activity in [p_from, p_to), one row per kind:
--   'total'  every organization together (key ''), active being the connections active now;
--   'org'    per organization with activity or open tunnels (key the organization, name its name), with its open
--            tunnels (rport_operator_open_tunnels) and its newest connection;
--   'node'   per node that carried connections (key the node, '' for connections without one).
CREATE FUNCTION rport_operator_tunnel_summary(p_from timestamptz, p_to timestamptz)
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
               count(*) FILTER (WHERE w.status = 'failed') AS f, count(DISTINCT w.source_ip) AS ds,
               max(w.started_at) AS last
        FROM w GROUP BY 1
    )
    SELECT 'total'::text, ''::text, ''::text,
           count(*) FILTER (WHERE w.status = 'allowed'), count(*) FILTER (WHERE w.status = 'denied'),
           coalesce(sum(w.attempts) FILTER (WHERE w.status = 'denied'), 0)::bigint,
           count(*) FILTER (WHERE w.status = 'failed'), (SELECT coalesce(sum(act.n), 0) FROM act)::bigint,
           count(DISTINCT w.source_ip), (SELECT coalesce(sum(opn.n), 0) FROM opn)::bigint, max(w.started_at)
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
           count(*) FILTER (WHERE w.status = 'failed'), 0::bigint, count(DISTINCT w.source_ip), 0::bigint,
           max(w.started_at)
    FROM w GROUP BY w.node_id
    ORDER BY 1, 2;
    PERFORM set_config('rport.cross_tenant_read', coalesce(prev, ''), true);
END
$$;

REVOKE EXECUTE ON FUNCTION
    rport_operator_tunnel_connections(text, text, text, text[], text, inet, integer, integer),
    rport_operator_open_tunnels(), rport_operator_tunnel_cross_org(timestamptz),
    rport_operator_tunnel_summary(timestamptz, timestamptz) FROM PUBLIC;

-- the operator reads go to the roles that run the other operator reads (migration 1750), so a plain "rportd
-- migrate" serves them before --grant-to runs again
DO $$
DECLARE r record;
BEGIN
    FOR r IN SELECT DISTINCT a.grantee::regrole AS role
             FROM pg_proc p, aclexplode(p.proacl) a
             WHERE p.oid = 'rport_operator_usage_days(date, date)'::regprocedure
               AND a.grantee <> p.proowner AND a.grantee <> 0 AND a.privilege_type = 'EXECUTE'
    LOOP
        EXECUTE format('GRANT EXECUTE ON FUNCTION '
                       'rport_operator_tunnel_connections(text, text, text, text[], text, inet, integer, integer), '
                       'rport_operator_open_tunnels(), rport_operator_tunnel_cross_org(timestamptz), '
                       'rport_operator_tunnel_summary(timestamptz, timestamptz) TO %s', r.role);
    END LOOP;
END
$$;
