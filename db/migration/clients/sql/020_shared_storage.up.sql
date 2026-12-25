-- Shared storage (server/sharedstorage; Postgres 2620_shared_storage): one storage place per organization that its
-- devices copy into and its people open as a drive. place is '' (not chosen yet), 'procy' (Procy storage) or
-- 'location' (location_id, one of the organization's key-based storage locations); folder is "" or ends with "/".
-- off_since is when it was turned off (NULL while on or never on).
CREATE TABLE shared_storage (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    enabled BOOLEAN NOT NULL DEFAULT 0,
    name TEXT NOT NULL,
    place TEXT NOT NULL DEFAULT '',
    location_id TEXT NOT NULL DEFAULT '',
    folder TEXT NOT NULL DEFAULT '',
    off_since DATETIME,
    created_at DATETIME NOT NULL,
    created_by TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    PRIMARY KEY (tenant_id),
    CHECK (place IN ('', 'procy', 'location'))
);

-- Who may use shared storage besides administrators: a user group, a folder ("" = everything) and read or write.
CREATE TABLE shared_storage_rules (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    group_name TEXT NOT NULL,
    folder TEXT NOT NULL DEFAULT '',
    access TEXT NOT NULL,
    PRIMARY KEY (tenant_id, id),
    CHECK (access IN ('read', 'write'))
);
CREATE UNIQUE INDEX shared_storage_rules_group_folder ON shared_storage_rules (tenant_id, group_name, folder);

-- A person's shared storage drive (procy mount shared) on their computer: opened, heard of at each token, ended by
-- them or disconnected by an administrator (ended_by).
CREATE TABLE shared_storage_sessions (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    username TEXT NOT NULL,
    computer TEXT NOT NULL DEFAULT '',
    mount TEXT NOT NULL DEFAULT '',
    read_only BOOLEAN NOT NULL DEFAULT 0,
    bytes_written INTEGER NOT NULL DEFAULT 0,
    bytes_read INTEGER NOT NULL DEFAULT 0,
    opened_at DATETIME NOT NULL,
    seen_at DATETIME NOT NULL,
    ended_at DATETIME,
    ended_by TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX shared_storage_sessions_user ON shared_storage_sessions (tenant_id, username);
