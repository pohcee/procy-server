-- Copies and cloud drives in device profiles: those of a profile (JSON, server/deviceprofiles Storage), and in
-- storage_copies and storage_drives which profile made one, of which of its entries ('' for one that people keep), and the
-- device's own folder in it ('' without one).
ALTER TABLE device_profiles ADD COLUMN storage TEXT NOT NULL DEFAULT '{}';
ALTER TABLE storage_copies ADD COLUMN profile_id TEXT NOT NULL DEFAULT '';
ALTER TABLE storage_copies ADD COLUMN profile_item_id TEXT NOT NULL DEFAULT '';
ALTER TABLE storage_copies ADD COLUMN profile_folder TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX storage_copies_profile ON storage_copies (tenant_id, profile_id, profile_item_id, client_id) WHERE profile_id <> '';
ALTER TABLE storage_drives ADD COLUMN profile_id TEXT NOT NULL DEFAULT '';
ALTER TABLE storage_drives ADD COLUMN profile_item_id TEXT NOT NULL DEFAULT '';
ALTER TABLE storage_drives ADD COLUMN profile_folder TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX storage_drives_profile ON storage_drives (tenant_id, profile_id, profile_item_id, client_id) WHERE profile_id <> '';
-- The folders of locations that devices of profiles were given ("name" in "parent"): no other device gets one, since its
-- files stay in it. No foreign key: they outlive the device, and shared storage has no location.
CREATE TABLE storage_folders (
    tenant_id   TEXT     NOT NULL,
    location_id TEXT     NOT NULL,
    parent      TEXT     NOT NULL,
    name        TEXT     NOT NULL,
    client_id   TEXT     NOT NULL,
    created_at  DATETIME NOT NULL,
    PRIMARY KEY (tenant_id, location_id, parent, name)
);
