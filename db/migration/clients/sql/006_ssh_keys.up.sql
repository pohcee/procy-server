-- Personal SSH keys of API users (server/sshkeys). secret is encrypted with the vault's key; everything else is
-- readable without it. The users may be stored elsewhere: the server deletes and renames with them.
CREATE TABLE user_ssh_keys (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id TEXT NOT NULL DEFAULT 'default',
    username TEXT NOT NULL,
    name TEXT NOT NULL,
    login TEXT NOT NULL DEFAULT '',
    public_key TEXT NOT NULL,
    fingerprint TEXT NOT NULL,
    has_passphrase BOOLEAN NOT NULL DEFAULT 0,
    is_default BOOLEAN NOT NULL DEFAULT 0,
    secret TEXT NOT NULL CHECK (secret <> ''),
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL,
    last_used_at DATETIME NULL,
    -- a key without a passphrase is good only as long as the mark of its user (below) has this id
    choice TEXT NOT NULL DEFAULT '',
    UNIQUE (tenant_id, username, fingerprint)
);
-- at most one default per user
CREATE UNIQUE INDEX user_ssh_keys_default ON user_ssh_keys (tenant_id, username) WHERE is_default;

-- The username a user last chose to sign in with, per device and target.
CREATE TABLE user_ssh_logins (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    username TEXT NOT NULL,
    client_id TEXT NOT NULL,
    host TEXT NOT NULL,
    port INTEGER NOT NULL,
    login TEXT NOT NULL,
    PRIMARY KEY (tenant_id, username, client_id, host, port)
);
-- As clients_delete_remote_access (005). A later migration that rebuilds clients must create this trigger again.
CREATE TRIGGER clients_delete_ssh_logins AFTER DELETE ON clients
BEGIN
    DELETE FROM user_ssh_logins WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
END;

-- Who chose how a user signs in, with digests of the name, password hash and second factor (sshkeys.choice).
CREATE TABLE user_foreign_passwords (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    username TEXT NOT NULL,
    mark TEXT NOT NULL,
    PRIMARY KEY (tenant_id, username)
);
