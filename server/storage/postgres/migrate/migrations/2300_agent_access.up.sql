-- Agent access (server/agentaccess, stream F): the organization's switch (no row: off), AI agents with their tokens
-- (only a hash of the secret), the tools published to them (spec: JSON of devices, agents and the script or HTTP
-- settings), and the calls they made. Only the application role reads them (API processes); device processes don't,
-- so there is no device function or grant. Times are set and compared with now() of this database, the one clock
-- every node shares; the agent's row is locked while its limits are checked.
CREATE TABLE agent_settings (
    tenant_id  text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE PRIMARY KEY,
    enabled    boolean     NOT NULL DEFAULT false,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by text        NOT NULL
);
SELECT rport_enable_rls('agent_settings');

CREATE TABLE agents (
    tenant_id       text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id              text        NOT NULL,
    name            text        NOT NULL,
    description     text        NOT NULL DEFAULT '' CHECK (length(description) <= 2000),
    enabled         boolean     NOT NULL DEFAULT true,
    rate_per_minute integer     NOT NULL CHECK (rate_per_minute BETWEEN 1 AND 600),
    max_concurrent  integer     NOT NULL CHECK (max_concurrent BETWEEN 1 AND 20),
    created_at      timestamptz NOT NULL DEFAULT now(),
    created_by      text        NOT NULL,
    updated_at      timestamptz NOT NULL DEFAULT now(),
    updated_by      text        NOT NULL,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, name)
);
SELECT rport_enable_rls('agents');

CREATE TABLE agent_tokens (
    tenant_id    text        NOT NULL,
    id           text        NOT NULL,
    agent_id     text        NOT NULL,
    name         text        NOT NULL DEFAULT '',
    hash         text        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    created_by   text        NOT NULL,
    expires_at   timestamptz,
    last_used_at timestamptz,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, agent_id) REFERENCES agents (tenant_id, id) ON DELETE CASCADE
);
SELECT rport_enable_rls('agent_tokens');

CREATE TABLE agent_tools (
    tenant_id   text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id          text        NOT NULL,
    name        text        NOT NULL,
    title       text        NOT NULL DEFAULT '',
    description text        NOT NULL DEFAULT '',
    kind        text        NOT NULL CHECK (kind IN ('script', 'http')),
    approval    text        NOT NULL CHECK (approval IN ('always', 'writes', 'never')),
    enabled     boolean     NOT NULL DEFAULT true,
    version     integer     NOT NULL DEFAULT 1,
    spec        jsonb       NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    created_by  text        NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    updated_by  text        NOT NULL,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, name)
);
SELECT rport_enable_rls('agent_tools');

CREATE TABLE agent_calls (
    tenant_id    text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id           text        NOT NULL,
    agent_id     text        NOT NULL,
    tool_id      text        NOT NULL,
    tool_version integer     NOT NULL,
    client_id    text        NOT NULL DEFAULT '',
    fingerprint  text        NOT NULL DEFAULT '',
    state        text        NOT NULL CHECK (state IN ('waiting', 'running', 'done', 'failed', 'denied', 'cancelled', 'refused', 'expired')),
    request_id   text        NOT NULL DEFAULT '',
    params       jsonb       NOT NULL DEFAULT '{}',
    outcome      jsonb       NOT NULL DEFAULT '{}',
    result       text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    started_at   timestamptz,
    finished_at  timestamptz,
    heartbeat_at timestamptz,
    PRIMARY KEY (tenant_id, id)
);
SELECT rport_enable_rls('agent_calls');
CREATE INDEX agent_calls_agent ON agent_calls (tenant_id, agent_id, created_at);
CREATE INDEX agent_calls_state ON agent_calls (tenant_id, state);
CREATE INDEX agent_calls_fingerprint ON agent_calls (tenant_id, agent_id, fingerprint, state);

