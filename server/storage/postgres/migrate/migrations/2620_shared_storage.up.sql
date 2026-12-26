-- Shared storage (server/sharedstorage; clients.db 020_shared_storage): one storage place per organization that its
-- devices copy into and its people open as a drive. place is '' (not chosen yet), 'procy' (Procy storage) or
-- 'location' (location_id, one of the organization's key-based storage locations; no foreign key: the API refuses to
-- delete or move the location shared storage is in); folder is '' or ends with '/'. off_since is when it was turned
-- off (NULL while on or never on).
--
-- Copies and cloud drives into shared storage use the location id 'shared': the store makes a row of that id in
-- storage_locations (bucket '') the first time one is written, which the cloud storage API never lists.
--
-- Only the API processes read and write these tables (no device functions, no grant). A node of the previous release
-- beside this one, and going back to it, need nothing: it reads none of these tables; the 'shared' row of
-- storage_locations is one it would list as a location without a bucket.
CREATE TABLE shared_storage (
    tenant_id   text        NOT NULL PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    enabled     boolean     NOT NULL DEFAULT false,
    name        text        NOT NULL,
    place       text        NOT NULL DEFAULT '' CHECK (place IN ('', 'procy', 'location')),
    location_id text        NOT NULL DEFAULT '',
    folder      text        NOT NULL DEFAULT '',
    off_since   timestamptz,
    created_at  timestamptz NOT NULL,
    created_by  text        NOT NULL,
    updated_at  timestamptz NOT NULL,
    updated_by  text        NOT NULL
);
SELECT rport_enable_rls('shared_storage');

-- Who may use shared storage besides administrators: a user group, a folder ('' = everything) and read or write.
CREATE TABLE shared_storage_rules (
    tenant_id  text NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id         text NOT NULL,
    group_name text NOT NULL,
    folder     text NOT NULL DEFAULT '',
    access     text NOT NULL CHECK (access IN ('read', 'write')),
    PRIMARY KEY (tenant_id, id),
    CONSTRAINT shared_storage_rules_group_folder UNIQUE (tenant_id, group_name, folder)
);
SELECT rport_enable_rls('shared_storage_rules');

-- A person's shared storage drive (procy mount shared) on their computer: opened, heard of at each token, ended by
-- them or disconnected by an administrator (ended_by).
CREATE TABLE shared_storage_sessions (
    tenant_id     text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id            text        NOT NULL,
    username      text        NOT NULL,
    computer      text        NOT NULL DEFAULT '',
    mount         text        NOT NULL DEFAULT '',
    read_only     boolean     NOT NULL DEFAULT false,
    bytes_written bigint      NOT NULL DEFAULT 0,
    bytes_read    bigint      NOT NULL DEFAULT 0,
    opened_at     timestamptz NOT NULL,
    seen_at       timestamptz NOT NULL,
    ended_at      timestamptz,
    ended_by      text        NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX shared_storage_sessions_user ON shared_storage_sessions (tenant_id, username);
SELECT rport_enable_rls('shared_storage_sessions');
