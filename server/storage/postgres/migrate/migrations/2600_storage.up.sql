-- Cloud storage (server/cloudstorage; clients.db 018_storage): storage locations (a Google Cloud Storage bucket and
-- how devices reach it), copies of a device's folder or shared drive to a location, cloud drives of a location on a
-- device, the last status each device reported of them, and the requests of device processes for a put_storage.
-- File contents never pass through the server.
--
-- secret is the service-account key, encrypted with the organization's vault key; '' in device mode. skip is a JSON
-- array of glob patterns; info and accept hold the JSON a device sent ('' for none), as text: the server reads them
-- whole and never queries into them.
--
-- A copy or a drive belongs to the clients row of its device (deleting the device deletes them; the store creates the
-- row of a device that only a device process reported, as for doors). A location that a copy or a drive uses can't be
-- deleted: the foreign key is NO ACTION, not RESTRICT, so that the deletion of an organization, which cascades to its
-- locations and its devices' copies in one statement, is checked only at the end of that statement.
--
-- No grant here: the device functions are granted by migrate.GrantDevice (postgres.StorageDeviceFunctions). A node of
-- the previous release beside this one, and going back to it, need nothing: it reads none of these tables, a device
-- process of it starts as long as the functions aren't granted to its role, and it doesn't send the new metrics.
CREATE TABLE storage_locations (
    tenant_id  text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id         text        NOT NULL,
    name       text        NOT NULL,
    kind       text        NOT NULL DEFAULT 'gcs',
    bucket     text        NOT NULL,
    prefix     text        NOT NULL DEFAULT '',
    access     text        NOT NULL CHECK (access IN ('key', 'device')),
    secret     text        NOT NULL DEFAULT '',
    key_email  text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL,
    created_by text        NOT NULL,
    updated_at timestamptz NOT NULL,
    updated_by text        NOT NULL,
    PRIMARY KEY (tenant_id, id)
);
SELECT rport_enable_rls('storage_locations');

CREATE TABLE storage_copies (
    tenant_id             text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                    text        NOT NULL,
    client_id             text        NOT NULL,
    location_id           text        NOT NULL,
    source_kind           text        NOT NULL,
    source_path           text        NOT NULL,
    credential_id         bigint      NOT NULL DEFAULT 0,
    prefix                text        NOT NULL DEFAULT '',
    direction             text        NOT NULL,
    deletions             text        NOT NULL DEFAULT '',
    conflicts             text        NOT NULL DEFAULT '',
    interval_s            integer     NOT NULL,
    window_from           text        NOT NULL DEFAULT '',
    window_to             text        NOT NULL DEFAULT '',
    rate_kbps             integer     NOT NULL DEFAULT 0,
    skip                  jsonb       NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(skip) = 'array'),
    max_delete_pct        integer     NOT NULL,
    paused                boolean     NOT NULL DEFAULT false,
    run_requested_at      timestamptz,
    continue_requested_at timestamptz,
    created_at            timestamptz NOT NULL,
    created_by            text        NOT NULL,
    updated_at            timestamptz NOT NULL,
    updated_by            text        NOT NULL,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE,
    -- a location in use can't be deleted (checked at the end of the statement, see above)
    CONSTRAINT storage_copies_location FOREIGN KEY (tenant_id, location_id) REFERENCES storage_locations (tenant_id, id)
);
CREATE INDEX storage_copies_client ON storage_copies (tenant_id, client_id);
CREATE INDEX storage_copies_location ON storage_copies (tenant_id, location_id);
SELECT rport_enable_rls('storage_copies');

CREATE TABLE storage_drives (
    tenant_id         text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                text        NOT NULL,
    client_id         text        NOT NULL,
    location_id       text        NOT NULL,
    prefix            text        NOT NULL DEFAULT '',
    mount             text        NOT NULL,
    read_only         boolean     NOT NULL DEFAULT false,
    cache_max_mb      integer     NOT NULL,
    cache_min_free_mb integer     NOT NULL,
    cache_age_h       integer     NOT NULL,
    save_after_s      integer     NOT NULL,
    fresh_s           integer     NOT NULL,
    all_users         boolean     NOT NULL DEFAULT true,
    created_at        timestamptz NOT NULL,
    created_by        text        NOT NULL,
    updated_at        timestamptz NOT NULL,
    updated_by        text        NOT NULL,
    PRIMARY KEY (tenant_id, id),
    -- one drive per drive letter or folder of a device (mount is normalized: letters in capitals)
    CONSTRAINT storage_drives_mount UNIQUE (tenant_id, client_id, mount),
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT storage_drives_location FOREIGN KEY (tenant_id, location_id) REFERENCES storage_locations (tenant_id, id)
);
CREATE INDEX storage_drives_location ON storage_drives (tenant_id, location_id);
SELECT rport_enable_rls('storage_drives');

-- The last report of each item of a device (kind 'copy' or 'drive', id its id) and of the device itself (kind
-- 'device', id the client id): info is the report's JSON, seen_at when it came; accept the JSON of the device's answer
-- to the last put_storage, accepted_at when it came. The statuses of a deleted item are deleted with it by the store;
-- those of a deleted device go with its clients row.
CREATE TABLE storage_status (
    tenant_id   text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    client_id   text        NOT NULL,
    kind        text        NOT NULL CHECK (kind IN ('copy', 'drive', 'device')),
    id          text        NOT NULL,
    info        text        NOT NULL DEFAULT '',
    seen_at     timestamptz,
    accept      text        NOT NULL DEFAULT '',
    accepted_at timestamptz,
    PRIMARY KEY (tenant_id, client_id, kind, id),
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE
);
SELECT rport_enable_rls('storage_status');

