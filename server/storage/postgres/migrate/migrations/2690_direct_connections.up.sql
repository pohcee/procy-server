-- Direct connections (server/directconn): each organization's public keys that tokens are signed with, and the origins
-- of the web pages that may ask. No row: none, and nobody is introduced to the organization's devices.
CREATE TABLE direct_connections (
    tenant_id  text        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    setting    jsonb       NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by text        NOT NULL DEFAULT '' CHECK (length(updated_by) <= 255)
);
SELECT rport_enable_rls('direct_connections');

-- What is set of one device (JSON of server/directconn Device as text): the program that web pages reach, and a UDP port
-- that the site forwards to it. No row: none. Only the application role reads and writes it: the api processes send each
-- device its settings.
CREATE TABLE direct_devices (
    tenant_id  text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    client_id  text        NOT NULL,
    setting    text        NOT NULL,
    updated_at timestamptz NOT NULL,
    updated_by text        NOT NULL,
    PRIMARY KEY (tenant_id, client_id),
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE
);
SELECT rport_enable_rls('direct_devices');
SELECT rport_track_changes('direct_devices', 'direct_devices', 'client_id');
SELECT rport_track_changes('direct_connections', 'direct_connections', 'tenant_id');

-- What such a device said last (JSON as text), after its settings and at a check.
CREATE TABLE direct_reports (
    tenant_id  text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    client_id  text        NOT NULL,
    state      text        NOT NULL DEFAULT '',
    state_at   timestamptz,
    checked    text        NOT NULL DEFAULT '',
    checked_at timestamptz,
    PRIMARY KEY (tenant_id, client_id),
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE
);
SELECT rport_enable_rls('direct_reports');

-- How the connections of a tunnel between devices go: through the server, directly when that works, or only directly.
ALTER TABLE doors ADD COLUMN path text NOT NULL DEFAULT 'relay' CHECK (path IN ('relay', 'direct_first', 'direct'));

