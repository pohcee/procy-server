-- Failover for tunnels between devices (server/doors; clients.db 014_door_members): a door's entry and exit devices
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
DECLARE
    first_of text[];
BEGIN
    -- the organization is being deleted: everything of it goes, nothing moves up
    IF NOT EXISTS (SELECT 1 FROM tenants WHERE id = OLD.tenant_id) THEN
        RETURN OLD;
    END IF;
    -- only the doors the device is the first entry or exit of change (by index: a purge of thousands of devices
    -- in no door costs nothing here)
    first_of := ARRAY(SELECT id FROM doors WHERE tenant_id = OLD.tenant_id AND entry_client_id = OLD.id
                      UNION SELECT id FROM doors WHERE tenant_id = OLD.tenant_id AND exit_client_id = OLD.id);
    IF cardinality(first_of) = 0 THEN
        RETURN OLD;
    END IF;
    -- in a statement that deletes several devices, the next one must be neither this one nor one deleted before it
    -- (its member row goes only at the end of the statement, with the foreign key's cascade)
    UPDATE doors d SET entry_client_id = m.client_id
        FROM (SELECT DISTINCT ON (dm.door_id) dm.door_id, dm.client_id FROM door_members dm
              WHERE dm.tenant_id = OLD.tenant_id AND dm.door_id = ANY (first_of) AND dm.role = 'entry'
                AND dm.client_id <> OLD.id
                AND EXISTS (SELECT 1 FROM clients c WHERE c.tenant_id = dm.tenant_id AND c.id = dm.client_id)
              ORDER BY dm.door_id, dm.position) m
        WHERE d.tenant_id = OLD.tenant_id AND d.id = m.door_id AND d.entry_client_id = OLD.id;
    UPDATE doors d SET exit_client_id = m.client_id
        FROM (SELECT DISTINCT ON (dm.door_id) dm.door_id, dm.client_id FROM door_members dm
              WHERE dm.tenant_id = OLD.tenant_id AND dm.door_id = ANY (first_of) AND dm.role = 'exit'
                AND dm.client_id <> OLD.id
                AND EXISTS (SELECT 1 FROM clients c WHERE c.tenant_id = dm.tenant_id AND c.id = dm.client_id)
              ORDER BY dm.door_id, dm.position) m
        WHERE d.tenant_id = OLD.tenant_id AND d.id = m.door_id AND d.exit_client_id = OLD.id;
    -- the one that moved up is no longer an extra
    DELETE FROM door_members dm USING doors d
        WHERE dm.tenant_id = OLD.tenant_id AND dm.door_id = ANY (first_of) AND d.tenant_id = dm.tenant_id AND d.id = dm.door_id
          AND ((dm.role = 'entry' AND d.entry_client_id = dm.client_id) OR (dm.role = 'exit' AND d.exit_client_id = dm.client_id));
    RETURN OLD;
END
$$;
CREATE TRIGGER clients_promote_door_members BEFORE DELETE ON clients
    FOR EACH ROW EXECUTE FUNCTION door_members_promote();
