-- Operator-enabled features (server/features): on a server with platform operators, features that cost the operator
-- per organization are turned on per organization by the operators, and an organization's administrators may ask for
-- one. A standalone server has no operators, so every feature is on there and these tables stay empty; they exist so
-- that the store is the same on both.
CREATE TABLE organization_features (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    key TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT 0,
    limit_bytes INTEGER NULL,
    changed_at DATETIME NOT NULL,
    changed_by TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, key),
    CHECK (limit_bytes IS NULL OR limit_bytes >= 0)
);

-- An organization's requests for a feature: one open request per feature at a time; a request is open, declined (by
-- an operator, with an answer), approved (the feature turned on) or withdrawn.
CREATE TABLE feature_requests (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    key TEXT NOT NULL,
    status TEXT NOT NULL,
    message TEXT NOT NULL DEFAULT '',
    answer TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL,
    created_by TEXT NOT NULL,
    decided_at DATETIME NULL,
    decided_by TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, id),
    CHECK (status IN ('open', 'declined', 'approved', 'withdrawn'))
);
CREATE UNIQUE INDEX feature_requests_open ON feature_requests (tenant_id, key) WHERE status = 'open';
CREATE INDEX feature_requests_key ON feature_requests (tenant_id, key, created_at);
