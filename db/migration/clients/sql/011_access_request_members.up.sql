-- Access requests: the devices that matched a client group that needs approval. A device keeps needing approval
-- under that group's policy while it is a member, also after what it reports no longer matches the group, until an
-- administrator releases it (left_at: when the server saw it no longer match). Deleted with the policy.
CREATE TABLE access_request_members (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    group_id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    since DATETIME NOT NULL,
    left_at DATETIME,
    PRIMARY KEY (tenant_id, group_id, client_id)
);
CREATE INDEX access_request_members_client ON access_request_members (tenant_id, client_id);
