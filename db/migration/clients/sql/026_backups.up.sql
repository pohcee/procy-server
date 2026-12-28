-- Backups (server/cloudstorage Backup): add-only locations and locations without a key (access 'key' with keyless:
-- the server's account for customers; the CHECK of access stays), backups of a device's folder, their runs, the sets
-- the server found complete and recorded with their objects (it deletes only those, by generation), and alerts that
-- wait to be sent. A backup's status rows are kind 'copy': devices report it as a copy.
ALTER TABLE storage_locations ADD COLUMN add_only BOOLEAN NOT NULL DEFAULT 0;
ALTER TABLE storage_locations ADD COLUMN keyless BOOLEAN NOT NULL DEFAULT 0;

CREATE TABLE storage_backups (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    location_id TEXT NOT NULL,
    name TEXT NOT NULL,
    prefix TEXT NOT NULL DEFAULT '',
    source_path TEXT NOT NULL,
    pattern TEXT NOT NULL DEFAULT '*',
    settle_s INTEGER NOT NULL DEFAULT 600,
    rate_kbps INTEGER NOT NULL DEFAULT 0,
    skip TEXT NOT NULL DEFAULT '[]',
    keep_weekly INTEGER NOT NULL DEFAULT 4,
    keep_latest INTEGER NOT NULL DEFAULT 0,
    alert_after_h INTEGER NOT NULL DEFAULT 192,
    paused BOOLEAN NOT NULL DEFAULT 0,
    run_requested_at DATETIME,
    resumed_at DATETIME,
    late_since DATETIME,
    created_at DATETIME NOT NULL,
    created_by TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    profile_id TEXT NOT NULL DEFAULT '',
    profile_item_id TEXT NOT NULL DEFAULT '',
    profile_folder TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, location_id) REFERENCES storage_locations (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX storage_backups_client ON storage_backups (tenant_id, client_id);
CREATE INDEX storage_backups_location ON storage_backups (tenant_id, location_id);
CREATE UNIQUE INDEX storage_backups_profile ON storage_backups (tenant_id, profile_id, profile_item_id, client_id) WHERE profile_id <> '';

CREATE TABLE storage_backup_runs (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    backup_id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    requested_at DATETIME NOT NULL,
    requested_by TEXT NOT NULL DEFAULT '',
    schedule_id TEXT NOT NULL DEFAULT '',
    job_id TEXT NOT NULL DEFAULT '',
    job_jid TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL,
    set_name TEXT NOT NULL DEFAULT '',
    made_at DATETIME,
    files INTEGER NOT NULL DEFAULT 0,
    bytes INTEGER NOT NULL DEFAULT 0,
    started_at DATETIME,
    finished_at DATETIME,
    message TEXT NOT NULL DEFAULT '',
    claim_until DATETIME,
    job_done BOOLEAN NOT NULL DEFAULT 0,
    verifying_since DATETIME,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, backup_id) REFERENCES storage_backups (tenant_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX storage_backup_runs_requested ON storage_backup_runs (tenant_id, backup_id, requested_at);

CREATE TABLE storage_backup_sets (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    backup_id TEXT NOT NULL,
    run_id TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    location_id TEXT NOT NULL,
    bucket TEXT NOT NULL,
    prefix TEXT NOT NULL,
    made_at DATETIME NOT NULL,
    completed_at DATETIME NOT NULL,
    files INTEGER NOT NULL,
    bytes INTEGER NOT NULL,
    state TEXT NOT NULL,
    kept_as TEXT NOT NULL DEFAULT '',
    accepted BOOLEAN NOT NULL DEFAULT 0,
    smaller BOOLEAN NOT NULL DEFAULT 0,
    deleted_at DATETIME,
    message TEXT NOT NULL DEFAULT '',
    retry_at DATETIME,
    claim_until DATETIME,
    attempts INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, backup_id) REFERENCES storage_backups (tenant_id, id) ON DELETE CASCADE,
    CHECK (state IN ('complete', 'smaller', 'deleting', 'deleted'))
);
CREATE UNIQUE INDEX storage_backup_sets_place ON storage_backup_sets (tenant_id, backup_id, bucket, prefix, name);

CREATE TABLE storage_backup_objects (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    set_id TEXT NOT NULL,
    name TEXT NOT NULL,
    generation INTEGER NOT NULL,
    size INTEGER NOT NULL,
    PRIMARY KEY (tenant_id, set_id, name, generation),
    FOREIGN KEY (tenant_id, set_id) REFERENCES storage_backup_sets (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX storage_backup_objects_name ON storage_backup_objects (tenant_id, name, generation);

CREATE TABLE storage_backup_alerts (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    backup_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    set_name TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL,
    sent_at DATETIME,
    claim_until DATETIME,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, backup_id) REFERENCES storage_backups (tenant_id, id) ON DELETE CASCADE
);

-- What a backup has goes with it (foreign keys aren't enforced in these databases), and a device's backups with it,
-- as its copies (018_storage). The sets in the bucket stay.
CREATE TRIGGER storage_backups_delete AFTER DELETE ON storage_backups
BEGIN
    DELETE FROM storage_backup_runs WHERE tenant_id = OLD.tenant_id AND backup_id = OLD.id;
    DELETE FROM storage_backup_sets WHERE tenant_id = OLD.tenant_id AND backup_id = OLD.id;
    DELETE FROM storage_backup_alerts WHERE tenant_id = OLD.tenant_id AND backup_id = OLD.id;
    DELETE FROM storage_status WHERE tenant_id = OLD.tenant_id AND client_id = OLD.client_id AND kind = 'copy' AND id = OLD.id;
END;
CREATE TRIGGER storage_backup_sets_delete AFTER DELETE ON storage_backup_sets
BEGIN
    DELETE FROM storage_backup_objects WHERE tenant_id = OLD.tenant_id AND set_id = OLD.id;
END;
CREATE TRIGGER clients_delete_backups AFTER DELETE ON clients
BEGIN
    DELETE FROM storage_backups WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
END;
