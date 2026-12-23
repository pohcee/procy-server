-- Access requests (stream B): the devices that matched a client group that needs approval. A device keeps needing
-- approval under that group's policy while it is a member, also after what it reports no longer matches the group,
-- until an administrator releases it (left_at: when the server saw it no longer match). Deleted with the policy.
CREATE TABLE access_request_members (
    tenant_id text        NOT NULL,
    group_id  text        NOT NULL,
    client_id text        NOT NULL,
    since     timestamptz NOT NULL DEFAULT now(),
    left_at   timestamptz,
    PRIMARY KEY (tenant_id, group_id, client_id),
    FOREIGN KEY (tenant_id, group_id) REFERENCES access_request_policies (tenant_id, group_id) ON DELETE CASCADE
);
SELECT rport_enable_rls('access_request_members');
CREATE INDEX access_request_members_client ON access_request_members (tenant_id, client_id);

-- device_access_gating: for a device process at a device's connect and before a public port. It records that
-- p_client matches the groups p_matching (only those with a policy; a membership already there is left as it is),
-- and returns the client groups of p_tenant that need approval, with whether p_client is a member of each. It can
-- only add memberships, which make a device need approval: never fewer.
CREATE FUNCTION device_access_gating(p_tenant text, p_client text, p_matching text[])
    RETURNS TABLE (group_id text, held boolean)
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    IF coalesce(p_client, '') <> '' THEN
        INSERT INTO access_request_members (tenant_id, group_id, client_id)
            SELECT p.tenant_id, p.group_id, p_client FROM access_request_policies p
            WHERE p.tenant_id = p_tenant AND p.group_id = ANY (coalesce(p_matching, '{}'))
            ON CONFLICT DO NOTHING;
    END IF;
    RETURN QUERY SELECT p.group_id, m.client_id IS NOT NULL FROM access_request_policies p
        LEFT JOIN access_request_members m ON m.tenant_id = p.tenant_id AND m.group_id = p.group_id
            AND m.client_id = p_client
        WHERE p.tenant_id = p_tenant;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;
-- Granted to device roles by migrate.GrantDevice (postgres.AccessRequestsDeviceFunctions), never here.
REVOKE EXECUTE ON FUNCTION device_access_gating(text, text, text[]) FROM PUBLIC;
