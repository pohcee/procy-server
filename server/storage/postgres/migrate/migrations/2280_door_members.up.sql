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

-- A device that is deleted while it is the first entry (exit) of a door that has others of that role: the next one
-- moves up before the cascade, so that the door stays. The last entry or exit still takes the door with it.
CREATE FUNCTION door_members_promote() RETURNS trigger
    LANGUAGE plpgsql SET search_path = public, pg_temp AS $$
BEGIN
    UPDATE doors d SET entry_client_id = m.client_id
        FROM (SELECT DISTINCT ON (door_id) door_id, client_id FROM door_members
              WHERE tenant_id = OLD.tenant_id AND role = 'entry' ORDER BY door_id, position) m
        WHERE d.tenant_id = OLD.tenant_id AND d.id = m.door_id AND d.entry_client_id = OLD.id;
    UPDATE doors d SET exit_client_id = m.client_id
        FROM (SELECT DISTINCT ON (door_id) door_id, client_id FROM door_members
              WHERE tenant_id = OLD.tenant_id AND role = 'exit' ORDER BY door_id, position) m
        WHERE d.tenant_id = OLD.tenant_id AND d.id = m.door_id AND d.exit_client_id = OLD.id;
    -- the one that moved up is no longer an extra
    DELETE FROM door_members dm USING doors d
        WHERE dm.tenant_id = OLD.tenant_id AND d.tenant_id = dm.tenant_id AND d.id = dm.door_id
          AND ((dm.role = 'entry' AND d.entry_client_id = dm.client_id) OR (dm.role = 'exit' AND d.exit_client_id = dm.client_id));
    RETURN OLD;
END
$$;
CREATE TRIGGER clients_promote_door_members BEFORE DELETE ON clients
    FOR EACH ROW EXECUTE FUNCTION door_members_promote();
