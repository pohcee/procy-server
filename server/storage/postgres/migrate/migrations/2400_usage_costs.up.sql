-- Usage metrics for the operators' cost estimates (release 3). Nodes count stream_bytes_to_user (the part of
-- tunnel_bytes_to_user that ended at the server and went on as api_bytes_out), desktop_seconds, the recording
-- seconds and agent_calls; the cluster upkeep takes recording_terminal_bytes and recording_desktop_bytes daily, as
-- monitoring_rows. Stored bytes are reported in byte-months: the sum over the days of the day's highest value
-- divided by the days of that day's month.
--
-- No table, grant or new SECURITY DEFINER function. A node of 0.37 beside this release, and going back to 0.37, need
-- nothing: these functions answer as before for every metric 0.37 knows, and 0.37 ignores the new ones.

CREATE OR REPLACE FUNCTION rport_usage_ceiling(metric text) RETURNS bigint LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE metric
        WHEN 'tunnel_bytes_to_user' THEN 10995116277760     -- 10 TiB
        WHEN 'tunnel_bytes_to_device' THEN 10995116277760
        WHEN 'upload_bytes_to_devices' THEN 10995116277760
        WHEN 'api_bytes_out' THEN 10995116277760
        WHEN 'stream_bytes_to_user' THEN 10995116277760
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

CREATE OR REPLACE FUNCTION rport_usage_is_gauge(metric text) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
    SELECT metric IN ('devices_peak', 'monitoring_rows', 'recording_terminal_bytes', 'recording_desktop_bytes')
$$;

-- rport_usage_is_stored_bytes: gauges of bytes stored, reported in byte-months.
CREATE FUNCTION rport_usage_is_stored_bytes(metric text) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
    SELECT metric IN ('recording_terminal_bytes', 'recording_desktop_bytes')
$$;

-- rport_usage_month_days: the days of the month of day.
CREATE FUNCTION rport_usage_month_days(day date) RETURNS integer LANGUAGE sql IMMUTABLE AS $$
    SELECT extract(day FROM date_trunc('month', day::timestamp) + interval '1 month' - interval '1 day')::integer
$$;

-- rport_usage_summary (migration 1300) per day first: counters and gauges come out as before, stored bytes as
-- byte-months. Replaced in place, so it keeps its owner and its grants.
CREATE OR REPLACE FUNCTION rport_usage_summary(from_ts timestamptz, to_ts timestamptz)
    RETURNS TABLE (tenant_id text, metric text, value bigint)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.cross_tenant_read', true);
BEGIN
    PERFORM set_config('rport.cross_tenant_read', 'on', true);
    RETURN QUERY
        WITH days AS (
            SELECT p.tenant_id, (p.hour AT TIME ZONE 'UTC')::date AS day, p.metric,
                   (CASE WHEN rport_usage_is_gauge(p.metric) THEN max(p.value) ELSE sum(p.value) END) AS value
            FROM usage_periods p
            WHERE p.hour >= from_ts AND p.hour < to_ts
            GROUP BY 1, 2, 3)
        SELECT d.tenant_id, d.metric,
               (CASE WHEN rport_usage_is_stored_bytes(d.metric) THEN round(sum(d.value::numeric / rport_usage_month_days(d.day)))
                     WHEN rport_usage_is_gauge(d.metric) THEN max(d.value)
                     ELSE sum(d.value) END)::bigint
        FROM days d
        GROUP BY d.tenant_id, d.metric
        ORDER BY d.tenant_id, d.metric;
    PERFORM set_config('rport.cross_tenant_read', coalesce(prev, ''), true);
END
$$;
