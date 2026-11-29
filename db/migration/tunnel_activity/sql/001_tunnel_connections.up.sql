-- Tunnel activity (standalone; Postgres keeps the same in migration 1900): one row per connection (TCP), flow
-- (UDP) or proxied connection to a tunnel, or per (tunnel, source address, minute) of denied attempts. Times are
-- Unix nanoseconds (UTC). Kept 30 days.
CREATE TABLE tunnel_connections (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id       TEXT    NOT NULL DEFAULT 'default',
    conn_key        TEXT    NOT NULL,
    node_id         TEXT    NOT NULL DEFAULT '',
    client_id       TEXT    NOT NULL,
    tunnel_id       TEXT    NOT NULL DEFAULT '',
    protocol        TEXT    NOT NULL,
    scheme          TEXT    NOT NULL DEFAULT '',
    local_port      INTEGER NOT NULL DEFAULT 0,
    remote          TEXT    NOT NULL DEFAULT '',
    source_ip       TEXT    NOT NULL,
    source_port     INTEGER NOT NULL DEFAULT 0,
    status          TEXT    NOT NULL,
    reason          TEXT    NOT NULL DEFAULT '',
    attempts        INTEGER NOT NULL DEFAULT 1,
    started_at      INTEGER NOT NULL,
    ended_at        INTEGER NULL,
    bytes_to_device INTEGER NOT NULL DEFAULT 0,
    bytes_to_user   INTEGER NOT NULL DEFAULT 0,
    UNIQUE (tenant_id, conn_key)
);
CREATE INDEX tunnel_connections_started ON tunnel_connections (tenant_id, started_at DESC);
CREATE INDEX tunnel_connections_client ON tunnel_connections (tenant_id, client_id, started_at DESC);
CREATE INDEX tunnel_connections_retention ON tunnel_connections (started_at);
