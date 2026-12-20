-- A person's connection through a sign-in (Postgres: migration 2000): who opened it, and whether it is encrypted to
-- the device ('device'), readable on the server ('server', browser terminals and drives too) or a public port ('').
ALTER TABLE tunnel_connections ADD COLUMN username TEXT NOT NULL DEFAULT '';
ALTER TABLE tunnel_connections ADD COLUMN encryption TEXT NOT NULL DEFAULT '';
