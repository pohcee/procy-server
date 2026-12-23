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
