-- Credentials of devices (server/credentials). secret is encrypted with the vault's key; everything else is readable
-- without it. settings is a JSON document (host, port, first_command).
CREATE TABLE client_credentials (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id TEXT NOT NULL DEFAULT 'default',
    client_id TEXT NOT NULL,
    type TEXT NOT NULL CHECK (type IN ('ssh', 'rdp')),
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
CREATE INDEX client_credentials_client ON client_credentials (tenant_id, client_id);
-- at most one default per type and device
CREATE UNIQUE INDEX client_credentials_default ON client_credentials (tenant_id, client_id, type) WHERE is_default;

-- SSH host keys remembered per device and target (server/knownhosts). public_key is in the SSH wire format.
CREATE TABLE client_known_hosts (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    client_id TEXT NOT NULL,
    host TEXT NOT NULL,
    port INTEGER NOT NULL,
    algorithm TEXT NOT NULL,
    fingerprint TEXT NOT NULL,
    public_key BLOB NOT NULL,
    added_by TEXT NOT NULL,
    added_at DATETIME NOT NULL,
    PRIMARY KEY (tenant_id, client_id, host, port)
);

-- Both go with their device. A trigger, not a foreign key: foreign keys are not enforced on this database, and
-- clients are saved with INSERT OR REPLACE, which would cascade. REPLACE doesn't fire delete triggers (recursive_triggers
-- is off). A later migration that rebuilds clients must create this trigger again.
CREATE TRIGGER clients_delete_remote_access AFTER DELETE ON clients
BEGIN
    DELETE FROM client_credentials WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
    DELETE FROM client_known_hosts WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
END;

-- Preferences of API users (server/preferences), one JSON document each.
CREATE TABLE user_preferences (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    username TEXT NOT NULL,
    document TEXT NOT NULL,
    PRIMARY KEY (tenant_id, username)
);
