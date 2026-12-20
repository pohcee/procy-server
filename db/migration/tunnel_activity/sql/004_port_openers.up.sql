-- Who opened public ports (standalone; Postgres keeps the same in migration 2060): one row per organization, user,
-- device, port and protocol, with how often and when last, who (api, device, stored), the IP list's class at the
-- last open ('', 'no_list', 'too_wide') and, for a remote refused at a device's connect, the code. Times are Unix
-- nanoseconds (UTC). Kept 35 days after the last open (deleted by the server as it writes).
CREATE TABLE public_port_openers (
    tenant_id      TEXT    NOT NULL DEFAULT 'default',
    username       TEXT    NOT NULL DEFAULT '',
    client_id      TEXT    NOT NULL DEFAULT '',
    port           INTEGER NOT NULL,
    protocol       TEXT    NOT NULL,
    opened_by      TEXT    NOT NULL DEFAULT 'unknown',
    acl_class      TEXT    NOT NULL DEFAULT '',
    refused        TEXT    NOT NULL DEFAULT '',
    times          INTEGER NOT NULL DEFAULT 0,
    last_opened_at INTEGER NOT NULL,
    PRIMARY KEY (tenant_id, username, client_id, port, protocol)
);
CREATE INDEX public_port_openers_last ON public_port_openers (tenant_id, last_opened_at);
