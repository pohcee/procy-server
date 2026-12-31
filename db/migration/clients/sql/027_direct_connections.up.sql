-- Direct connections (server/directconn; standalone, Postgres keeps the same in migration 2690): each organization's
-- public keys that tokens are signed with, and the origins of the web pages that may ask (JSON). No row: none.
CREATE TABLE direct_connections (
    tenant_id TEXT PRIMARY KEY,
    setting TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL DEFAULT ''
);
