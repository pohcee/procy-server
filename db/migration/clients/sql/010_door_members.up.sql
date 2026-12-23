-- Failover for tunnels between devices (server/doors): a door's entry and exit devices after the first of each role,
-- whose first stay in doors.entry_client_id and doors.exit_client_id (a process from before reads a working door
-- with one of each). position is the place in the role's list, from 1.
CREATE TABLE door_members (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    door_id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('entry', 'exit')),
    position INTEGER NOT NULL CHECK (position >= 1),
    PRIMARY KEY (tenant_id, door_id, client_id),
    UNIQUE (tenant_id, door_id, role, position)
);
CREATE INDEX door_members_client ON door_members (tenant_id, client_id);

-- A device that is deleted leaves the doors it is a member of; the doors whose first entry or exit it is go with it
-- (clients_delete_doors). A door that is deleted takes its members with it. A later migration that rebuilds clients
-- or doors must create these triggers again.
CREATE TRIGGER clients_delete_door_members AFTER DELETE ON clients
BEGIN
    DELETE FROM door_members WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
END;
CREATE TRIGGER doors_delete_members AFTER DELETE ON doors
BEGIN
    DELETE FROM door_members WHERE tenant_id = OLD.tenant_id AND door_id = OLD.id;
END;
