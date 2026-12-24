-- Tags and labels are kept by the server (issue #107). A device's tags and labels are taken from what it reports only
-- when the server first sees it; from then on the stored values win, and administrators change them on the website
-- (PUT /clients/{id}/attributes, clients.Store.SaveAttributes) whether the device is connected or not.
--
-- Nodes with role "all" keep everything in clients: their saves keep the stored tags and labels
-- (clients.Store.SaveKeepingACL). For device processes (client_state), two rules here:
--   - client_records takes tags and labels from the clients row when it has them, like allowed_user_groups;
--   - report_client_state keeps the tags and labels of a device's first report: later reports don't change them.
-- Existing records already hold the last reported values: the clients rows that have a reported state take its tags
-- and labels first, so that nothing a device shows changes with this migration.

-- rport_admin_attributes returns the tags and labels of a stored client document, only the keys it has (a key with
-- null, no tags, is kept), '{}' when it has neither or the document can't be read as a jsonb object.
CREATE OR REPLACE FUNCTION rport_admin_attributes(doc text) RETURNS jsonb LANGUAGE plpgsql IMMUTABLE AS $$
DECLARE v jsonb; res jsonb := '{}'::jsonb;
BEGIN
    IF doc IS NULL THEN
        RETURN res;
    END IF;
    BEGIN
        v := doc::jsonb;
    EXCEPTION WHEN others THEN
        RETURN res;
    END;
    IF jsonb_typeof(v) <> 'object' THEN
        RETURN res;
    END IF;
    IF v ? 'tags' THEN
        res := res || jsonb_build_object('tags', v -> 'tags');
    END IF;
    IF v ? 'labels' THEN
        res := res || jsonb_build_object('labels', v -> 'labels');
    END IF;
    RETURN res;
END
$$;

-- what each device shows now stays: a clients row under a reported state takes the state's tags and labels (the
-- owner bypasses row-level security for the update only; a row whose document isn't a jsonb object is left alone)
CREATE OR REPLACE FUNCTION pg_temp.rport_object_or_null(doc text) RETURNS jsonb LANGUAGE plpgsql IMMUTABLE AS $$
BEGIN
    IF jsonb_typeof(doc::jsonb) = 'object' THEN
        RETURN doc::jsonb;
    END IF;
    RETURN NULL;
EXCEPTION WHEN others THEN
    RETURN NULL;
END
$$;
ALTER TABLE clients NO FORCE ROW LEVEL SECURITY;
ALTER TABLE client_state NO FORCE ROW LEVEL SECURITY;
UPDATE clients c
SET details = (pg_temp.rport_object_or_null(c.details) || rport_admin_attributes(s.details::text))::text
FROM client_state s
WHERE s.tenant_id = c.tenant_id AND s.client_id = c.id AND pg_temp.rport_object_or_null(c.details) IS NOT NULL
  AND rport_admin_attributes(s.details::text) <> '{}'::jsonb;
ALTER TABLE clients FORCE ROW LEVEL SECURITY;
ALTER TABLE client_state FORCE ROW LEVEL SECURITY;
-- a temporary function lives as long as the connection, which the pool reuses
DROP FUNCTION pg_temp.rport_object_or_null(text);

CREATE OR REPLACE VIEW client_records WITH (security_invoker = true) AS
SELECT c.tenant_id,
       c.id,
       CASE WHEN s.client_id IS NULL THEN c.client_auth_id ELSE s.client_auth_id END   AS client_auth_id,
       CASE WHEN s.client_id IS NULL THEN c.disconnected_at ELSE s.disconnected_at END AS disconnected_at,
       CASE WHEN s.client_id IS NULL THEN c.details
            ELSE ((s.details - 'allowed_user_groups')
                  || rport_admin_attributes(c.details)
                  || jsonb_build_object('allowed_user_groups', rport_admin_groups(c.details)))::text
       END AS details
FROM clients c
LEFT JOIN client_state s ON s.tenant_id = c.tenant_id AND s.client_id = c.id
UNION ALL
SELECT s.tenant_id,
       s.client_id,
       s.client_auth_id,
       s.disconnected_at,
       ((s.details - 'allowed_user_groups') || '{"allowed_user_groups": []}'::jsonb)::text
FROM client_state s
WHERE NOT EXISTS (SELECT 1 FROM clients c WHERE c.tenant_id = s.tenant_id AND c.id = s.client_id);

-- As in 2140, and a device's later reports keep the tags and labels of its first one.
CREATE OR REPLACE FUNCTION report_client_state(batch jsonb) RETURNS TABLE (out_key text, out_status text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev_tenant text := current_setting('rport.tenant_id', true); it jsonb; why text; v_client text; v_auth text; v_details jsonb; v_at timestamptz;
BEGIN
    PERFORM rport_ingest_batch(batch);
    FOR it IN SELECT e FROM jsonb_array_elements(batch) AS e LOOP
        out_key := coalesce(it ->> 'key', '');
        out_status := 'applied';
        why := rport_ingest_item(it);
        IF why IS NULL THEN
            BEGIN
                v_client := rport_ingest_text(it, 'client_id', 200);
                v_auth := rport_ingest_text(it, 'client_auth_id', 200);
                v_at := (it ->> 'reported_at')::timestamptz;
                IF v_at IS NULL THEN
                    RAISE EXCEPTION 'reported_at is required' USING ERRCODE = 'data_exception';
                END IF;
                v_details := rport_ingest_text(it, 'details', 1048576)::jsonb;
                IF jsonb_typeof(v_details) <> 'object' THEN
                    RAISE EXCEPTION 'details must be a JSON object' USING ERRCODE = 'data_exception';
                END IF;
                IF NOT EXISTS (SELECT 1 FROM clients_auth a WHERE a.tenant_id = it ->> 'tenant_id' AND a.id = v_auth) THEN
                    RAISE EXCEPTION 'unknown client credential' USING ERRCODE = 'data_exception';
                END IF;
                IF NOT rport_ingest_claim(it, 'client_state') THEN
                    out_status := 'duplicate';
                ELSIF it ->> 'disconnected_at' IS NOT NULL AND EXISTS (SELECT 1 FROM client_sessions cs
                        WHERE cs.tenant_id = it ->> 'tenant_id' AND cs.client_id = v_client AND cs.lease_until > now()) THEN
                    out_status := 'duplicate'; -- superseded by the connection of that session
                ELSE
                    INSERT INTO client_state (tenant_id, client_id, client_auth_id, disconnected_at, details, reported_at)
                    VALUES (it ->> 'tenant_id', v_client, v_auth, (it ->> 'disconnected_at')::timestamptz,
                            v_details - 'allowed_user_groups', v_at)
                    ON CONFLICT (tenant_id, client_id) DO UPDATE SET
                        client_auth_id = EXCLUDED.client_auth_id, disconnected_at = EXCLUDED.disconnected_at,
                        details = (EXCLUDED.details - 'tags' - 'labels') || rport_admin_attributes(client_state.details::text),
                        reported_at = EXCLUDED.reported_at
                    WHERE client_state.reported_at <= EXCLUDED.reported_at;
                    IF NOT FOUND THEN
                        out_status := 'duplicate';
                    END IF;
                END IF;
            EXCEPTION WHEN data_exception OR integrity_constraint_violation OR program_limit_exceeded THEN
                why := SQLERRM;
            END;
        END IF;
        IF why IS NOT NULL THEN
            out_status := 'rejected: ' || why;
        END IF;
        RETURN NEXT;
    END LOOP;
    PERFORM set_config('rport.tenant_id', coalesce(prev_tenant, ''), true);
END
$$;
