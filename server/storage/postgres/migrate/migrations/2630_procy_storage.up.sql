-- Procy storage (server/procystorage): the bucket this server's operator runs as a place of organizations' shared
-- storage, one folder per organization (<procy_prefix><organization id>/). Files go between devices or people's
-- computers and Google; the server keeps only what it measured and when an organization's folder is to be deleted.
--
-- procy_storage_orgs: per organization, the bytes last measured (hourly) and the bytes written since as Procy clients
-- and devices report them (the estimate is their sum), whether the organization is over its limit (full: write access
-- is no longer handed out), the warning level already mailed (80 or 100, so each crossing is mailed once), and when
-- its folder is to be deleted (30 days after the organization was deleted or stopped using Procy storage). Rows are
-- of the system tenant, like org_deletions: they outlive the organization, whose folder is deleted after it.
-- procy_storage_logs: the usage logs of the bucket already counted (downloads and requests per organization).
--
-- No grant here: the application role gets the tables like every other (migrate.GrantApp); device processes don't
-- use them. A node of the previous release beside this one, and going back to it, need nothing: it reads none of
-- these tables and doesn't send the new metrics.
CREATE TABLE procy_storage_orgs (
    tenant_id       text        NOT NULL DEFAULT '_system' REFERENCES tenants (id) ON DELETE CASCADE CHECK (tenant_id = '_system'),
    organization_id text        NOT NULL CHECK (organization_id <> ''),
    measured_bytes  bigint      NOT NULL DEFAULT 0,
    measured_at     timestamptz NULL,
    reported_bytes  bigint      NOT NULL DEFAULT 0,
    is_full         boolean     NOT NULL DEFAULT false,
    warned          smallint    NOT NULL DEFAULT 0 CHECK (warned IN (0, 80, 100)),
    delete_after    timestamptz NULL,
    delete_reason   text        NOT NULL DEFAULT '',
    deleted_at      timestamptz NULL,
    PRIMARY KEY (tenant_id, organization_id)
);
CREATE INDEX procy_storage_orgs_due ON procy_storage_orgs (tenant_id, delete_after) WHERE delete_after IS NOT NULL;
SELECT rport_enable_rls('procy_storage_orgs');

CREATE TABLE procy_storage_logs (
    tenant_id   text        NOT NULL DEFAULT '_system' REFERENCES tenants (id) ON DELETE CASCADE CHECK (tenant_id = '_system'),
    name        text        NOT NULL,
    ingested_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, name)
);
SELECT rport_enable_rls('procy_storage_logs');

-- Metering of Procy storage: shared_storage_bytes (a gauge of bytes stored, the day's highest, reported in
-- byte-months like the recordings), shared_storage_download_bytes and shared_storage_requests (counters, from the
-- bucket's usage logs). All three go through ingest_usage. Nodes of the previous release don't send them and ignore
-- them in what they read.
CREATE OR REPLACE FUNCTION rport_usage_ceiling(metric text) RETURNS bigint LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE metric
        WHEN 'tunnel_bytes_to_user' THEN 10995116277760     -- 10 TiB
        WHEN 'tunnel_bytes_to_device' THEN 10995116277760
        WHEN 'upload_bytes_to_devices' THEN 10995116277760
        WHEN 'api_bytes_out' THEN 10995116277760
        WHEN 'stream_bytes_to_user' THEN 10995116277760
        WHEN 'storage_up_bytes' THEN 10995116277760
        WHEN 'storage_down_bytes' THEN 10995116277760
        WHEN 'shared_storage_download_bytes' THEN 10995116277760
        WHEN 'shared_storage_bytes' THEN 1125899906842624   -- 1 PiB stored
        WHEN 'jobs_command' THEN 1000000
        WHEN 'jobs_script' THEN 1000000
        WHEN 'jobs_library' THEN 1000000
        WHEN 'agent_calls' THEN 1000000
        WHEN 'shared_storage_requests' THEN 1000000000
        WHEN 'device_seconds' THEN 36000000000              -- 10 million devices for an hour
        WHEN 'desktop_seconds' THEN 36000000000
        WHEN 'recording_terminal_seconds' THEN 36000000000
        WHEN 'recording_desktop_seconds' THEN 36000000000
        WHEN 'devices_peak' THEN 10000000
    END
$$;

CREATE OR REPLACE FUNCTION rport_usage_is_gauge(metric text) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
    SELECT metric IN ('devices_peak', 'monitoring_rows', 'recording_terminal_bytes', 'recording_desktop_bytes',
                      'shared_storage_bytes')
$$;

CREATE OR REPLACE FUNCTION rport_usage_is_stored_bytes(metric text) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
    SELECT metric IN ('recording_terminal_bytes', 'recording_desktop_bytes', 'shared_storage_bytes')
$$;
