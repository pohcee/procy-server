-- Access requests (server/accessrequests): a client group whose devices need an approved request (a row of
-- access_request_policies means the setting is on), and the requests, with their decision and end. Times are UTC.
CREATE TABLE access_request_policies (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    group_id TEXT NOT NULL,
    approver_group TEXT NOT NULL DEFAULT '',
    max_minutes INTEGER NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    PRIMARY KEY (tenant_id, group_id),
    CHECK (max_minutes BETWEEN 5 AND 10080)
);

CREATE TABLE access_requests (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    requested_by TEXT NOT NULL,
    service_host TEXT NOT NULL DEFAULT '',
    service_port INTEGER NOT NULL DEFAULT 0,
    reason TEXT NOT NULL,
    minutes INTEGER NOT NULL,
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
    CHECK (service_port BETWEEN 0 AND 65535)
);
CREATE INDEX access_requests_user ON access_requests (tenant_id, requested_by, client_id, state);
CREATE INDEX access_requests_state ON access_requests (tenant_id, state, end_logged);
