-- A device that moves to another node, or comes back before its old connection was noticed to be dead, is reported
-- disconnected by the old connection's end, which may come after the new connection's report. Such a report would show
-- the device offline although it is connected. The node ends its session before it reports, so a live session here is
-- a newer one: the report is then skipped, as the api processes' own save does (clients.Store.Save).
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
                        details = EXCLUDED.details, reported_at = EXCLUDED.reported_at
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
