-- Process lists are no longer kept: nothing reads them, and at about 7 KB a sample they were most of the database
-- (and of the nightly export). ingest_measurements (1100) is replaced first, with the same signature, so it keeps its
-- owner and grants: a device process of the previous release still sends "processes", which is now ignored, so the
-- nodes of a cluster can be upgraded one at a time. Then the column goes. Its space is reused as old measurements
-- are deleted by the retention cleanup; VACUUM FULL measurements returns it to the disk.
CREATE OR REPLACE FUNCTION ingest_measurements(batch jsonb) RETURNS TABLE (out_key text, out_status text)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev_tenant text := current_setting('rport.tenant_id', true); it jsonb; why text;
BEGIN
    PERFORM rport_ingest_batch(batch);
    FOR it IN SELECT e FROM jsonb_array_elements(batch) AS e LOOP
        out_key := coalesce(it ->> 'key', '');
        out_status := 'applied';
        why := rport_ingest_item(it);
        IF why IS NULL THEN
            BEGIN
                IF coalesce(it ->> 'mountpoints', '') <> '' THEN PERFORM (it ->> 'mountpoints')::json; END IF;
                INSERT INTO measurements (tenant_id, client_id, timestamp, cpu_usage_percent, memory_usage_percent,
                                          io_usage_percent, mountpoints, net_lan_in, net_lan_out,
                                          net_wan_in, net_wan_out)
                VALUES (it ->> 'tenant_id', rport_ingest_text(it, 'client_id', 200), (it ->> 'timestamp')::timestamptz,
                        (it -> 'cpu_usage_percent')::double precision, (it -> 'memory_usage_percent')::double precision,
                        (it -> 'io_usage_percent')::double precision, it ->> 'mountpoints',
                        (it ->> 'net_lan_in')::bigint, (it ->> 'net_lan_out')::bigint,
                        (it ->> 'net_wan_in')::bigint, (it ->> 'net_wan_out')::bigint)
                ON CONFLICT DO NOTHING;
                IF NOT FOUND THEN
                    out_status := 'duplicate';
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

ALTER TABLE measurements DROP COLUMN processes;
