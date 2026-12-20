-- The check of migration 2120 for the rows stored before it. On its own: reading them all here doesn't stop running nodes
-- from reading and writing the activity.
ALTER TABLE tunnel_connections VALIDATE CONSTRAINT tunnel_connections_protocol_check;
