-- what a shared storage session's client understands (storage_full), and whether procy asked it read only
-- (read_only becomes what the person may do: asked, or rules giving read access only)
ALTER TABLE shared_storage_sessions ADD COLUMN asked_read_only boolean NOT NULL DEFAULT false;
ALTER TABLE shared_storage_sessions ADD COLUMN capabilities text NOT NULL DEFAULT '';
UPDATE shared_storage_sessions SET asked_read_only = read_only;
