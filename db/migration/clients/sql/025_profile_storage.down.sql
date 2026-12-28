DROP INDEX storage_drives_profile;
ALTER TABLE storage_drives DROP COLUMN profile_folder;
ALTER TABLE storage_drives DROP COLUMN profile_item_id;
ALTER TABLE storage_drives DROP COLUMN profile_id;
DROP INDEX storage_copies_profile;
ALTER TABLE storage_copies DROP COLUMN profile_folder;
ALTER TABLE storage_copies DROP COLUMN profile_item_id;
ALTER TABLE storage_copies DROP COLUMN profile_id;
ALTER TABLE device_profiles DROP COLUMN storage;
