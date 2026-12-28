-- Tunnels between devices in device profiles: the tunnels of a profile (JSON, server/deviceprofiles Tunnel), and in doors
-- which profile made a door, of which of its tunnels and for which device ('' for one that people keep).
ALTER TABLE device_profiles ADD COLUMN tunnels TEXT NOT NULL DEFAULT '[]';
ALTER TABLE doors ADD COLUMN profile_id TEXT NOT NULL DEFAULT '';
ALTER TABLE doors ADD COLUMN profile_tunnel_id TEXT NOT NULL DEFAULT '';
ALTER TABLE doors ADD COLUMN profile_client_id TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX doors_profile ON doors (tenant_id, profile_id, profile_tunnel_id, profile_client_id) WHERE profile_id <> '';
