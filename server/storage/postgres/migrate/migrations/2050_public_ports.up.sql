-- Public ports as an organization setting (connections step 2): one row per organization with its mode, 'off' (no
-- public ports), 'list' (every tunnel has an IP list, no entry wider than /8 or /32) or 'open' (as before). The
-- effective mode is the lower of this and the server's [public_ports] max; an organization without a row reads as
-- 'open'. Changes are in the change feed (entity public_ports), so every device process closes what a lowered mode
-- no longer allows.
CREATE TABLE public_ports (
    tenant_id  text        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    mode       text        NOT NULL CHECK (mode IN ('off', 'list', 'open')),
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by text        NOT NULL DEFAULT '' CHECK (length(updated_by) <= 255)
);
SELECT rport_enable_rls('public_ports');
SELECT rport_track_changes('public_ports', 'public_ports', 'tenant_id');

-- Every organization that exists keeps today's behaviour: open. The platform operators and the reserved tenants
-- have no devices and no row. Row-level security is forced, also for the schema owner: one tenant at a time.
DO $$
DECLARE r record; prev text := current_setting('rport.tenant_id', true);
BEGIN
    FOR r IN SELECT id FROM tenants WHERE left(id, 1) <> '_' AND status <> 'reserved' LOOP
        PERFORM set_config('rport.tenant_id', r.id, true);
        INSERT INTO public_ports (tenant_id, mode) VALUES (r.id, 'open') ON CONFLICT (tenant_id) DO NOTHING;
    END LOOP;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

-- A new organization gets its row in the same transaction, whatever creates it (the operator API and signup through
-- rport_operator_add_tenant, "rportd tenant add", the importer, a node of the previous release): the mode the
-- creating transaction set in rport.public_ports_new ([public_ports] new_organizations), else 'open'. Row-level
-- security is forced, so the row is written with rport.tenant_id set to the new tenant, as the ingest functions do.
CREATE FUNCTION rport_tenant_public_ports() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
        v_mode text := coalesce(nullif(current_setting('rport.public_ports_new', true), ''), 'open');
BEGIN
    IF left(NEW.id, 1) = '_' OR NEW.status = 'reserved' THEN
        RETURN NULL;
    END IF;
    PERFORM set_config('rport.tenant_id', NEW.id, true);
    INSERT INTO public_ports (tenant_id, mode) VALUES (NEW.id, v_mode) ON CONFLICT (tenant_id) DO NOTHING;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN NULL;
END
$$;
CREATE TRIGGER tenant_public_ports AFTER INSERT ON tenants
    FOR EACH ROW EXECUTE FUNCTION rport_tenant_public_ports();
REVOKE EXECUTE ON FUNCTION rport_tenant_public_ports() FROM PUBLIC;

-- device_public_ports: the setting of p_tenant, for the device processes (which read no table). No row: none.
CREATE FUNCTION device_public_ports(p_tenant text) RETURNS TABLE (mode text, updated_at timestamptz, updated_by text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    RETURN QUERY SELECT p.mode, p.updated_at, p.updated_by FROM public_ports p WHERE p.tenant_id = p_tenant;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;
-- Granted to device roles by migrate.GrantDevice (postgres.PublicPortsDeviceFunctions), never here: a device process
-- of the previous release refuses a SECURITY DEFINER function it doesn't know. Until it is granted, device processes
-- read every organization as open (as the previous release), and the API refuses to lower a mode.
REVOKE EXECUTE ON FUNCTION device_public_ports(text) FROM PUBLIC;

-- rport_operator_public_ports: every organization's stored mode, for the operator console (read-only; operators
-- don't change an organization's choice). Only in the system tenant.
CREATE POLICY cross_tenant_read ON public_ports FOR SELECT TO CURRENT_USER
    USING (current_setting('rport.cross_tenant_read', true) = 'on');
CREATE FUNCTION rport_operator_public_ports() RETURNS TABLE (org text, mode text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.cross_tenant_read', true);
BEGIN
    PERFORM rport_operator_reader();
    PERFORM set_config('rport.cross_tenant_read', 'on', true);
    RETURN QUERY SELECT p.tenant_id, p.mode FROM public_ports p WHERE left(p.tenant_id, 1) <> '_' ORDER BY p.tenant_id;
    PERFORM set_config('rport.cross_tenant_read', coalesce(prev, ''), true);
END
$$;
REVOKE EXECUTE ON FUNCTION rport_operator_public_ports() FROM PUBLIC;
-- the application roles (those that run the operator reads of migration 1750) get it now, as in 2010
DO $$
DECLARE r record;
BEGIN
    FOR r IN SELECT DISTINCT a.grantee::regrole AS role
             FROM pg_proc p, aclexplode(p.proacl) a
             WHERE p.oid = 'rport_operator_usage_days(date, date)'::regprocedure
               AND a.grantee <> p.proowner AND a.grantee <> 0 AND a.privilege_type = 'EXECUTE'
    LOOP
        EXECUTE format('GRANT EXECUTE ON FUNCTION rport_operator_public_ports() TO %s', r.role);
    END LOOP;
END
$$;
