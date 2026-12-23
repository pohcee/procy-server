-- Recorded terminal approvals (server/accessrequests, stream H). A request has a kind: 'device' (release 1) or
-- 'recorded_terminal'. Servers of release 1 read service_host and service_port as the scope of every request, so a
-- request of another kind keeps service_host '' and service_port -1 there (a service that covers nothing) and its own
-- scope in kind_service_host and kind_service_port. The CHECKs of access_requests are in the table, so it is rebuilt.
CREATE TABLE access_requests_new (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    requested_by TEXT NOT NULL,
    service_host TEXT NOT NULL DEFAULT '',
    service_port INTEGER NOT NULL DEFAULT 0,
    kind TEXT NOT NULL DEFAULT 'device',
    kind_service_host TEXT NOT NULL DEFAULT '',
    kind_service_port INTEGER NOT NULL DEFAULT 0,
    reason TEXT NOT NULL,
    minutes INTEGER NOT NULL,
    asked_minutes INTEGER NOT NULL DEFAULT 0,
    state TEXT NOT NULL,
    created_at DATETIME NOT NULL,
    decided_by TEXT NOT NULL DEFAULT '',
    decided_at DATETIME,
    comment TEXT NOT NULL DEFAULT '',
    starts_at DATETIME,
    ends_at DATETIME,
    ended_at DATETIME,
    ended_by TEXT NOT NULL DEFAULT '',
    end_reason TEXT NOT NULL DEFAULT '',
    first_used_at DATETIME,
    end_logged BOOLEAN NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, id),
    CHECK (state IN ('pending', 'approved', 'denied', 'cancelled', 'expired')),
    -- nobody decides their own request
    CHECK (decided_by = '' OR decided_by <> requested_by),
    CHECK (kind <> ''),
    CHECK (kind_service_port BETWEEN 0 AND 65535),
    -- a device request is in the service columns; any other kind covers nothing for a server of release 1
    CHECK (kind = 'device' AND service_port BETWEEN 0 AND 65535 AND kind_service_host = '' AND kind_service_port = 0
        OR kind <> 'device' AND service_host = '' AND service_port = -1)
);
INSERT INTO access_requests_new (tenant_id, id, client_id, requested_by, service_host, service_port, reason, minutes,
    asked_minutes, state, created_at, decided_by, decided_at, comment, starts_at, ends_at, ended_at, ended_by, end_reason,
    first_used_at, end_logged)
SELECT tenant_id, id, client_id, requested_by, service_host, service_port, reason, minutes, asked_minutes, state, created_at,
    decided_by, decided_at, comment, starts_at, ends_at, ended_at, ended_by, end_reason, first_used_at, end_logged
FROM access_requests;
DROP TABLE access_requests;
ALTER TABLE access_requests_new RENAME TO access_requests;
CREATE INDEX access_requests_user ON access_requests (tenant_id, requested_by, client_id, state);
CREATE INDEX access_requests_state ON access_requests (tenant_id, state, end_logged);

-- the client group's approvals are of recorded terminals only
ALTER TABLE access_request_policies ADD COLUMN recorded_terminal_only BOOLEAN NOT NULL DEFAULT 0;