-- The access requests agents filed (purpose: one call, or a window on a device) and, until decided, what the approver
-- is shown of a call (an HTTP body).
CREATE TABLE agent_requests (
    tenant_id    text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    request_id   text        NOT NULL,
    agent_id     text        NOT NULL,
    purpose      text        NOT NULL CHECK (purpose IN ('call', 'window')),
    client_id    text        NOT NULL,
    scope        text        NOT NULL DEFAULT '',
    tool_id      text        NOT NULL DEFAULT '',
    call_id      text        NOT NULL DEFAULT '',
    summary      text        NOT NULL DEFAULT '',
    args         text        NOT NULL DEFAULT '',
    body         text        NOT NULL DEFAULT '',
    body_bytes   integer     NOT NULL DEFAULT 0,
    content_type text        NOT NULL DEFAULT '',
    hidden       text        NOT NULL DEFAULT '',
    cleared      boolean     NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, request_id)
);
SELECT rport_enable_rls('agent_requests');
CREATE INDEX agent_requests_agent ON agent_requests (tenant_id, agent_id, client_id, purpose, created_at);
CREATE INDEX agent_requests_tool ON agent_requests (tenant_id, tool_id, purpose, created_at);

-- Requests an agent sent, a minute at a time.
CREATE TABLE agent_request_counts (
    tenant_id text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    agent_id  text        NOT NULL,
    minute    timestamptz NOT NULL,
    n         integer     NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, agent_id, minute)
);
SELECT rport_enable_rls('agent_request_counts');

-- Operator access notices (migration 2330): a platform operator who makes or deletes an agent, changes whether it
-- can be used or its limits, makes or revokes its token, publishes a tool to it (or changes or withdraws one), or
-- turns agent access on or off in an organization, in a transaction of the operator API or of a session switched
-- into the organization (rport.access_by), is told to its administrators like a service account's token: a notice of
-- kind account about the agent's requester name ("agent:<name>/<id>"), which goes to the administrators only (an
-- agent has no email address). The functions are plpgsql, so they may name what 2330 makes: on a new database 2330
-- runs after this migration, and nothing calls them before. Nothing without rport.access_by.
--
-- rport_operator_access_agent writes (or adds p_change to) the transaction's notice about the agent p_agent of p_tenant
-- (nothing for an agent that is gone: its deletion tells of itself).
CREATE FUNCTION rport_operator_access_agent(p_tenant text, p_agent text, p_change text)
    RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
    v_name text;
BEGIN
    IF rport_operator_access_by() = '' OR coalesce(p_tenant, '') = '' OR left(p_tenant, 1) = '_' THEN
        RETURN;
    END IF;
    PERFORM set_config('rport.tenant_id', p_tenant, true);
    SELECT a.name INTO v_name FROM agents a WHERE a.tenant_id = p_tenant AND a.id = p_agent;
    IF v_name IS NOT NULL THEN
        PERFORM rport_operator_access_agent_named(p_tenant, 'agent:' || v_name || '/' || p_agent, p_change);
    END IF;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
END
$$;

-- rport_operator_access_agent_named writes the notice about the agent of requester name p_username; the caller has set
-- rport.tenant_id to p_tenant.
CREATE FUNCTION rport_operator_access_agent_named(p_tenant text, p_username text, p_change text)
    RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
    INSERT INTO operator_access_notices AS n (tenant_id, username, kind, changes, actor, reason, recipients)
        VALUES (p_tenant, p_username, 'account', ARRAY[p_change], substr(rport_operator_access_by(), 10),
                left(coalesce(current_setting('rport.access_reason', true), ''), 500), rport_operator_access_admins(p_tenant, ''))
        ON CONFLICT (tenant_id, username, txid, device_id, account) DO UPDATE SET
            changes = rport_operator_access_union(n.changes, EXCLUDED.changes),
            recipients = rport_operator_access_union(n.recipients, EXCLUDED.recipients);
END
$$;

-- An agent was made or deleted, renamed, enabled or disabled, or its limits changed.
CREATE FUNCTION rport_operator_access_agents() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
    r record;
BEGIN
    IF rport_operator_access_by() = '' THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.name IS NOT DISTINCT FROM OLD.name AND NEW.enabled IS NOT DISTINCT FROM OLD.enabled
       AND NEW.rate_per_minute IS NOT DISTINCT FROM OLD.rate_per_minute AND NEW.max_concurrent IS NOT DISTINCT FROM OLD.max_concurrent THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        r := OLD;
    ELSE
        r := NEW;
    END IF;
    IF left(r.tenant_id, 1) = '_' THEN
        RETURN NULL;
    END IF;
    PERFORM set_config('rport.tenant_id', r.tenant_id, true);
    PERFORM rport_operator_access_agent_named(r.tenant_id, 'agent:' || r.name || '/' || r.id, 'agent');
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN NULL;
END
$$;
CREATE TRIGGER agents_operator_access
    AFTER INSERT OR UPDATE OR DELETE ON agents
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_agents();

