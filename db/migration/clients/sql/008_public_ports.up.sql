-- Public ports as an organization setting (standalone; Postgres keeps the same in migration 2050): the mode of each
-- organization, 'off', 'list' or 'open'. No row reads as 'open'. The server gives the default organization its row
-- at startup: [public_ports] new_organizations for a clients.db it created, 'open' for one that existed.
CREATE TABLE public_ports (
    tenant_id TEXT PRIMARY KEY,
    mode TEXT NOT NULL CHECK (mode IN ('off', 'list', 'open')),
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL DEFAULT ''
);
