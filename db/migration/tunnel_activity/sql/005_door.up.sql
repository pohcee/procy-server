-- Local doors (share/doors): a door's connections are rows with protocol 'door' and the door's ID as tunnel_id; this
-- index serves a door's counts and the activity filtered to one door or tunnel.
CREATE INDEX tunnel_connections_tunnel ON tunnel_connections (tenant_id, tunnel_id, started_at DESC);
