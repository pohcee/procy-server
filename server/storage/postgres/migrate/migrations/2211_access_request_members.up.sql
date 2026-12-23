-- Access requests (stream B): the devices that matched a client group that needs approval. A device keeps needing
-- approval under that group's policy while it is a member, also after what it reports no longer matches the group,
-- until an administrator releases it (left_at: when the server saw it no longer match; released: let go, kept so that
-- the device's credential doesn't hold it again). Deleted with the policy.
--
-- client_auth_id is the device's credential when it became a member. While it wasn't shared with another device that
-- isn't held (auth_shared), a new client ID that signs in with it is held too (via_auth): the same machine.
-- mailed_on, audit_day and audit_count limit the administrators' mail and the audit entries of a device that flips.
CREATE TABLE access_request_members (
    tenant_id      text        NOT NULL,
    group_id       text        NOT NULL,
    client_id      text        NOT NULL,
    since          timestamptz NOT NULL DEFAULT now(),
    left_at        timestamptz,
    client_auth_id text        NOT NULL DEFAULT '',
    auth_shared    boolean     NOT NULL DEFAULT false,
    via_auth       boolean     NOT NULL DEFAULT false,
    released       boolean     NOT NULL DEFAULT false,
    mailed_on      text        NOT NULL DEFAULT '',
    audit_day      text        NOT NULL DEFAULT '',
    audit_count    integer     NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, group_id, client_id),
    FOREIGN KEY (tenant_id, group_id) REFERENCES access_request_policies (tenant_id, group_id) ON DELETE CASCADE
);
SELECT rport_enable_rls('access_request_members');
CREATE INDEX access_request_members_client ON access_request_members (tenant_id, client_id);
CREATE INDEX access_request_members_auth ON access_request_members (tenant_id, client_auth_id);
CREATE INDEX IF NOT EXISTS clients_by_auth_id ON clients (tenant_id, client_auth_id);
CREATE INDEX IF NOT EXISTS client_state_by_auth_id ON client_state (tenant_id, client_auth_id);

-- Turning a policy on or off is in the change feed: every node drops what it remembers of the organization having
-- none (accessrequests.NoPolicies), so that its devices' connects record memberships again.
SELECT rport_track_changes('access_request_policies', 'access_request_policies', 'tenant_id');

-- A device is stored as reported by a device process (client_state), as a clients row, or both: as in the view
-- client_records (migration 1100), the reported state's credential wins. These functions read the credential from
-- either, without the documents (details), so that a device connected through a device process counts too.
--
-- rport_access_note and rport_access_held have the invoker's rights (row-level security and the caller's privileges
-- apply; the device role has no rights on these tables, so only device_access_gating, as the schema owner, can use
-- them for it) and no SET search_path, so that the planner inlines rport_access_held into the statement that calls it
-- and reads only the rows of the devices asked for (a SET would make every check read every membership). Every name
-- in them is qualified with its schema, so that a caller's search_path can't send them to other tables.

-- rport_access_note: records that p_client matches the groups p_matching of p_tenant (only those with a policy). A
-- new membership keeps the client's stored credential, and whether a client that isn't held in any group (by its
-- own membership or through the credential) uses it too; a released one is a membership again. Shared
-- by the API's store and device_access_gating.
CREATE FUNCTION rport_access_note(p_tenant text, p_client text, p_matching text[], p_now timestamptz)
    RETURNS void LANGUAGE sql VOLATILE AS $$
    INSERT INTO public.access_request_members AS m (tenant_id, group_id, client_id, since, client_auth_id, auth_shared)
    SELECT p.tenant_id, p.group_id, p_client, p_now, coalesce(c.client_auth_id, ''),
        coalesce(c.client_auth_id, '') <> '' AND EXISTS (SELECT 1 FROM (SELECT cs.tenant_id, cs.client_id AS id, cs.client_auth_id FROM public.client_state cs
                UNION ALL SELECT k.tenant_id, k.id, k.client_auth_id FROM public.clients k WHERE NOT EXISTS
                    (SELECT 1 FROM public.client_state ks WHERE ks.tenant_id = k.tenant_id AND ks.client_id = k.id OFFSET 0)) o
            WHERE o.tenant_id = p.tenant_id AND o.client_auth_id = c.client_auth_id AND o.id <> p_client
            AND NOT EXISTS (SELECT 1 FROM public.access_request_members x
                WHERE x.tenant_id = p.tenant_id AND x.client_id = o.id AND NOT x.released)
            AND NOT EXISTS (SELECT 1 FROM public.access_request_members x
                WHERE x.tenant_id = p.tenant_id AND x.client_auth_id = o.client_auth_id AND x.client_id <> o.id
                AND NOT x.auth_shared AND NOT x.released))
    FROM public.access_request_policies p LEFT JOIN (SELECT cs.tenant_id, cs.client_id AS id, cs.client_auth_id FROM public.client_state cs
            UNION ALL SELECT k.tenant_id, k.id, k.client_auth_id FROM public.clients k WHERE NOT EXISTS
                (SELECT 1 FROM public.client_state ks WHERE ks.tenant_id = k.tenant_id AND ks.client_id = k.id OFFSET 0)) c
        ON c.tenant_id = p.tenant_id AND c.id = p_client
    WHERE p.tenant_id = p_tenant AND p.group_id = ANY (coalesce(p_matching, '{}'))
    ON CONFLICT (tenant_id, group_id, client_id) DO UPDATE SET released = false, left_at = NULL, via_auth = false,
        since = excluded.since, client_auth_id = excluded.client_auth_id, auth_shared = excluded.auth_shared
        WHERE m.released;
