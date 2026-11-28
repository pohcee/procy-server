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
