-- Direct connections (server/directconn; standalone, Postgres keeps the same in migration 2690): each organization's
-- public keys that tokens are signed with, and the origins of the web pages that may ask (JSON). No row: none.
CREATE TABLE direct_connections (
    tenant_id TEXT PRIMARY KEY,
    setting TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL DEFAULT ''
);

-- What is set of one device (JSON of server/directconn Device): the program that web pages reach, and a UDP port that the
-- site forwards to it; and what the device said last (JSON), after its settings and at a check.
CREATE TABLE direct_devices (
    tenant_id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    setting TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    PRIMARY KEY (tenant_id, client_id)
);
CREATE TABLE direct_reports (
    tenant_id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    state TEXT NOT NULL DEFAULT '',
    state_at DATETIME,
    checked TEXT NOT NULL DEFAULT '',
    checked_at DATETIME,
    PRIMARY KEY (tenant_id, client_id)
);

-- What is of a device goes with it. A later migration that rebuilds clients must create this trigger again.
CREATE TRIGGER clients_delete_direct AFTER DELETE ON clients
BEGIN
    DELETE FROM direct_devices WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
    DELETE FROM direct_reports WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
END;

-- How the connections of a tunnel between devices go: 'relay' through the server, 'direct_first', 'direct'.
ALTER TABLE doors ADD COLUMN path TEXT NOT NULL DEFAULT 'relay';
