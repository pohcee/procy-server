-- what a shared storage session's client understands (storage_full), and whether procy asked it read only
-- (read_only becomes what the person may do: asked, or rules giving read access only)
ALTER TABLE shared_storage_sessions ADD COLUMN asked_read_only boolean NOT NULL DEFAULT false;
ALTER TABLE shared_storage_sessions ADD COLUMN capabilities text NOT NULL DEFAULT '';
-- every organization's rows: the schema owner isn't exempt from the forced row level security (as 2490)
ALTER TABLE shared_storage_sessions NO FORCE ROW LEVEL SECURITY;
UPDATE shared_storage_sessions SET asked_read_only = read_only;
ALTER TABLE shared_storage_sessions FORCE ROW LEVEL SECURITY;
