-- What a device process reads of the members of doors (migration 2280), next to the functions of 2110. Each reads
-- only p_tenant and leaves rport.tenant_id as it was.

-- device_door_members: the members of the doors p_door_ids of p_tenant.
CREATE FUNCTION device_door_members(p_tenant text, p_door_ids text[])
    RETURNS TABLE (door_id text, client_id text, role text, "position" integer)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    RETURN QUERY SELECT m.door_id, m.client_id, m.role, m.position FROM door_members m
                 WHERE m.tenant_id = p_tenant AND m.door_id = ANY (p_door_ids);
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

-- device_member_entry_doors: the doors of p_tenant of which p_client_id is an entry after the first.
CREATE FUNCTION device_member_entry_doors(p_tenant text, p_client_id text)
    RETURNS TABLE (id text, name text, entry_client_id text, listen text, sources jsonb, exit_client_id text,
                  target text, enabled boolean, created_at timestamptz, created_by text, updated_at timestamptz,
                  updated_by text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    RETURN QUERY SELECT d.id, d.name, d.entry_client_id, d.listen, d.sources, d.exit_client_id, d.target, d.enabled,
                        d.created_at, d.created_by, d.updated_at, d.updated_by
                 FROM doors d JOIN door_members m ON m.tenant_id = d.tenant_id AND m.door_id = d.id
                 WHERE d.tenant_id = p_tenant AND m.client_id = p_client_id AND m.role = 'entry'
                 ORDER BY d.name COLLATE "C", d.id;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

-- Granted to device roles by migrate.GrantDevice (postgres.DoorMembersDeviceFunctions), never here: a device process of
-- the previous release refuses a SECURITY DEFINER function it doesn't know. Until they are granted, device processes
-- serve every door with its first entry and exit only.
REVOKE EXECUTE ON FUNCTION device_door_members(text, text[]), device_member_entry_doors(text, text) FROM PUBLIC;
