-- Public-port use (connections step 1, I-4): one row per organization, port and protocol, with how often a tunnel
-- was opened on the port and how many connections it let in, for the operators deciding about public ports. Kept
-- without a time limit; organizations don't read it (row-level security, no organization API). Only ports, counts,
-- times, the last client id and scheme, and who opened the tunnel.
CREATE TABLE public_port_use (
    tenant_id          text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    port               integer     NOT NULL CHECK (port BETWEEN 1 AND 65535),
    protocol           text        NOT NULL CHECK (protocol IN ('tcp', 'udp')),
    tunnels_opened     bigint      NOT NULL DEFAULT 0 CHECK (tunnels_opened >= 0),
    connections        bigint      NOT NULL DEFAULT 0 CHECK (connections >= 0),
    first_opened_at    timestamptz NULL,
    last_opened_at     timestamptz NULL,
    last_connection_at timestamptz NULL,
    last_client_id     text        NOT NULL DEFAULT '',
    last_scheme        text        NOT NULL DEFAULT '',
    opened_by          text        NOT NULL DEFAULT 'unknown' CHECK (opened_by IN ('api', 'device', 'stored', 'unknown')),
    PRIMARY KEY (tenant_id, port, protocol)
);
CREATE INDEX public_port_use_last_connection ON public_port_use (last_connection_at DESC NULLS LAST);
SELECT rport_enable_rls('public_port_use');

-- The operator read below reads every tenant's rows (as 1910's cross_tenant_read).
CREATE POLICY cross_tenant_read ON public_port_use FOR SELECT TO CURRENT_USER
    USING (current_setting('rport.cross_tenant_read', true) = 'on');

-- rport_ingest_time returns the optional time field f of it, NULL when missing or null; it raises (caught per item)
-- when it isn't a time between 90 days ago and an hour ahead.
CREATE FUNCTION rport_ingest_time(it jsonb, f text) RETURNS timestamptz
    LANGUAGE plpgsql STABLE AS $$
DECLARE v timestamptz;
BEGIN
    IF NOT it ? f OR jsonb_typeof(it -> f) = 'null' THEN
        RETURN NULL;
    END IF;
    v := rport_ingest_text(it, f, 40)::timestamptz;
    IF v < now() - interval '90 days' OR v > now() + interval '1 hour' THEN
        RAISE EXCEPTION '% must be within the last 90 days', f USING ERRCODE = 'data_exception';
    END IF;
    RETURN v;
END
$$;

