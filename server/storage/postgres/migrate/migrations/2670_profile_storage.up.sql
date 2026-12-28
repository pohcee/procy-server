-- Copies and cloud drives in device profiles (clients.db 025_profile_storage): those of a profile (JSON as text,
-- server/deviceprofiles Storage), and in storage_copies and storage_drives which profile made one, of which of its entries
-- ('' for one that people keep), and the device's own folder in it ('' without one).
ALTER TABLE device_profiles ADD COLUMN storage text NOT NULL DEFAULT '{}';
ALTER TABLE storage_copies
    ADD COLUMN profile_id      text NOT NULL DEFAULT '',
    ADD COLUMN profile_item_id text NOT NULL DEFAULT '',
    ADD COLUMN profile_folder  text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX storage_copies_profile ON storage_copies (tenant_id, profile_id, profile_item_id, client_id) WHERE profile_id <> '';
ALTER TABLE storage_drives
    ADD COLUMN profile_id      text NOT NULL DEFAULT '',
    ADD COLUMN profile_item_id text NOT NULL DEFAULT '',
    ADD COLUMN profile_folder  text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX storage_drives_profile ON storage_drives (tenant_id, profile_id, profile_item_id, client_id) WHERE profile_id <> '';

-- The folders of locations that devices of profiles were given ("name" in "parent"): no other device gets one, since its
-- files stay in it. No foreign keys to clients and storage_locations: they outlive the device, and shared storage has
-- no location.
CREATE TABLE storage_folders (
    tenant_id   text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    location_id text        NOT NULL,
    parent      text        NOT NULL,
    name        text        NOT NULL,
    client_id   text        NOT NULL,
    created_at  timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, location_id, parent, name)
);
SELECT rport_enable_rls('storage_folders');
