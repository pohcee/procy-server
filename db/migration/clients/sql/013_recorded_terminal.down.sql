-- Back to release 1: requests of other kinds than 'device' can't be kept (the older table can't hold their marker),
-- and they would let nothing through there anyway.
-- Release 1 lets a running approval of the device through wherever it is: in an organization with a group that allows
-- recorded terminals only, the running device approvals end (they were of a recorded terminal there), and people ask
-- again.
UPDATE access_requests SET ended_at = strftime('%Y-%m-%d %H:%M:%f', 'now'), ended_by = 'rportd migrate', end_reason = 'revoked'
WHERE kind = 'device' AND state = 'approved' AND ended_at IS NULL AND datetime(ends_at) > datetime('now')
    AND tenant_id IN (SELECT tenant_id FROM access_request_policies WHERE recorded_terminal_only);
ALTER TABLE access_request_policies DROP COLUMN recorded_terminal_only;
CREATE TABLE access_requests_old (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    requested_by TEXT NOT NULL,
    service_host TEXT NOT NULL DEFAULT '',
    service_port INTEGER NOT NULL DEFAULT 0,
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
    CHECK (decided_by = '' OR decided_by <> requested_by),
    CHECK (service_port BETWEEN 0 AND 65535)
);
INSERT INTO access_requests_old (tenant_id, id, client_id, requested_by, service_host, service_port, reason, minutes,
    asked_minutes, state, created_at, decided_by, decided_at, comment, starts_at, ends_at, ended_at, ended_by, end_reason,
    first_used_at, end_logged)
SELECT tenant_id, id, client_id, requested_by, service_host, service_port, reason, minutes, asked_minutes, state, created_at,
    decided_by, decided_at, comment, starts_at, ends_at, ended_at, ended_by, end_reason, first_used_at, end_logged
FROM access_requests WHERE kind = 'device';
DROP TABLE access_requests;
ALTER TABLE access_requests_old RENAME TO access_requests;
CREATE INDEX access_requests_user ON access_requests (tenant_id, requested_by, client_id, state);
CREATE INDEX access_requests_state ON access_requests (tenant_id, state, end_logged);
