-- Tunnels between devices in device profiles (clients.db 024_profile_tunnels): the tunnels of a profile (JSON as text,
-- server/deviceprofiles Tunnel), and in doors which profile made a door, of which of its tunnels and for which device
-- ('' for one that people keep). The device role's functions don't return them: device processes need them for nothing.
ALTER TABLE device_profiles ADD COLUMN tunnels text NOT NULL DEFAULT '[]';
ALTER TABLE doors
    ADD COLUMN profile_id        text NOT NULL DEFAULT '',
    ADD COLUMN profile_tunnel_id text NOT NULL DEFAULT '',
    ADD COLUMN profile_client_id text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX doors_profile ON doors (tenant_id, profile_id, profile_tunnel_id, profile_client_id) WHERE profile_id <> '';
