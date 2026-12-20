-- What a device process reads to serve local doors (it reads no table): the doors of an entry client, one door, and the
-- node that holds a door's exit client. Each reads only p_tenant and leaves rport.tenant_id as it was.

-- device_entry_doors: the doors of p_tenant whose entry is p_client_id.
CREATE FUNCTION device_entry_doors(p_tenant text, p_client_id text)
    RETURNS TABLE (id text, name text, entry_client_id text, listen text, sources jsonb, exit_client_id text,
                  target text, enabled boolean, created_at timestamptz, created_by text, updated_at timestamptz,
                  updated_by text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    RETURN QUERY SELECT d.id, d.name, d.entry_client_id, d.listen, d.sources, d.exit_client_id, d.target, d.enabled,
                        d.created_at, d.created_by, d.updated_at, d.updated_by
                 FROM doors d WHERE d.tenant_id = p_tenant AND d.entry_client_id = p_client_id
                 ORDER BY d.name COLLATE "C", d.id;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

-- device_door: the door p_id of p_tenant.
CREATE FUNCTION device_door(p_tenant text, p_id text)
    RETURNS TABLE (id text, name text, entry_client_id text, listen text, sources jsonb, exit_client_id text,
                  target text, enabled boolean, created_at timestamptz, created_by text, updated_at timestamptz,
                  updated_by text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    RETURN QUERY SELECT d.id, d.name, d.entry_client_id, d.listen, d.sources, d.exit_client_id, d.target, d.enabled,
                        d.created_at, d.created_by, d.updated_at, d.updated_by
                 FROM doors d WHERE d.tenant_id = p_tenant AND d.id = p_id;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

-- device_client_node: the node holding the live session of p_client_id, under the conditions by which the application
-- role locates a client (clientsessions.Store.Locate).
CREATE FUNCTION device_client_node(p_tenant text, p_client_id text) RETURNS TABLE (node_id text, peer_address text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    RETURN QUERY SELECT s.node_id, n.peer_address
                 FROM client_sessions s JOIN nodes n ON n.node_id = s.node_id
                 WHERE s.tenant_id = p_tenant AND s.client_id = p_client_id AND s.lease_until > now();
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

-- Granted to device roles by migrate.GrantDevice (postgres.DoorsDeviceFunctions), never here: a device process of the
-- previous release refuses a SECURITY DEFINER function it doesn't know. Until they are granted, device processes serve
-- no door.
REVOKE EXECUTE ON FUNCTION device_entry_doors(text, text), device_door(text, text), device_client_node(text, text)
    FROM PUBLIC;
