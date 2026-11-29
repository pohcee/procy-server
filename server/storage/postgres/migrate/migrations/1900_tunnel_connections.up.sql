-- Tunnel activity (spec 2026-11-28-tunnel-activity-design): one row per connection (TCP), flow (UDP) or proxied
-- connection to a tunnel, or per (tunnel, source address, minute) of denied attempts, as the node holding the
-- tunnel saw it. Written by the node when the connection opens and again when it ends, with the same conn_key
-- (ingest_tunnel_connections, below). Kept 30 days (cluster upkeep). Only addresses, ports, counts and timing:
-- nothing from inside the connection.
CREATE TABLE tunnel_connections (
    tenant_id       text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id              bigserial   NOT NULL,
    conn_key        text        NOT NULL CHECK (length(conn_key) BETWEEN 1 AND 200),
    node_id         text        NOT NULL DEFAULT '',
    client_id       text        NOT NULL,
    tunnel_id       text        NOT NULL DEFAULT '',
    protocol        text        NOT NULL CHECK (protocol IN ('tcp', 'udp', 'proxy')),
    scheme          text        NOT NULL DEFAULT '',
    local_port      integer     NOT NULL DEFAULT 0 CHECK (local_port BETWEEN 0 AND 65535),
    remote          text        NOT NULL DEFAULT '',
    source_ip       inet        NOT NULL,
    source_port     integer     NOT NULL DEFAULT 0 CHECK (source_port BETWEEN 0 AND 65535),
    status          text        NOT NULL CHECK (status IN ('allowed', 'denied', 'failed')),
    reason          text        NOT NULL DEFAULT '',
    attempts        integer     NOT NULL DEFAULT 1 CHECK (attempts >= 1),
    started_at      timestamptz NOT NULL,
    ended_at        timestamptz NULL,
    bytes_to_device bigint      NOT NULL DEFAULT 0 CHECK (bytes_to_device >= 0),
    bytes_to_user   bigint      NOT NULL DEFAULT 0 CHECK (bytes_to_user >= 0),
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, conn_key)
);
CREATE INDEX tunnel_connections_started ON tunnel_connections (tenant_id, started_at DESC);
CREATE INDEX tunnel_connections_client ON tunnel_connections (tenant_id, client_id, started_at DESC);
CREATE INDEX tunnel_connections_node ON tunnel_connections (node_id, started_at DESC);
SELECT rport_enable_rls('tunnel_connections');

-- rport_ingest_integer returns the integer field f of it (dflt when it is missing or null), or raises (caught per
-- item) when it isn't a whole JSON number between lo and hi.
CREATE FUNCTION rport_ingest_integer(it jsonb, f text, lo bigint, hi bigint, dflt bigint) RETURNS bigint
    LANGUAGE plpgsql IMMUTABLE AS $$
DECLARE v numeric;
BEGIN
    IF NOT it ? f OR jsonb_typeof(it -> f) = 'null' THEN
        RETURN dflt;
    END IF;
    IF jsonb_typeof(it -> f) <> 'number' THEN
        RAISE EXCEPTION '% must be a number', f USING ERRCODE = 'data_exception';
    END IF;
    v := (it ->> f)::numeric;
    IF v <> trunc(v) OR v < lo OR v > hi THEN
        RAISE EXCEPTION '% must be a whole number from % to %', f, lo, hi USING ERRCODE = 'data_exception';
    END IF;
    RETURN v::bigint;
END
$$;

-- ingest_tunnel_connections stores the tunnel connections a node recorded. Item fields: tenant_id, key (the
-- write's own key, 1 to 200 characters: the open and the end of one connection are two writes), conn_key (the
-- connection's key, 1 to 200), client_id (1 to 200), protocol ('tcp', 'udp' or 'proxy'), source_ip (one address),
-- status ('allowed', 'denied' or 'failed'), started_at (RFC 3339) and, optional, node_id (up to 200), tunnel_id (up
-- to 50), scheme (up to 50), remote (up to 300), reason (up to 200), local_port and source_port (0 to 65535),
-- attempts (1 to 1000000000, default 1), ended_at (null or missing: still open), bytes_to_device and bytes_to_user
-- (0 to 2^60). started_at must be within the last 90 days (a connection may stay open past the 30-day retention,
-- which counts from its end) and at most an hour ahead; ended_at at most an hour ahead and not before started_at.
--
-- Writes are upserts by (tenant_id, conn_key): a write updates the end, status (allowed to failed only), reason,
-- attempts and bytes of a connection that hasn't ended and was written by the same node_id, and changes nothing
-- otherwise (reported 'duplicate'), so a write without ended_at never undoes one with it and shipping a write again
-- changes nothing. The node_id check guards against mixed-up keys, not against a hostile caller: node_id comes from
-- the batch, and a compromised device process can write any device data (design, "blast radius"), tunnel
-- activity included. No idempotency key is claimed
-- (ingest_keys): the upsert is idempotent by itself, and the two writes of a connection must both apply.
CREATE FUNCTION ingest_tunnel_connections(batch jsonb) RETURNS TABLE (out_key text, out_status text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev_tenant text := current_setting('rport.tenant_id', true); it jsonb; why text;
        v_protocol text; v_status text; v_ip inet; v_started timestamptz; v_ended timestamptz;
BEGIN
    PERFORM rport_ingest_batch(batch);
    FOR it IN SELECT e FROM jsonb_array_elements(batch) AS e LOOP
        out_key := coalesce(it ->> 'key', '');
        out_status := 'applied';
        why := rport_ingest_item(it);
        IF why IS NULL THEN
            BEGIN
                v_protocol := rport_ingest_text(it, 'protocol', 10);
                IF v_protocol NOT IN ('tcp', 'udp', 'proxy') THEN
                    RAISE EXCEPTION 'protocol must be tcp, udp or proxy' USING ERRCODE = 'data_exception';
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
                INSERT INTO tunnel_connections (tenant_id, conn_key, node_id, client_id, tunnel_id, protocol, scheme,
                        local_port, remote, source_ip, source_port, status, reason, attempts, started_at, ended_at,
                        bytes_to_device, bytes_to_user)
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
                        rport_ingest_integer(it, 'bytes_to_user', 0, 1152921504606846976, 0))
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

-- Functions are executable by PUBLIC by default. This one is granted explicitly: to device roles
-- (postgres.TunnelActivityDeviceFunctions, migrate.GrantDevice) and to the application role (migrate.GrantApp, for
-- nodes with storage role "all"). A device role of an older release, which doesn't know it, must not get it.
REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM PUBLIC;