-- A device process has no vault, so it can't hand a device the sealed secrets of a put_storage: it asks for one here
-- (a device connected, or its storage needs new secrets), and a process with the vault takes the request
-- (cloudstorage.PushClaimer: DELETE ... RETURNING, so each request is taken once) and sends it. One row per device:
-- a later request replaces the reason. The device may be known only from its state (client_state), so the row refers
-- to the organization only. The change feed tells the API processes (entity storage_pushes, key the client id).
CREATE TABLE storage_pushes (
    tenant_id    text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    client_id    text        NOT NULL,
    reason       text        NOT NULL DEFAULT '',
    requested_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, client_id)
);
SELECT rport_enable_rls('storage_pushes');
SELECT rport_track_changes('storage_pushes', 'storage_pushes', 'client_id', 'INSERT OR UPDATE');

-- rport_storage_totals: the uploaded and downloaded totals in the info of a copy or drive (storage.CopyStatus and
-- storage.DriveStatus both name them uploaded_bytes and downloaded_bytes); 0 for none, or for what isn't JSON or a
-- whole number. Not SECURITY DEFINER.
CREATE FUNCTION rport_storage_totals(info text, OUT up bigint, OUT down bigint)
    LANGUAGE plpgsql IMMUTABLE SET search_path = public, pg_temp AS $$
DECLARE j jsonb;
BEGIN
    up := 0;
    down := 0;
    IF coalesce(info, '') = '' THEN
        RETURN;
    END IF;
    BEGIN
        j := info::jsonb;
        IF jsonb_typeof(j) = 'object' THEN
            up := coalesce((j ->> 'uploaded_bytes')::bigint, 0);
            down := coalesce((j ->> 'downloaded_bytes')::bigint, 0);
        END IF;
    EXCEPTION WHEN others THEN
        up := 0;
        down := 0;
    END;
END
$$;

-- What a device process stores of cloud storage (it reads and writes no table). Each works in p_tenant only and
-- leaves rport.tenant_id as it was.

-- device_storage_report: the reports of p_client_id's items, p_items a JSON array of {"kind", "id", "info"} (info a
-- JSON object, or null for none). For each item that p_tenant has (a copy or drive of p_client_id, or kind 'device'
-- with id p_client_id), the status takes info, seen now, and a row returns the totals the item had before
-- (rport_storage_totals; 0 for kind 'device'), for metering. Items the organization doesn't have, of another kind, or
-- whose info isn't an object or null or is larger than 64 KiB are skipped, so that one doesn't lose the others. More
-- than 1000 items is refused (the caller sends them in parts). The device's own row needs its clients row, made here
-- from client_records for a device only a device process reported (as postgres.LockClient does).
CREATE FUNCTION device_storage_report(p_tenant text, p_client_id text, p_items jsonb)
    RETURNS TABLE (kind text, id text, up bigint, down bigint)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
#variable_conflict use_column
DECLARE prev text := current_setting('rport.tenant_id', true); it jsonb; v_kind text; v_id text; v_info jsonb;
        v_text text; v_old text; v_ok boolean; t record;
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
        v_ok := CASE v_kind
            WHEN 'copy' THEN EXISTS (SELECT 1 FROM storage_copies c
                                     WHERE c.tenant_id = p_tenant AND c.client_id = p_client_id AND c.id = v_id)
            WHEN 'drive' THEN EXISTS (SELECT 1 FROM storage_drives d
                                      WHERE d.tenant_id = p_tenant AND d.client_id = p_client_id AND d.id = v_id)
            WHEN 'device' THEN v_id = p_client_id
            ELSE false END;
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

-- device_storage_request_push: asks for a put_storage to p_client_id of p_tenant (an organization that exists),
-- p_reason (at most 32 characters kept) saying why.
CREATE FUNCTION device_storage_request_push(p_tenant text, p_client_id text, p_reason text) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    IF coalesce(p_client_id, '') = '' OR length(p_client_id) > 200
            OR NOT EXISTS (SELECT 1 FROM tenants WHERE tenants.id = p_tenant) THEN
        RETURN;
    END IF;
    PERFORM set_config('rport.tenant_id', p_tenant, true);
    INSERT INTO storage_pushes AS p (tenant_id, client_id, reason, requested_at)
        VALUES (p_tenant, p_client_id, left(coalesce(p_reason, ''), 32), now())
        ON CONFLICT (tenant_id, client_id) DO UPDATE SET reason = EXCLUDED.reason, requested_at = EXCLUDED.requested_at;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

-- Granted to device roles by migrate.GrantDevice (postgres.StorageDeviceFunctions), never here: a device process of
-- the previous release refuses a SECURITY DEFINER function it doesn't know. Until they are granted, device processes
-- keep no cloud storage report and ask for no put_storage.
REVOKE EXECUTE ON FUNCTION device_storage_report(text, text, jsonb), device_storage_request_push(text, text, text)
    FROM PUBLIC;

-- Metering: the bytes devices moved to and from their storage locations (copies and cloud drives, as they report
-- them). Up to 10 TiB a delta, as the other byte counters. Nodes of the previous release don't send these and ignore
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
        WHEN 'jobs_command' THEN 1000000
        WHEN 'jobs_script' THEN 1000000
        WHEN 'jobs_library' THEN 1000000
        WHEN 'agent_calls' THEN 1000000
        WHEN 'device_seconds' THEN 36000000000              -- 10 million devices for an hour
        WHEN 'desktop_seconds' THEN 36000000000
        WHEN 'recording_terminal_seconds' THEN 36000000000
        WHEN 'recording_desktop_seconds' THEN 36000000000
        WHEN 'devices_peak' THEN 10000000
    END
$$;
