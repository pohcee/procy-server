-- Credentials and known hosts of devices, and preferences of users (clients.db 005_remote_access). Only api processes
-- use them: the device role gets no function that reads them.

-- secret is encrypted with the organization's vault key; everything else is readable without it. settings is a JSON
-- document written and read as text. They belong to a clients row: the store creates it for a device that only a
-- device process reported (client_state). Deleting or moving the device deletes them.
CREATE TABLE client_credentials (
    tenant_id      text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id             bigserial   NOT NULL,
    client_id      text        NOT NULL,
    type           text        NOT NULL CHECK (type IN ('ssh', 'rdp')),
    username       text        NOT NULL DEFAULT '',
    domain         text        NOT NULL DEFAULT '',
    label          text        NOT NULL DEFAULT '',
    secret_kind    text        NOT NULL CHECK (secret_kind IN ('none', 'password', 'private_key')),
    has_passphrase boolean     NOT NULL DEFAULT false,
    fingerprint    text        NOT NULL DEFAULT '',
    is_default     boolean     NOT NULL DEFAULT false,
    required_group text        NOT NULL DEFAULT '',
    settings       text        NOT NULL DEFAULT '{}',
    secret         text        NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL,
    created_by     text        NOT NULL,
    updated_at     timestamptz NOT NULL,
    updated_by     text        NOT NULL,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE,
    CHECK ((secret = '') = (secret_kind = 'none'))
);
CREATE INDEX client_credentials_client ON client_credentials (tenant_id, client_id);
-- at most one default per type and device
CREATE UNIQUE INDEX client_credentials_default ON client_credentials (tenant_id, client_id, type) WHERE is_default;
SELECT rport_enable_rls('client_credentials');

-- SSH host keys remembered per device and target; public_key is in the SSH wire format.
CREATE TABLE client_known_hosts (
    tenant_id   text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    client_id   text        NOT NULL,
    host        text        NOT NULL,
    port        integer     NOT NULL,
    algorithm   text        NOT NULL,
    fingerprint text        NOT NULL,
    public_key  bytea       NOT NULL,
    added_by    text        NOT NULL,
    added_at    timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, client_id, host, port),
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE
);
SELECT rport_enable_rls('client_known_hosts');

-- One JSON document per user, written and read as text.
CREATE TABLE user_preferences (
    tenant_id text NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    username  text NOT NULL,
    document  text NOT NULL,
    PRIMARY KEY (tenant_id, username),
    FOREIGN KEY (tenant_id, username) REFERENCES users (tenant_id, username) ON DELETE CASCADE ON UPDATE CASCADE
);
SELECT rport_enable_rls('user_preferences');
