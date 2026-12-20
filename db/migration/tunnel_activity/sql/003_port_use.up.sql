-- Public-port use (standalone; Postgres keeps the same in migration 2010): one row per organization, port and
-- protocol, with how often a tunnel was opened on the port and how many connections it let in. Times are Unix
-- nanoseconds (UTC). Kept without a time limit.
CREATE TABLE public_port_use (
    tenant_id          TEXT    NOT NULL DEFAULT 'default',
    port               INTEGER NOT NULL,
    protocol           TEXT    NOT NULL,
    tunnels_opened     INTEGER NOT NULL DEFAULT 0,
    connections        INTEGER NOT NULL DEFAULT 0,
    first_opened_at    INTEGER NULL,
    last_opened_at     INTEGER NULL,
    last_connection_at INTEGER NULL,
    last_client_id     TEXT    NOT NULL DEFAULT '',
    last_scheme        TEXT    NOT NULL DEFAULT '',
    opened_by          TEXT    NOT NULL DEFAULT 'unknown',
    PRIMARY KEY (tenant_id, port, protocol)
);
CREATE INDEX public_port_use_last_connection ON public_port_use (last_connection_at DESC);
