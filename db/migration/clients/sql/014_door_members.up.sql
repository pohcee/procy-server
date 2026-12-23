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

-- A device that is deleted while it is the first entry (exit) of a door that has others of that role: the next one
-- moves up, so that the door stays and clients_delete_doors leaves it alone. The last entry or exit still takes the
-- door with it. Only for a device that is the first entry or exit of a door (by index: a purge of thousands of devices
-- in no door costs nothing here).
CREATE TRIGGER clients_promote_door_members BEFORE DELETE ON clients
WHEN EXISTS (SELECT 1 FROM doors WHERE tenant_id = OLD.tenant_id AND entry_client_id = OLD.id)
    OR EXISTS (SELECT 1 FROM doors WHERE tenant_id = OLD.tenant_id AND exit_client_id = OLD.id)
BEGIN
    UPDATE doors SET entry_client_id = (
            SELECT m.client_id FROM door_members m
            WHERE m.tenant_id = doors.tenant_id AND m.door_id = doors.id AND m.role = 'entry'
            ORDER BY m.position LIMIT 1)
        WHERE tenant_id = OLD.tenant_id AND entry_client_id = OLD.id AND EXISTS (
            SELECT 1 FROM door_members m WHERE m.tenant_id = doors.tenant_id AND m.door_id = doors.id AND m.role = 'entry');
    UPDATE doors SET exit_client_id = (
            SELECT m.client_id FROM door_members m
            WHERE m.tenant_id = doors.tenant_id AND m.door_id = doors.id AND m.role = 'exit'
            ORDER BY m.position LIMIT 1)
        WHERE tenant_id = OLD.tenant_id AND exit_client_id = OLD.id AND EXISTS (
            SELECT 1 FROM door_members m WHERE m.tenant_id = doors.tenant_id AND m.door_id = doors.id AND m.role = 'exit');
    -- the one that moved up is no longer an extra
    DELETE FROM door_members WHERE tenant_id = OLD.tenant_id AND EXISTS (
        SELECT 1 FROM doors d WHERE d.tenant_id = door_members.tenant_id AND d.id = door_members.door_id
            AND ((door_members.role = 'entry' AND d.entry_client_id = door_members.client_id)
                OR (door_members.role = 'exit' AND d.exit_client_id = door_members.client_id)));
END;
