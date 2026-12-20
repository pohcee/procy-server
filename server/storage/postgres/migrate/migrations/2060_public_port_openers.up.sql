-- Who opened public ports (connections step 2, I-6): one row per organization, user, device, port and protocol, with
-- how often and when last, who (api, device, stored, unknown), the IP list's class at the last open ('', 'no_list',
-- 'too_wide') and, for a remote refused at a device's connect, the code. For the organization's administrators (the
-- impact list of the public ports setting), read under row-level security. Kept 35 days after the last open (the
-- cluster upkeep deletes older rows).
CREATE TABLE public_port_openers (
    tenant_id      text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    username       text        NOT NULL DEFAULT '' CHECK (length(username) <= 255),
    client_id      text        NOT NULL DEFAULT '' CHECK (length(client_id) <= 200),
    port           integer     NOT NULL CHECK (port BETWEEN 1 AND 65535),
    protocol       text        NOT NULL CHECK (protocol IN ('tcp', 'udp')),
    opened_by      text        NOT NULL DEFAULT 'unknown' CHECK (opened_by IN ('api', 'device', 'stored', 'unknown')),
    acl_class      text        NOT NULL DEFAULT '' CHECK (acl_class IN ('', 'no_list', 'too_wide')),
    refused        text        NOT NULL DEFAULT '' CHECK (length(refused) <= 100),
    times          bigint      NOT NULL DEFAULT 0 CHECK (times >= 0),
    last_opened_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, username, client_id, port, protocol)
);
CREATE INDEX public_port_openers_last ON public_port_openers (tenant_id, last_opened_at DESC);
SELECT rport_enable_rls('public_port_openers');

-- ingest_port_openers adds what a node counted to the openers' rows. Item fields: tenant_id, key (1 to 200
-- characters, claimed in ingest_keys as kind 'port_opener': an item shipped again adds nothing and is reported
-- 'duplicate'), port (1 to 65535), protocol ('tcp' or 'udp'), last_opened_at (RFC 3339, within the last 90 days) and,
-- optional, username (up to 255), client_id (up to 200), opened_by, acl_class ('', 'no_list' or 'too_wide'), refused
-- (up to 100) and times (0 to 10^9). Times add up; the latest open's opened_by, acl_class and refused win.
CREATE FUNCTION ingest_port_openers(batch jsonb) RETURNS TABLE (out_key text, out_status text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev_tenant text := current_setting('rport.tenant_id', true); it jsonb; why text;
        v_protocol text; v_by text; v_class text; v_last timestamptz;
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
                v_class := CASE WHEN it ? 'acl_class' THEN rport_ingest_text(it, 'acl_class', 20, true) ELSE '' END;
                IF v_class NOT IN ('', 'no_list', 'too_wide') THEN
                    RAISE EXCEPTION 'acl_class must be empty, no_list or too_wide' USING ERRCODE = 'data_exception';
                END IF;
                v_last := rport_ingest_time(it, 'last_opened_at');
                IF v_last IS NULL THEN
                    RAISE EXCEPTION 'last_opened_at is required' USING ERRCODE = 'data_exception';
                END IF;
                IF NOT rport_ingest_claim(it, 'port_opener') THEN
                    out_status := 'duplicate';
                ELSE
                    INSERT INTO public_port_openers AS o (tenant_id, username, client_id, port, protocol, opened_by,
                            acl_class, refused, times, last_opened_at)
                    VALUES (it ->> 'tenant_id',
                            CASE WHEN it ? 'username' THEN rport_ingest_text(it, 'username', 255, true) ELSE '' END,
                            CASE WHEN it ? 'client_id' THEN rport_ingest_text(it, 'client_id', 200, true) ELSE '' END,
                            rport_ingest_integer(it, 'port', 1, 65535, NULL), v_protocol, v_by, v_class,
                            CASE WHEN it ? 'refused' THEN rport_ingest_text(it, 'refused', 100, true) ELSE '' END,
                            rport_ingest_integer(it, 'times', 0, 1000000000, 0), v_last)
                    ON CONFLICT (tenant_id, username, client_id, port, protocol) DO UPDATE SET
                        times = o.times + EXCLUDED.times,
                        opened_by = CASE WHEN EXCLUDED.last_opened_at >= o.last_opened_at THEN EXCLUDED.opened_by ELSE o.opened_by END,
                        acl_class = CASE WHEN EXCLUDED.last_opened_at >= o.last_opened_at THEN EXCLUDED.acl_class ELSE o.acl_class END,
                        refused = CASE WHEN EXCLUDED.last_opened_at >= o.last_opened_at THEN EXCLUDED.refused ELSE o.refused END,
                        last_opened_at = greatest(o.last_opened_at, EXCLUDED.last_opened_at);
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

-- Granted explicitly: to device roles (postgres.PublicPortsDeviceFunctions, migrate.GrantDevice; never here, as in
-- 2010) and to the application role (migrate.GrantApp, for nodes with storage role "all").
REVOKE EXECUTE ON FUNCTION ingest_port_openers(jsonb) FROM PUBLIC;

-- the application roles get it now, so a plain "rportd migrate" serves them before --grant-to runs again
DO $$
DECLARE r record;
BEGIN
    FOR r IN SELECT DISTINCT a.grantee::regrole AS role
             FROM pg_proc p, aclexplode(p.proacl) a
             WHERE p.oid = 'rport_operator_usage_days(date, date)'::regprocedure
               AND a.grantee <> p.proowner AND a.grantee <> 0 AND a.privilege_type = 'EXECUTE'
    LOOP
        EXECUTE format('GRANT EXECUTE ON FUNCTION ingest_port_openers(jsonb) TO %s', r.role);
    END LOOP;
END
$$;