-- An agent's token was made, changed or revoked.
CREATE FUNCTION rport_operator_access_agent_tokens() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    r record;
BEGIN
    IF rport_operator_access_by() = '' THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.hash IS NOT DISTINCT FROM OLD.hash AND NEW.expires_at IS NOT DISTINCT FROM OLD.expires_at
       AND NEW.agent_id IS NOT DISTINCT FROM OLD.agent_id THEN
        RETURN NULL; -- last_used_at
    END IF;
    IF TG_OP = 'DELETE' THEN
        r := OLD;
    ELSE
        r := NEW;
    END IF;
    PERFORM rport_operator_access_agent(r.tenant_id, r.agent_id, 'agent_token');
    RETURN NULL;
END
$$;
CREATE TRIGGER agent_tokens_operator_access
    AFTER INSERT OR UPDATE OR DELETE ON agent_tokens
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_agent_tokens();

-- A tool was published to agents, changed or withdrawn: each agent it was or is published to (spec.agent_ids).
CREATE FUNCTION rport_operator_access_agent_tools() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    v_tenant text;
    v_ids text[] := '{}';
    v_id text;
BEGIN
    IF rport_operator_access_by() = '' THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.spec IS NOT DISTINCT FROM OLD.spec AND NEW.kind IS NOT DISTINCT FROM OLD.kind
       AND NEW.approval IS NOT DISTINCT FROM OLD.approval AND NEW.enabled IS NOT DISTINCT FROM OLD.enabled
       AND NEW.name IS NOT DISTINCT FROM OLD.name THEN
        RETURN NULL;
    END IF;
    IF TG_OP <> 'INSERT' THEN
        v_tenant := OLD.tenant_id;
        v_ids := v_ids || ARRAY(SELECT jsonb_array_elements_text(coalesce(OLD.spec -> 'agent_ids', '[]'::jsonb)));
    END IF;
    IF TG_OP <> 'DELETE' THEN
        v_tenant := NEW.tenant_id;
        v_ids := v_ids || ARRAY(SELECT jsonb_array_elements_text(coalesce(NEW.spec -> 'agent_ids', '[]'::jsonb)));
    END IF;
    FOR v_id IN SELECT DISTINCT x FROM unnest(v_ids) AS x ORDER BY x LOOP
        PERFORM rport_operator_access_agent(v_tenant, v_id, 'agent_tool');
    END LOOP;
    RETURN NULL;
END
$$;
CREATE TRIGGER agent_tools_operator_access
    AFTER INSERT OR UPDATE OR DELETE ON agent_tools
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_agent_tools();

-- Agent access was turned on or off in the organization: each of its agents.
CREATE FUNCTION rport_operator_access_agent_settings() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    prev text := current_setting('rport.tenant_id', true);
    a record;
BEGIN
    IF rport_operator_access_by() = '' OR left(NEW.tenant_id, 1) = '_' THEN
        RETURN NULL;
    END IF;
    IF NEW.enabled IS NOT DISTINCT FROM (CASE WHEN TG_OP = 'UPDATE' THEN OLD.enabled ELSE false END) THEN
        RETURN NULL;
    END IF;
    PERFORM set_config('rport.tenant_id', NEW.tenant_id, true);
    FOR a IN SELECT id, name FROM agents WHERE tenant_id = NEW.tenant_id ORDER BY name LOOP
        PERFORM rport_operator_access_agent_named(NEW.tenant_id, 'agent:' || a.name || '/' || a.id, 'agent_access');
    END LOOP;
    PERFORM set_config('rport.tenant_id', coalesce(prev, ''), true);
    RETURN NULL;
END
$$;
CREATE TRIGGER agent_settings_operator_access
    AFTER INSERT OR UPDATE ON agent_settings
    FOR EACH ROW EXECUTE FUNCTION rport_operator_access_agent_settings();

-- the triggers run as the owner; nothing else needs these
REVOKE EXECUTE ON FUNCTION rport_operator_access_agent(text, text, text) FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION rport_operator_access_agent_named(text, text, text) FROM PUBLIC;