-- The functions of migrations 2110 and 2281 return no path: they leave out the doors that may only be direct, so that a
-- device process that doesn't know of them never sends their connections through itself. Otherwise as they were.
CREATE OR REPLACE FUNCTION device_entry_doors(p_tenant text, p_client_id text)
    RETURNS TABLE (id text, name text, entry_client_id text, listen text, sources jsonb, exit_client_id text,
                  target text, enabled boolean, created_at timestamptz, created_by text, updated_at timestamptz,
                  updated_by text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    RETURN QUERY SELECT d.id, d.name, d.entry_client_id, d.listen, d.sources, d.exit_client_id, d.target, d.enabled,
                        d.created_at, d.created_by, d.updated_at, d.updated_by
                 FROM doors d WHERE d.tenant_id = p_tenant AND d.entry_client_id = p_client_id AND d.path <> 'direct'
                 ORDER BY d.name COLLATE "C", d.id;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

CREATE OR REPLACE FUNCTION device_door(p_tenant text, p_id text)
    RETURNS TABLE (id text, name text, entry_client_id text, listen text, sources jsonb, exit_client_id text,
                  target text, enabled boolean, created_at timestamptz, created_by text, updated_at timestamptz,
                  updated_by text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    RETURN QUERY SELECT d.id, d.name, d.entry_client_id, d.listen, d.sources, d.exit_client_id, d.target, d.enabled,
                        d.created_at, d.created_by, d.updated_at, d.updated_by
                 FROM doors d WHERE d.tenant_id = p_tenant AND d.id = p_id AND d.path <> 'direct';
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

CREATE OR REPLACE FUNCTION device_member_entry_doors(p_tenant text, p_client_id text)
    RETURNS TABLE (id text, name text, entry_client_id text, listen text, sources jsonb, exit_client_id text,
                  target text, enabled boolean, created_at timestamptz, created_by text, updated_at timestamptz,
                  updated_by text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    RETURN QUERY SELECT d.id, d.name, d.entry_client_id, d.listen, d.sources, d.exit_client_id, d.target, d.enabled,
                        d.created_at, d.created_by, d.updated_at, d.updated_by
                 FROM doors d JOIN door_members m ON m.tenant_id = d.tenant_id AND m.door_id = d.id
                 WHERE d.tenant_id = p_tenant AND m.client_id = p_client_id AND m.role = 'entry' AND d.path <> 'direct'
                 ORDER BY d.name COLLATE "C", d.id;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

-- device_entry_doors_path: the doors of p_tenant of which p_client_id is an entry (the first or another), with their path.
CREATE FUNCTION device_entry_doors_path(p_tenant text, p_client_id text)
    RETURNS TABLE (id text, name text, entry_client_id text, listen text, sources jsonb, exit_client_id text,
                  target text, enabled boolean, created_at timestamptz, created_by text, updated_at timestamptz,
                  updated_by text, path text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    RETURN QUERY SELECT d.id, d.name, d.entry_client_id, d.listen, d.sources, d.exit_client_id, d.target, d.enabled,
                        d.created_at, d.created_by, d.updated_at, d.updated_by, d.path
                 FROM doors d WHERE d.tenant_id = p_tenant AND (d.entry_client_id = p_client_id OR EXISTS (
                     SELECT 1 FROM door_members m WHERE m.tenant_id = d.tenant_id AND m.door_id = d.id
                         AND m.client_id = p_client_id AND m.role = 'entry'))
                 ORDER BY d.name COLLATE "C", d.id;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

-- device_door_path: the door p_id of p_tenant, with its path.
CREATE FUNCTION device_door_path(p_tenant text, p_id text)
    RETURNS TABLE (id text, name text, entry_client_id text, listen text, sources jsonb, exit_client_id text,
                  target text, enabled boolean, created_at timestamptz, created_by text, updated_at timestamptz,
                  updated_by text, path text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    RETURN QUERY SELECT d.id, d.name, d.entry_client_id, d.listen, d.sources, d.exit_client_id, d.target, d.enabled,
                        d.created_at, d.created_by, d.updated_at, d.updated_by, d.path
                 FROM doors d WHERE d.tenant_id = p_tenant AND d.id = p_id;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

-- Granted to device roles by migrate.GrantDevice (postgres.DoorPathsDeviceFunctions), never here, as those of 2110.
REVOKE EXECUTE ON FUNCTION device_entry_doors_path(text, text), device_door_path(text, text) FROM PUBLIC;

-- How a connection's bytes go: 'direct' between its two ends, which count them, '' through the server.
ALTER TABLE tunnel_connections ADD COLUMN path text NOT NULL DEFAULT '' CHECK (path IN ('', 'direct'));

-- ingest_tunnel_connections as in migration 2120, with path, which a later write may set. Replaced in place (same
-- signature), so its grants stay.
CREATE OR REPLACE FUNCTION ingest_tunnel_connections(batch jsonb) RETURNS TABLE (out_key text, out_status text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev_tenant text := current_setting('rport.tenant_id', true); it jsonb; why text;
        v_protocol text; v_status text; v_ip inet; v_started timestamptz; v_ended timestamptz; v_encryption text; v_path text;
BEGIN
    PERFORM rport_ingest_batch(batch);
    FOR it IN SELECT e FROM jsonb_array_elements(batch) AS e LOOP
        out_key := coalesce(it ->> 'key', '');
        out_status := 'applied';
        why := rport_ingest_item(it);
        IF why IS NULL THEN
            BEGIN
                v_protocol := rport_ingest_text(it, 'protocol', 10);
                IF v_protocol NOT IN ('tcp', 'udp', 'proxy', 'connect', 'door') THEN
                    RAISE EXCEPTION 'protocol must be tcp, udp, proxy, connect or door' USING ERRCODE = 'data_exception';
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
                v_path := CASE WHEN it ? 'path' THEN rport_ingest_text(it, 'path', 10, true) ELSE '' END;
                IF v_path NOT IN ('', 'direct') THEN
                    RAISE EXCEPTION 'path must be direct' USING ERRCODE = 'data_exception';
                END IF;
                INSERT INTO tunnel_connections (tenant_id, conn_key, node_id, client_id, tunnel_id, protocol, scheme,
                        local_port, remote, source_ip, source_port, status, reason, attempts, started_at, ended_at,
                        bytes_to_device, bytes_to_user, username, encryption, path)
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
                        v_encryption, v_path)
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
                    bytes_to_user = greatest(tunnel_connections.bytes_to_user, EXCLUDED.bytes_to_user),
                    path = CASE WHEN EXCLUDED.path <> '' THEN EXCLUDED.path ELSE tunnel_connections.path END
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
