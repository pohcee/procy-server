-- Direct connections (server/directconn): each organization's public keys that tokens are signed with, and the origins
-- of the web pages that may ask. No row: none, and nobody is introduced to the organization's devices.
CREATE TABLE direct_connections (
    tenant_id  text        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    setting    jsonb       NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by text        NOT NULL DEFAULT '' CHECK (length(updated_by) <= 255)
);
SELECT rport_enable_rls('direct_connections');
