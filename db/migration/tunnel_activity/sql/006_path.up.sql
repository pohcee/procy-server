-- How a connection's bytes go (Postgres: migration 2690): 'direct' between its two ends (share/direct), '' through the server.
ALTER TABLE tunnel_connections ADD COLUMN path TEXT NOT NULL DEFAULT '';
