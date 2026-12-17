-- Credentials for Windows shares (type smb), whose settings may also name a share. SQLite can't change a CHECK, so the
-- table is built again.
DROP TRIGGER clients_delete_remote_access;
CREATE TABLE client_credentials_new (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id TEXT NOT NULL DEFAULT 'default',
    client_id TEXT NOT NULL,
    type TEXT NOT NULL CHECK (type IN ('ssh', 'rdp', 'smb')),
    username TEXT NOT NULL DEFAULT '',
    domain TEXT NOT NULL DEFAULT '',
    label TEXT NOT NULL DEFAULT '',
    secret_kind TEXT NOT NULL CHECK (secret_kind IN ('none', 'password', 'private_key')),
    has_passphrase BOOLEAN NOT NULL DEFAULT 0,
    fingerprint TEXT NOT NULL DEFAULT '',
    is_default BOOLEAN NOT NULL DEFAULT 0,
    required_group TEXT NOT NULL DEFAULT '',
    settings TEXT NOT NULL DEFAULT '{}',
    secret TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL,
    created_by TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    CHECK ((secret = '') = (secret_kind = 'none'))
);
INSERT INTO client_credentials_new (id, tenant_id, client_id, type, username, domain, label, secret_kind, has_passphrase, fingerprint, is_default,
    required_group, settings, secret, created_at, created_by, updated_at, updated_by)
SELECT id, tenant_id, client_id, type, username, domain, label, secret_kind, has_passphrase, fingerprint, is_default,
    required_group, settings, secret, created_at, created_by, updated_at, updated_by
FROM client_credentials;
-- an id is never used again, also not that of a deleted credential
UPDATE sqlite_sequence SET seq = max(seq, coalesce((SELECT seq FROM sqlite_sequence WHERE name = 'client_credentials'), 0))
WHERE name = 'client_credentials_new';
DROP TABLE client_credentials;
ALTER TABLE client_credentials_new RENAME TO client_credentials;
CREATE INDEX client_credentials_client ON client_credentials (tenant_id, client_id);
-- at most one default per type and device
CREATE UNIQUE INDEX client_credentials_default ON client_credentials (tenant_id, client_id, type) WHERE is_default;

-- as in 005
CREATE TRIGGER clients_delete_remote_access AFTER DELETE ON clients
BEGIN
    DELETE FROM client_credentials WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
    DELETE FROM client_known_hosts WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
END;