-- ingest_port_use adds what a node counted to the rows of the organizations' ports. Item fields: tenant_id, key (1
-- to 200 characters, claimed in ingest_keys as kind 'port_use': an item shipped again adds nothing and is reported
-- 'duplicate'), port (1 to 65535), protocol ('tcp' or 'udp') and, optional, tunnels_opened and connections (0 to
-- 10^9), first_opened_at, last_opened_at and last_connection_at (RFC 3339 or null), client_id (up to 200), scheme
-- (up to 50) and opened_by ('api', 'device', 'stored' or 'unknown'), the last three those of the open at
-- last_opened_at. Counts add up; first_opened_at keeps the earliest, the last times the latest, and client_id,
-- scheme and opened_by follow the latest open.
CREATE FUNCTION ingest_port_use(batch jsonb) RETURNS TABLE (out_key text, out_status text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev_tenant text := current_setting('rport.tenant_id', true); it jsonb; why text;
        v_protocol text; v_by text; v_first timestamptz; v_last timestamptz; v_conn timestamptz;
BEGIN
    PERFORM rport_ingest_batch(batch);
    FOR it IN SELECT e FROM jsonb_array_elements(batch) AS e LOOP
        out_key := coalesce(it ->> 'key', '');
        out_status := 'applied';
        why := rport_ingest_item(it);
        IF why IS NULL THEN
            BEGIN
                v_protocol := rport_ingest_text(it, 'protocol', 10);
                IF v_protocol NOT IN ('tcp', 'udp') THEN
                    RAISE EXCEPTION 'protocol must be tcp or udp' USING ERRCODE = 'data_exception';
                END IF;
                v_by := CASE WHEN it ? 'opened_by' THEN rport_ingest_text(it, 'opened_by', 10, true) ELSE '' END;
                IF v_by NOT IN ('api', 'device', 'stored') THEN
                    v_by := 'unknown';
                END IF;
                v_first := rport_ingest_time(it, 'first_opened_at');
                v_last := rport_ingest_time(it, 'last_opened_at');
                v_conn := rport_ingest_time(it, 'last_connection_at');
                IF NOT rport_ingest_claim(it, 'port_use') THEN
                    out_status := 'duplicate';
                ELSE
                    INSERT INTO public_port_use AS p (tenant_id, port, protocol, tunnels_opened, connections,
                            first_opened_at, last_opened_at, last_connection_at, last_client_id, last_scheme, opened_by)
                    VALUES (it ->> 'tenant_id', rport_ingest_integer(it, 'port', 1, 65535, NULL), v_protocol,
                            rport_ingest_integer(it, 'tunnels_opened', 0, 1000000000, 0),
                            rport_ingest_integer(it, 'connections', 0, 1000000000, 0), v_first, v_last, v_conn,
                            CASE WHEN it ? 'client_id' THEN rport_ingest_text(it, 'client_id', 200, true) ELSE '' END,
                            CASE WHEN it ? 'scheme' THEN rport_ingest_text(it, 'scheme', 50, true) ELSE '' END, v_by)
                    ON CONFLICT (tenant_id, port, protocol) DO UPDATE SET
                        tunnels_opened = p.tunnels_opened + EXCLUDED.tunnels_opened,
                        connections = p.connections + EXCLUDED.connections,
                        first_opened_at = least(p.first_opened_at, EXCLUDED.first_opened_at),
                        last_opened_at = greatest(p.last_opened_at, EXCLUDED.last_opened_at),
                        last_connection_at = greatest(p.last_connection_at, EXCLUDED.last_connection_at),
                        last_client_id = CASE WHEN EXCLUDED.last_opened_at >= coalesce(p.last_opened_at, EXCLUDED.last_opened_at)
                                              THEN EXCLUDED.last_client_id ELSE p.last_client_id END,
                        last_scheme = CASE WHEN EXCLUDED.last_opened_at >= coalesce(p.last_opened_at, EXCLUDED.last_opened_at)
                                           THEN EXCLUDED.last_scheme ELSE p.last_scheme END,
                        opened_by = CASE WHEN EXCLUDED.last_opened_at >= coalesce(p.last_opened_at, EXCLUDED.last_opened_at)
                                         THEN EXCLUDED.opened_by ELSE p.opened_by END;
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

-- rport_operator_port_use: a page (p_limit 1 to 500 rows from p_offset) of the organizations' ports, by last
-- connection, newest first (ports without one last, by their last open), with the organization's name and in total
-- how many match. NULL arguments don't filter; p_since keeps the ports opened or connected to since then.
CREATE FUNCTION rport_operator_port_use(p_org text, p_since timestamptz, p_limit integer, p_offset integer)
    RETURNS TABLE (org text, org_name text, port integer, protocol text, tunnels_opened bigint, connections bigint,
                   first_opened_at timestamptz, last_opened_at timestamptz, last_connection_at timestamptz,
                   last_client_id text, last_scheme text, opened_by text, total bigint)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.cross_tenant_read', true);
BEGIN
    PERFORM rport_operator_reader();
    PERFORM set_config('rport.cross_tenant_read', 'on', true);
    RETURN QUERY
    WITH f AS (
        SELECT u.*, count(*) OVER () AS n_total FROM public_port_use u
        WHERE left(u.tenant_id, 1) <> '_'
          AND (p_org IS NULL OR u.tenant_id = p_org)
          AND (p_since IS NULL OR u.last_opened_at >= p_since OR u.last_connection_at >= p_since)
        ORDER BY u.last_connection_at DESC NULLS LAST, u.last_opened_at DESC NULLS LAST, u.tenant_id, u.port, u.protocol
        LIMIT least(greatest(coalesce(p_limit, 50), 1), 500) OFFSET greatest(coalesce(p_offset, 0), 0)
    )
    SELECT f.tenant_id, t.name, f.port, f.protocol, f.tunnels_opened, f.connections, f.first_opened_at,
           f.last_opened_at, f.last_connection_at, f.last_client_id, f.last_scheme, f.opened_by, f.n_total
    FROM f JOIN tenants t ON t.id = f.tenant_id
    ORDER BY f.last_connection_at DESC NULLS LAST, f.last_opened_at DESC NULLS LAST, f.tenant_id, f.port, f.protocol;
    PERFORM set_config('rport.cross_tenant_read', coalesce(prev, ''), true);
END
$$;

-- Both are granted explicitly: ingest_port_use to device roles (postgres.PortUseDeviceFunctions,
-- migrate.GrantDevice; never here, so a device process of an earlier release, which would refuse a SECURITY DEFINER
-- function it doesn't know, keeps starting) and to the application role (migrate.GrantApp, for nodes with storage
-- role "all"); the operator read to the application role.
REVOKE EXECUTE ON FUNCTION ingest_port_use(jsonb), rport_operator_port_use(text, timestamptz, integer, integer) FROM PUBLIC;

-- the application roles (those that run the operator reads of migration 1750) get both now, so a plain "rportd
-- migrate" serves them before --grant-to runs again
DO $$
DECLARE r record;
BEGIN
    FOR r IN SELECT DISTINCT a.grantee::regrole AS role
             FROM pg_proc p, aclexplode(p.proacl) a
             WHERE p.oid = 'rport_operator_usage_days(date, date)'::regprocedure
               AND a.grantee <> p.proowner AND a.grantee <> 0 AND a.privilege_type = 'EXECUTE'
    LOOP
        EXECUTE format('GRANT EXECUTE ON FUNCTION ingest_port_use(jsonb), '
                       'rport_operator_port_use(text, timestamptz, integer, integer) TO %s', r.role);
    END LOOP;
END
$$;
