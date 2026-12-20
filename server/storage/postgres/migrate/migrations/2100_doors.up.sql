-- Local doors (server/doors, clients.db 009_doors): connections to listen on the entry client reach target behind the
-- exit client. Both sites' configs must name the door too; this row is what they must match. sources is a JSON array of
-- CIDRs. A door belongs to the clients rows of both its devices: the store creates them for devices that only a device
-- process reported (client_state). Deleting either device deletes the door.
CREATE TABLE doors (
    tenant_id       text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id              text        NOT NULL,
    name            text        NOT NULL,
    entry_client_id text        NOT NULL,
    listen          text        NOT NULL,
    sources         jsonb       NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(sources) = 'array'),
    exit_client_id  text        NOT NULL,
    target          text        NOT NULL,
    enabled         boolean     NOT NULL DEFAULT true,
    created_at      timestamptz NOT NULL,
    created_by      text        NOT NULL,
    updated_at      timestamptz NOT NULL,
    updated_by      text        NOT NULL,
    PRIMARY KEY (tenant_id, id),
    -- one door per address of an entry client (listen is normalized)
    CONSTRAINT doors_listen UNIQUE (tenant_id, entry_client_id, listen),
    CHECK (entry_client_id <> exit_client_id),
    FOREIGN KEY (tenant_id, entry_client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, exit_client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX doors_exit ON doors (tenant_id, exit_client_id);
SELECT rport_enable_rls('doors');
