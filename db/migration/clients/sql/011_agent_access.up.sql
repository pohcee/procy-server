-- Agent access (server/agentaccess): the organization's switch (no row: off), AI agents with their tokens (only a
-- hash of the secret), the tools published to them (spec: JSON of devices, agents and the script or HTTP settings),
-- and the calls they made. Times are UTC.
CREATE TABLE agent_settings (
    tenant_id TEXT NOT NULL DEFAULT 'default' PRIMARY KEY,
    enabled BOOLEAN NOT NULL DEFAULT 0,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL
);

CREATE TABLE agents (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT 1,
    rate_per_minute INTEGER NOT NULL,
    max_concurrent INTEGER NOT NULL,
    created_at DATETIME NOT NULL,
    created_by TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, name)
);

CREATE TABLE agent_tokens (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    agent_id TEXT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    hash TEXT NOT NULL,
    created_at DATETIME NOT NULL,
    created_by TEXT NOT NULL,
    expires_at DATETIME,
    last_used_at DATETIME,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, agent_id) REFERENCES agents (tenant_id, id) ON DELETE CASCADE
);

CREATE TABLE agent_tools (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    name TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL,
    approval TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT 1,
    version INTEGER NOT NULL DEFAULT 1,
    spec TEXT NOT NULL,
    created_at DATETIME NOT NULL,
    created_by TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, name),
    CHECK (kind IN ('script', 'http')),
    CHECK (approval IN ('always', 'writes', 'never'))
);

CREATE TABLE agent_calls (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    agent_id TEXT NOT NULL,
    tool_id TEXT NOT NULL,
    tool_version INTEGER NOT NULL,
    client_id TEXT NOT NULL DEFAULT '',
    fingerprint TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL,
    request_id TEXT NOT NULL DEFAULT '',
    params TEXT NOT NULL DEFAULT '{}',
    outcome TEXT NOT NULL DEFAULT '{}',
    result TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL,
    started_at DATETIME,
    finished_at DATETIME,
    heartbeat_at DATETIME,
    PRIMARY KEY (tenant_id, id),
    CHECK (state IN ('waiting', 'running', 'done', 'failed', 'denied', 'cancelled', 'refused', 'expired'))
);
CREATE INDEX agent_calls_agent ON agent_calls (tenant_id, agent_id, created_at);
CREATE INDEX agent_calls_state ON agent_calls (tenant_id, state);
CREATE INDEX agent_calls_fingerprint ON agent_calls (tenant_id, agent_id, fingerprint, state);
