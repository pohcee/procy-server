-- Backups (server/cloudstorage Backup; clients.db 026_backups): add-only locations and locations without a key (access
-- 'key' with keyless: the server's account for customers; the CHECK of access stays), backups of a device's folder,
-- their runs, the sets the server found complete and recorded with their objects (it deletes only those, by
-- generation), and alerts that wait to be sent. A backup's status rows are kind 'copy': devices report it as a copy.
--
-- A node of the previous release beside this one reads none of the new tables, and sees a keyless location as a key
-- location without a key (it makes no token for it). Its device processes call device_storage_report as before.
ALTER TABLE storage_locations
    ADD COLUMN add_only boolean NOT NULL DEFAULT false,
    ADD COLUMN keyless  boolean NOT NULL DEFAULT false;

CREATE TABLE storage_backups (
    tenant_id        text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id               text        NOT NULL,
    client_id        text        NOT NULL,
    location_id      text        NOT NULL,
    name             text        NOT NULL,
    prefix           text        NOT NULL DEFAULT '',
    source_path      text        NOT NULL,
    pattern          text        NOT NULL DEFAULT '*',
    settle_s         integer     NOT NULL DEFAULT 600,
    rate_kbps        integer     NOT NULL DEFAULT 0,
    skip             text        NOT NULL DEFAULT '[]',
    keep_weekly      integer     NOT NULL DEFAULT 4,
    keep_latest      integer     NOT NULL DEFAULT 0,
    alert_after_h    integer     NOT NULL DEFAULT 192,
    paused           boolean     NOT NULL DEFAULT false,
    run_requested_at timestamptz,
    resumed_at       timestamptz,
    late_since       timestamptz,
    created_at       timestamptz NOT NULL,
    created_by       text        NOT NULL,
    updated_at       timestamptz NOT NULL,
    updated_by       text        NOT NULL,
    profile_id       text        NOT NULL DEFAULT '',
    profile_item_id  text        NOT NULL DEFAULT '',
    profile_folder   text        NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE,
    -- a location in use can't be deleted (checked at the end of the statement, as for copies: 2600)
    CONSTRAINT storage_backups_location FOREIGN KEY (tenant_id, location_id) REFERENCES storage_locations (tenant_id, id)
);
CREATE INDEX storage_backups_client ON storage_backups (tenant_id, client_id);
CREATE INDEX storage_backups_location ON storage_backups (tenant_id, location_id);
CREATE UNIQUE INDEX storage_backups_profile ON storage_backups (tenant_id, profile_id, profile_item_id, client_id) WHERE profile_id <> '';
SELECT rport_enable_rls('storage_backups');

CREATE TABLE storage_backup_runs (
    tenant_id    text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id           text        NOT NULL,
    backup_id    text        NOT NULL,
    client_id    text        NOT NULL,
    requested_at timestamptz NOT NULL,
    requested_by text        NOT NULL DEFAULT '',
    schedule_id  text        NOT NULL DEFAULT '',
    job_id       text        NOT NULL DEFAULT '',
    job_jid      text        NOT NULL DEFAULT '',
    state        text        NOT NULL,
    set_name     text        NOT NULL DEFAULT '',
    made_at      timestamptz,
    files        bigint      NOT NULL DEFAULT 0,
    bytes        bigint      NOT NULL DEFAULT 0,
    started_at   timestamptz,
    finished_at  timestamptz,
    message      text        NOT NULL DEFAULT '',
    claim_until  timestamptz,
    job_done     boolean     NOT NULL DEFAULT false,
    verifying_since timestamptz,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, backup_id) REFERENCES storage_backups (tenant_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX storage_backup_runs_requested ON storage_backup_runs (tenant_id, backup_id, requested_at);
SELECT rport_enable_rls('storage_backup_runs');

CREATE TABLE storage_backup_sets (
    tenant_id    text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id           text        NOT NULL,
    backup_id    text        NOT NULL,
    run_id       text        NOT NULL DEFAULT '',
    name         text        NOT NULL,
    location_id  text        NOT NULL,
    bucket       text        NOT NULL,
    prefix       text        NOT NULL,
    made_at      timestamptz NOT NULL,
    completed_at timestamptz NOT NULL,
    files        bigint      NOT NULL,
    bytes        bigint      NOT NULL,
    state        text        NOT NULL CHECK (state IN ('complete', 'smaller', 'deleting', 'deleted')),
    kept_as      text        NOT NULL DEFAULT '',
    accepted     boolean     NOT NULL DEFAULT false,
    smaller      boolean     NOT NULL DEFAULT false,
    deleted_at   timestamptz,
    message      text        NOT NULL DEFAULT '',
    retry_at     timestamptz,
    claim_until  timestamptz,
    attempts     integer     NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, backup_id) REFERENCES storage_backups (tenant_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX storage_backup_sets_place ON storage_backup_sets (tenant_id, backup_id, bucket, prefix, name);
SELECT rport_enable_rls('storage_backup_sets');

CREATE TABLE storage_backup_objects (
    tenant_id  text   NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    set_id     text   NOT NULL,
    name       text   NOT NULL,
    generation bigint NOT NULL,
    size       bigint NOT NULL,
    PRIMARY KEY (tenant_id, set_id, name, generation),
    FOREIGN KEY (tenant_id, set_id) REFERENCES storage_backup_sets (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX storage_backup_objects_name ON storage_backup_objects (tenant_id, name, generation);
SELECT rport_enable_rls('storage_backup_objects');

CREATE TABLE storage_backup_alerts (
    tenant_id  text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id         text        NOT NULL,
    backup_id  text        NOT NULL,
    kind       text        NOT NULL,
    set_name   text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL,
    sent_at     timestamptz,
    claim_until timestamptz,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, backup_id) REFERENCES storage_backups (tenant_id, id) ON DELETE CASCADE
);
SELECT rport_enable_rls('storage_backup_alerts');

-- When a device process stores a report in which a backup's run changed (device_storage_report), it marks the backup
-- here, and the change feed tells the api processes (entity storage_backup_reports, key the backup id), which check
-- the set. One row per backup.
CREATE TABLE storage_backup_reports (
    tenant_id   text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    backup_id   text        NOT NULL,
    reported_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, backup_id)
);
SELECT rport_enable_rls('storage_backup_reports');
SELECT rport_track_changes('storage_backup_reports', 'storage_backup_reports', 'backup_id', 'INSERT OR UPDATE');

-- device_storage_report as in 2600, and a backup of p_client_id counts as a copy (devices report it as one); when its
-- run ("backup" in the info) changed, storage_backup_reports is marked.
CREATE OR REPLACE FUNCTION device_storage_report(p_tenant text, p_client_id text, p_items jsonb)
    RETURNS TABLE (kind text, id text, up bigint, down bigint)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
#variable_conflict use_column
DECLARE prev text := current_setting('rport.tenant_id', true); it jsonb; v_kind text; v_id text; v_info jsonb;
        v_text text; v_old text; v_ok boolean; v_backup boolean; t record;
BEGIN
    IF jsonb_typeof(p_items) IS DISTINCT FROM 'array' THEN
        RAISE EXCEPTION 'device_storage_report: items must be an array' USING ERRCODE = 'data_exception';
    END IF;
    IF jsonb_array_length(p_items) > 1000 THEN
        RAISE EXCEPTION 'device_storage_report: at most 1000 items' USING ERRCODE = 'data_exception';
    END IF;
    IF coalesce(p_tenant, '') = '' OR coalesce(p_client_id, '') = '' THEN
        RETURN;
    END IF;
    PERFORM set_config('rport.tenant_id', p_tenant, true);
    FOR it IN SELECT e FROM jsonb_array_elements(p_items) AS e LOOP
        CONTINUE WHEN jsonb_typeof(it) IS DISTINCT FROM 'object';
        v_kind := it ->> 'kind';
        v_id := it ->> 'id';
        v_info := it -> 'info';
        CONTINUE WHEN v_kind IS NULL OR v_id IS NULL OR v_id = '' OR length(v_id) > 200;
        IF v_info IS NULL OR jsonb_typeof(v_info) = 'null' THEN
            v_text := '';
        ELSIF jsonb_typeof(v_info) = 'object' THEN
            v_text := v_info::text;
            CONTINUE WHEN octet_length(v_text) > 65536;
        ELSE
            CONTINUE;
        END IF;
        v_backup := false;
        v_ok := CASE v_kind
            WHEN 'copy' THEN EXISTS (SELECT 1 FROM storage_copies c
                                     WHERE c.tenant_id = p_tenant AND c.client_id = p_client_id AND c.id = v_id)
            WHEN 'drive' THEN EXISTS (SELECT 1 FROM storage_drives d
                                      WHERE d.tenant_id = p_tenant AND d.client_id = p_client_id AND d.id = v_id)
            WHEN 'device' THEN v_id = p_client_id
            ELSE false END;
        IF NOT v_ok AND v_kind = 'copy' THEN
            v_backup := EXISTS (SELECT 1 FROM storage_backups b
                                WHERE b.tenant_id = p_tenant AND b.client_id = p_client_id AND b.id = v_id);
            v_ok := v_backup;
        END IF;
        IF v_ok AND v_kind = 'device' THEN
            INSERT INTO clients (tenant_id, id, client_auth_id, disconnected_at, details)
                SELECT r.tenant_id, r.id, r.client_auth_id, r.disconnected_at, r.details FROM client_records r
                WHERE r.tenant_id = p_tenant AND r.id = p_client_id
                ON CONFLICT (tenant_id, id) DO NOTHING;
            v_ok := EXISTS (SELECT 1 FROM clients c WHERE c.tenant_id = p_tenant AND c.id = p_client_id);
        END IF;
        CONTINUE WHEN NOT v_ok;
        SELECT s.info INTO v_old FROM storage_status s
            WHERE s.tenant_id = p_tenant AND s.client_id = p_client_id AND s.kind = v_kind AND s.id = v_id FOR UPDATE;
        INSERT INTO storage_status AS s (tenant_id, client_id, kind, id, info, seen_at)
            VALUES (p_tenant, p_client_id, v_kind, v_id, v_text, now())
            ON CONFLICT (tenant_id, client_id, kind, id) DO UPDATE SET info = EXCLUDED.info, seen_at = EXCLUDED.seen_at;
        IF v_backup AND v_info IS NOT NULL AND jsonb_typeof(v_info) = 'object' AND (v_info -> 'backup') IS NOT NULL
                AND (coalesce(v_old, '') = '' OR (v_old::jsonb -> 'backup') IS DISTINCT FROM (v_info -> 'backup')) THEN
            INSERT INTO storage_backup_reports AS r (tenant_id, backup_id, reported_at) VALUES (p_tenant, v_id, now())
                ON CONFLICT (tenant_id, backup_id) DO UPDATE SET reported_at = EXCLUDED.reported_at;
        END IF;
        kind := v_kind;
        id := v_id;
        up := 0;
        down := 0;
        IF v_kind <> 'device' THEN
            SELECT * INTO t FROM rport_storage_totals(v_old);
            up := t.up;
            down := t.down;
        END IF;
        v_old := NULL;
        RETURN NEXT;
    END LOOP;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;
