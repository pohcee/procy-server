-- A personal SSH key that the procy command line may sign in with (POST /me/ssh-keys/{id}/sign): its owner opts in,
-- so the keys from before can't be used so until they do (clients.db 017_ssh_keys_cli).
-- No new table, function or grant: the table keeps its row-level security and grants.
ALTER TABLE user_ssh_keys ADD COLUMN cli boolean NOT NULL DEFAULT false;
