-- Local doors (server/doors): connections to listen on the entry client reach target behind the exit client. Both
-- sites' configs must name the door too; this row is what they must match. sources is a JSON array of CIDRs.
CREATE TABLE doors (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    name TEXT NOT NULL,
    entry_client_id TEXT NOT NULL,
    listen TEXT NOT NULL,
    sources TEXT NOT NULL DEFAULT '[]',
    exit_client_id TEXT NOT NULL,
    target TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL,
    created_by TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    PRIMARY KEY (tenant_id, id),
    CHECK (entry_client_id <> exit_client_id)
);
-- one door per address of an entry client (listen is normalized)
CREATE UNIQUE INDEX doors_listen ON doors (tenant_id, entry_client_id, listen);
CREATE INDEX doors_exit ON doors (tenant_id, exit_client_id);

-- A door goes with either of its devices, as the rows of 005_remote_access. A later migration that rebuilds clients
-- must create this trigger again.
CREATE TRIGGER clients_delete_doors AFTER DELETE ON clients
BEGIN
    DELETE FROM doors WHERE tenant_id = OLD.tenant_id AND (entry_client_id = OLD.id OR exit_client_id = OLD.id);
END;
