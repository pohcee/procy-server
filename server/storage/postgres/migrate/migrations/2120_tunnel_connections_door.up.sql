-- Tunnel activity of connections through a local door (protocol 'door'): from a LAN machine to the entry client, recorded
-- by the entry client's node. SQLite keeps the same in tunnel_activity/005_door.
ALTER TABLE tunnel_connections DROP CONSTRAINT tunnel_connections_protocol_check;
ALTER TABLE tunnel_connections ADD CONSTRAINT tunnel_connections_protocol_check
    CHECK (protocol IN ('tcp', 'udp', 'proxy', 'connect', 'door')) NOT VALID; -- validated by 2125, without the exclusive lock

-- ingest_tunnel_connections as in migration 2000, and protocol may be 'door'. Replaced in place (same signature), so its
-- grants to the device roles and the application role stay.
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
