-- Cloud storage (server/cloudstorage): storage locations (a Google Cloud Storage bucket and how devices reach it),
-- copies of a device's folder or shared drive to a location, cloud drives of a location on a device, and the last
-- status each device reported. secret is the service-account key, encrypted with the vault's key; '' in device mode.
CREATE TABLE storage_locations (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    name TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'gcs',
    bucket TEXT NOT NULL,
    prefix TEXT NOT NULL DEFAULT '',
    access TEXT NOT NULL,
    secret TEXT NOT NULL DEFAULT '',
    key_email TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL,
    created_by TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    PRIMARY KEY (tenant_id, id),
    CHECK (access IN ('key', 'device'))
);

CREATE TABLE storage_copies (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    location_id TEXT NOT NULL,
    source_kind TEXT NOT NULL,
    source_path TEXT NOT NULL,
    credential_id INTEGER NOT NULL DEFAULT 0,
    prefix TEXT NOT NULL DEFAULT '',
    direction TEXT NOT NULL,
    deletions TEXT NOT NULL DEFAULT '',
    conflicts TEXT NOT NULL DEFAULT '',
    interval_s INTEGER NOT NULL,
    window_from TEXT NOT NULL DEFAULT '',
    window_to TEXT NOT NULL DEFAULT '',
    rate_kbps INTEGER NOT NULL DEFAULT 0,
    skip TEXT NOT NULL DEFAULT '[]',
    max_delete_pct INTEGER NOT NULL,
    paused BOOLEAN NOT NULL DEFAULT 0,
    run_requested_at DATETIME,
    continue_requested_at DATETIME,
    created_at DATETIME NOT NULL,
    created_by TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    PRIMARY KEY (tenant_id, id),
    -- a location in use can't be deleted
    FOREIGN KEY (tenant_id, location_id) REFERENCES storage_locations (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX storage_copies_client ON storage_copies (tenant_id, client_id);
CREATE INDEX storage_copies_location ON storage_copies (tenant_id, location_id);

CREATE TABLE storage_drives (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    location_id TEXT NOT NULL,
    prefix TEXT NOT NULL DEFAULT '',
    mount TEXT NOT NULL,
    read_only BOOLEAN NOT NULL DEFAULT 0,
    cache_max_mb INTEGER NOT NULL,
    cache_min_free_mb INTEGER NOT NULL,
    cache_age_h INTEGER NOT NULL,
    save_after_s INTEGER NOT NULL,
    fresh_s INTEGER NOT NULL,
    all_users BOOLEAN NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL,
    created_by TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, location_id) REFERENCES storage_locations (tenant_id, id) ON DELETE RESTRICT
);
-- one drive per drive letter or folder of a device (mount is normalized: letters in capitals)
CREATE UNIQUE INDEX storage_drives_mount ON storage_drives (tenant_id, client_id, mount);
CREATE INDEX storage_drives_location ON storage_drives (tenant_id, location_id);

-- The last report of each item of a device (kind 'copy' or 'drive', id its id) and of the device itself (kind
-- 'device', id the client id): info is the report's JSON, seen_at when it came; accept the JSON of the device's answer
-- to the last put_storage, accepted_at when it came.
CREATE TABLE storage_status (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    client_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    id TEXT NOT NULL,
    info TEXT NOT NULL DEFAULT '',
    seen_at DATETIME,
    accept TEXT NOT NULL DEFAULT '',
    accepted_at DATETIME,
    PRIMARY KEY (tenant_id, client_id, kind, id),
    CHECK (kind IN ('copy', 'drive', 'device'))
);

-- The cloud storage of a device goes with it, as its doors (009_doors). A later migration that rebuilds clients must
-- create this trigger again.
CREATE TRIGGER clients_delete_storage AFTER DELETE ON clients
BEGIN
    DELETE FROM storage_copies WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
    DELETE FROM storage_drives WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
    DELETE FROM storage_status WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
END;
