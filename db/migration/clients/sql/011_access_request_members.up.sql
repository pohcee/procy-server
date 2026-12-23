-- Access requests: the devices that matched a client group that needs approval. A device keeps needing approval
-- under that group's policy while it is a member, also after what it reports no longer matches the group, until an
-- administrator releases it (left_at: when the server saw it no longer match; released: let go, kept so that the
-- device's credential doesn't hold it again). Deleted with the policy.
--
-- client_auth_id is the device's credential when it became a member. While it wasn't shared with another device that
-- isn't held (auth_shared), a new client ID that signs in with it is held too (via_auth): the same machine.
-- mailed_on, audit_day and audit_count limit the administrators' mail and the audit entries of a device that flips.
CREATE TABLE access_request_members (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    group_id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    since DATETIME NOT NULL,
    left_at DATETIME,
    client_auth_id TEXT NOT NULL DEFAULT '',
    auth_shared BOOLEAN NOT NULL DEFAULT 0,
    via_auth BOOLEAN NOT NULL DEFAULT 0,
    released BOOLEAN NOT NULL DEFAULT 0,
    mailed_on TEXT NOT NULL DEFAULT '',
    audit_day TEXT NOT NULL DEFAULT '',
    audit_count INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, group_id, client_id)
);
CREATE INDEX access_request_members_client ON access_request_members (tenant_id, client_id);
CREATE INDEX access_request_members_auth ON access_request_members (tenant_id, client_auth_id);
-- the devices of a credential, when a membership begins
CREATE INDEX IF NOT EXISTS clients_by_auth_id ON clients (tenant_id, client_auth_id);
