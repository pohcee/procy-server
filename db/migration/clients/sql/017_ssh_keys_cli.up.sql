-- A personal SSH key that the procy command line may sign in with (POST /me/ssh-keys/{id}/sign): its owner opts in,
-- so the keys from before can't be used so until they do.
ALTER TABLE user_ssh_keys ADD COLUMN cli BOOLEAN NOT NULL DEFAULT 0;
