-- Access requests (server/accessrequests, stream B): a client group whose devices need an approved request (a row of
-- access_request_policies means the setting is on), and the requests, with their decision and end. Only the
-- application role reads them (API processes); device processes don't, so there is no device function or grant.
-- Times of approvals are set and compared with now() of this database, the one clock every node shares.
CREATE TABLE access_request_policies (
    tenant_id      text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    group_id       text        NOT NULL,
    approver_group text        NOT NULL DEFAULT '',
    max_minutes    integer     NOT NULL CHECK (max_minutes BETWEEN 5 AND 10080),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    updated_by     text        NOT NULL,
    PRIMARY KEY (tenant_id, group_id)
);
SELECT rport_enable_rls('access_request_policies');

CREATE TABLE access_requests (
    tenant_id     text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id            text        NOT NULL,
    client_id     text        NOT NULL,
    requested_by  text        NOT NULL,
    service_host  text        NOT NULL DEFAULT '',
    service_port  integer     NOT NULL DEFAULT 0 CHECK (service_port BETWEEN 0 AND 65535),
    reason        text        NOT NULL CHECK (length(reason) <= 2000),
    minutes       integer     NOT NULL,
    state         text        NOT NULL CHECK (state IN ('pending', 'approved', 'denied', 'cancelled', 'expired')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    decided_by    text        NOT NULL DEFAULT '',
    decided_at    timestamptz,
    comment       text        NOT NULL DEFAULT '' CHECK (length(comment) <= 2000),
    starts_at     timestamptz,
    ends_at       timestamptz,
    ended_at      timestamptz,
    ended_by      text        NOT NULL DEFAULT '',
    end_reason    text        NOT NULL DEFAULT '',
    first_used_at timestamptz,
    end_logged    boolean     NOT NULL DEFAULT false,
    PRIMARY KEY (tenant_id, id),
    -- nobody decides their own request
    CHECK (decided_by = '' OR decided_by <> requested_by)
);
SELECT rport_enable_rls('access_requests');
CREATE INDEX access_requests_user ON access_requests (tenant_id, requested_by, client_id, state);
CREATE INDEX access_requests_state ON access_requests (tenant_id, state, end_logged);

-- device_access_policies: the client groups of p_tenant that need approved access requests, for the device
-- processes (which read no table): they refuse public port tunnels to those groups' devices. No row: none.
CREATE FUNCTION device_access_policies(p_tenant text) RETURNS TABLE (group_id text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    RETURN QUERY SELECT p.group_id FROM access_request_policies p WHERE p.tenant_id = p_tenant;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;
-- Granted to device roles by migrate.GrantDevice (postgres.AccessRequestsDeviceFunctions), never here: a device
-- process of the previous release refuses a SECURITY DEFINER function it doesn't know. Until it is granted, device
-- processes find no group that needs approval, and the API refuses to turn the setting on.
REVOKE EXECUTE ON FUNCTION device_access_policies(text) FROM PUBLIC;