$$;

-- rport_access_held: (group_id, client_id) of the clients of p_tenant held in a group: by their own membership (not
-- released), or, without a row of their own in the group, by the credential of another's membership that wasn't
-- shared. p_all: every client, else those of p_clients (callers write p_all as a constant, for the plan).
CREATE FUNCTION rport_access_held(p_tenant text, p_all boolean, p_clients text[])
    RETURNS TABLE (group_id text, client_id text) LANGUAGE sql STABLE AS $$
    SELECT m.group_id, m.client_id FROM public.access_request_members m
        WHERE m.tenant_id = p_tenant AND NOT m.released AND (p_all OR m.client_id = ANY (p_clients))
    UNION
    SELECT s.group_id, c.id FROM (SELECT cs.tenant_id, cs.client_id AS id, cs.client_auth_id FROM public.client_state cs
            UNION ALL SELECT k.tenant_id, k.id, k.client_auth_id FROM public.clients k WHERE NOT EXISTS
                (SELECT 1 FROM public.client_state ks WHERE ks.tenant_id = k.tenant_id AND ks.client_id = k.id OFFSET 0)) c
        JOIN public.access_request_members s
        ON s.tenant_id = c.tenant_id AND s.client_auth_id = c.client_auth_id
        WHERE c.tenant_id = p_tenant AND (p_all OR c.id = ANY (p_clients)) AND c.client_auth_id <> ''
        AND NOT s.auth_shared AND NOT s.released AND s.client_id <> c.id
        AND NOT EXISTS (SELECT 1 FROM public.access_request_members x WHERE x.tenant_id = c.tenant_id
            AND x.group_id = s.group_id AND x.client_id = c.id);
$$;

-- device_access_gating: for a device process at a device's connect and before a public port. It records that
-- p_client matches the groups p_matching (rport_access_note), and returns the client groups of p_tenant that need
-- approval, with whether p_client is held in each (rport_access_held). It can only add memberships, which make a
-- device need approval: never fewer.
CREATE FUNCTION device_access_gating(p_tenant text, p_client text, p_matching text[])
    RETURNS TABLE (group_id text, held boolean)
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE prev text := current_setting('rport.tenant_id', true);
BEGIN
    PERFORM set_config('rport.tenant_id', coalesce(p_tenant, ''), true);
    IF coalesce(p_client, '') <> '' AND cardinality(coalesce(p_matching, '{}')) > 0 THEN
        PERFORM public.rport_access_note(p_tenant, p_client, p_matching, pg_catalog.now());
    END IF;
    RETURN QUERY SELECT p.group_id, h.client_id IS NOT NULL FROM public.access_request_policies p
        LEFT JOIN public.rport_access_held(p_tenant, false, ARRAY[p_client]) h ON h.group_id = p.group_id
        WHERE p.tenant_id = p_tenant;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;
-- Granted to device roles by migrate.GrantDevice (postgres.AccessRequestsDeviceFunctions), never here.
REVOKE EXECUTE ON FUNCTION device_access_gating(text, text, text[]) FROM PUBLIC;
