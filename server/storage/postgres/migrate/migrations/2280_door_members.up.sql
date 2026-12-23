-- Failover for tunnels between devices (server/doors; clients.db 010_door_members): a door's entry and exit devices
-- after the first of each role, whose first stay in doors.entry_client_id and doors.exit_client_id, so that a process
-- from before reads a working door with one of each. position is the place in the role's list, from 1. Deleting the
-- door deletes its members; deleting a device takes it out of the doors it is a member of (the doors whose first
-- entry or exit it is go with it, as before).
CREATE TABLE door_members (
    tenant_id text    NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    door_id   text    NOT NULL,
    client_id text    NOT NULL,
    role      text    NOT NULL CHECK (role IN ('entry', 'exit')),
    position  integer NOT NULL CHECK (position >= 1),
    PRIMARY KEY (tenant_id, door_id, client_id),
    UNIQUE (tenant_id, door_id, role, position),
    FOREIGN KEY (tenant_id, door_id) REFERENCES doors (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX door_members_client ON door_members (tenant_id, client_id);
SELECT rport_enable_rls('door_members');
