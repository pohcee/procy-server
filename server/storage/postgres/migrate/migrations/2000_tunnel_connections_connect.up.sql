-- Tunnel activity of a person's connection through a sign-in (procy forward, procy connect: protocol 'connect') and
-- of browser terminals and drives: who opened it (username, '' for a public port) and whether it is encrypted to
-- the device (encryption 'device'), readable on the server ('server') or a public port (''). Rows from before have
-- both ''. SQLite keeps the same in tunnel_activity/002_connect.
ALTER TABLE tunnel_connections ADD COLUMN username text NOT NULL DEFAULT '' CHECK (length(username) <= 200);
ALTER TABLE tunnel_connections ADD COLUMN encryption text NOT NULL DEFAULT ''
    CHECK (encryption IN ('', 'device', 'server'));
ALTER TABLE tunnel_connections DROP CONSTRAINT tunnel_connections_protocol_check;
ALTER TABLE tunnel_connections ADD CONSTRAINT tunnel_connections_protocol_check
    CHECK (protocol IN ('tcp', 'udp', 'proxy', 'connect'));
CREATE INDEX tunnel_connections_username ON tunnel_connections (tenant_id, username, started_at DESC)
    WHERE username <> '';

-- ingest_tunnel_connections as in migration 1900, and: protocol may be 'connect'; optional username (up to 200) and
-- encryption ('', 'device' or 'server'), '' when missing (an item of an older node). They are written with the
-- connection and never changed by a later write (an end leaves them as they are). Replaced in place (same
-- signature), so its grants to the device roles and the application role stay.
CREATE OR REPLACE FUNCTION ingest_tunnel_connections(batch jsonb) RETURNS TABLE (out_key text, out_status text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev_tenant text := current_setting('rport.tenant_id', true); it jsonb; why text;
        v_protocol text; v_status text; v_ip inet; v_started timestamptz; v_ended timestamptz; v_encryption text;
BEGIN
    PERFORM rport_ingest_batch(batch);
    FOR it IN SELECT e FROM jsonb_array_elements(batch) AS e LOOP
        out_key := coalesce(it ->> 'key', '');
        out_status := 'applied';
        why := rport_ingest_item(it);
        IF why IS NULL THEN
            BEGIN
                v_protocol := rport_ingest_text(it, 'protocol', 10);
                IF v_protocol NOT IN ('tcp', 'udp', 'proxy', 'connect') THEN
                    RAISE EXCEPTION 'protocol must be tcp, udp, proxy or connect' USING ERRCODE = 'data_exception';
                END IF;
                v_status := rport_ingest_text(it, 'status', 10);
                IF v_status NOT IN ('allowed', 'denied', 'failed') THEN
                    RAISE EXCEPTION 'status must be allowed, denied or failed' USING ERRCODE = 'data_exception';
                END IF;
                v_ip := rport_ingest_text(it, 'source_ip', 45)::inet;
                IF masklen(v_ip) <> (CASE family(v_ip) WHEN 4 THEN 32 ELSE 128 END) THEN
                    RAISE EXCEPTION 'source_ip must be one address' USING ERRCODE = 'data_exception';
                END IF;
                v_started := rport_ingest_text(it, 'started_at', 40)::timestamptz;
                IF v_started < now() - interval '90 days' OR v_started > now() + interval '1 hour' THEN
                    RAISE EXCEPTION 'started_at must be within the last 90 days' USING ERRCODE = 'data_exception';
                END IF;
                v_ended := NULL;
                IF it ? 'ended_at' AND jsonb_typeof(it -> 'ended_at') <> 'null' THEN
                    v_ended := rport_ingest_text(it, 'ended_at', 40)::timestamptz;
                    IF v_ended < v_started OR v_ended > now() + interval '1 hour' THEN
                        RAISE EXCEPTION 'ended_at must be between started_at and now' USING ERRCODE = 'data_exception';
                    END IF;
                END IF;
                v_encryption := CASE WHEN it ? 'encryption' THEN rport_ingest_text(it, 'encryption', 10, true) ELSE '' END;
                IF v_encryption NOT IN ('', 'device', 'server') THEN
                    RAISE EXCEPTION 'encryption must be device or server' USING ERRCODE = 'data_exception';
                END IF;
                INSERT INTO tunnel_connections (tenant_id, conn_key, node_id, client_id, tunnel_id, protocol, scheme,
                        local_port, remote, source_ip, source_port, status, reason, attempts, started_at, ended_at,
                        bytes_to_device, bytes_to_user, username, encryption)
                VALUES (it ->> 'tenant_id', rport_ingest_text(it, 'conn_key', 200),
                        CASE WHEN it ? 'node_id' THEN rport_ingest_text(it, 'node_id', 200, true) ELSE '' END,
                        rport_ingest_text(it, 'client_id', 200),
                        CASE WHEN it ? 'tunnel_id' THEN rport_ingest_text(it, 'tunnel_id', 50, true) ELSE '' END,
                        v_protocol,
                        CASE WHEN it ? 'scheme' THEN rport_ingest_text(it, 'scheme', 50, true) ELSE '' END,
                        rport_ingest_integer(it, 'local_port', 0, 65535, 0),
                        CASE WHEN it ? 'remote' THEN rport_ingest_text(it, 'remote', 300, true) ELSE '' END,
                        v_ip, rport_ingest_integer(it, 'source_port', 0, 65535, 0), v_status,
                        CASE WHEN it ? 'reason' THEN rport_ingest_text(it, 'reason', 200, true) ELSE '' END,
                        rport_ingest_integer(it, 'attempts', 1, 1000000000, 1), v_started, v_ended,
                        rport_ingest_integer(it, 'bytes_to_device', 0, 1152921504606846976, 0),
                        rport_ingest_integer(it, 'bytes_to_user', 0, 1152921504606846976, 0),
                        CASE WHEN it ? 'username' THEN rport_ingest_text(it, 'username', 200, true) ELSE '' END,
                        v_encryption)
                -- only what an end can change: an allowed connection may fail, never turn into a denial; the
                -- end is never before the stored start; byte counts and attempts only grow
                ON CONFLICT (tenant_id, conn_key) DO UPDATE SET
                    status = CASE WHEN tunnel_connections.status = 'allowed' AND EXCLUDED.status = 'failed'
                                  THEN 'failed' ELSE tunnel_connections.status END,
                    reason = CASE WHEN tunnel_connections.status = 'allowed' AND EXCLUDED.status = 'failed'
                                  THEN EXCLUDED.reason ELSE tunnel_connections.reason END,
                    attempts = greatest(tunnel_connections.attempts, EXCLUDED.attempts),
                    ended_at = CASE WHEN EXCLUDED.ended_at IS NULL THEN NULL
                                    ELSE greatest(EXCLUDED.ended_at, tunnel_connections.started_at) END,
                    bytes_to_device = greatest(tunnel_connections.bytes_to_device, EXCLUDED.bytes_to_device),
                    bytes_to_user = greatest(tunnel_connections.bytes_to_user, EXCLUDED.bytes_to_user)
                WHERE tunnel_connections.ended_at IS NULL AND tunnel_connections.node_id = EXCLUDED.node_id;
                IF NOT FOUND THEN
                    out_status := 'duplicate';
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

-- rport_operator_tunnel_connections as in migration 1910, with username and encryption. Its result changes, so it is
-- dropped and created again; its grants are taken over (below).
CREATE TEMPORARY TABLE rport_tunnel_conn_grants ON COMMIT DROP AS
    SELECT DISTINCT a.grantee::regrole::text AS role
    FROM pg_proc p, aclexplode(p.proacl) a
    WHERE p.oid = 'rport_operator_tunnel_connections(text, text, text, text[], text, inet, integer, integer)'::regprocedure
      AND a.grantee <> p.proowner AND a.grantee <> 0 AND a.privilege_type = 'EXECUTE';

DROP FUNCTION rport_operator_tunnel_connections(text, text, text, text[], text, inet, integer, integer);

CREATE FUNCTION rport_operator_tunnel_connections(p_org text, p_node text, p_client text, p_status text[],
                                                  p_state text, p_source inet, p_username text, p_limit integer,
                                                  p_offset integer)
    RETURNS TABLE (org text, org_name text, conn_key text, node_id text, client_id text, client_name text,
                   tunnel_id text, protocol text, scheme text, local_port integer, remote text, source_ip text,
                   source_port integer, status text, reason text, attempts integer, started_at timestamptz,
                   ended_at timestamptz, bytes_to_device bigint, bytes_to_user bigint, state text,
                   source_familiar boolean, total bigint, username text, encryption text)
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
          AND (p_username IS NULL OR c.username = p_username)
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
           f.n_total, f.username, f.encryption
    FROM f JOIN tenants t ON t.id = f.tenant_id
    ORDER BY f.started_at DESC, f.tenant_id, f.id DESC;
    PERFORM set_config('rport.cross_tenant_read', coalesce(prev, ''), true);
END
$$;

REVOKE EXECUTE ON FUNCTION
    rport_operator_tunnel_connections(text, text, text, text[], text, inet, text, integer, integer) FROM PUBLIC;

DO $$
DECLARE r record;
BEGIN
    FOR r IN SELECT role FROM rport_tunnel_conn_grants LOOP
        EXECUTE format('GRANT EXECUTE ON FUNCTION '
                       'rport_operator_tunnel_connections(text, text, text, text[], text, inet, text, integer, integer) TO %s',
                       r.role);
    END LOOP;
END
$$;
