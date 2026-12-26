-- Procy storage (server/procystorage): per organization, the bytes last measured in its folder of the operator's
-- bucket, the bytes written since as reported, whether it is over its limit, the warning level already mailed, and
-- when its folder is to be deleted; and the bucket's usage logs already counted. Postgres: migration 2630.
CREATE TABLE procy_storage_orgs (
    organization_id TEXT NOT NULL PRIMARY KEY CHECK (organization_id <> ''),
    measured_bytes INTEGER NOT NULL DEFAULT 0,
    measured_at DATETIME NULL,
    reported_bytes INTEGER NOT NULL DEFAULT 0,
    is_full INTEGER NOT NULL DEFAULT 0,
    warned INTEGER NOT NULL DEFAULT 0 CHECK (warned IN (0, 80, 100)),
    delete_after DATETIME NULL,
    delete_reason TEXT NOT NULL DEFAULT '',
    deleted_at DATETIME NULL
);

CREATE TABLE procy_storage_logs (
    name TEXT NOT NULL PRIMARY KEY,
    ingested_at DATETIME NOT NULL
);
