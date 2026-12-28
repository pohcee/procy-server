DROP INDEX doors_profile;
ALTER TABLE doors DROP COLUMN profile_client_id;
ALTER TABLE doors DROP COLUMN profile_tunnel_id;
ALTER TABLE doors DROP COLUMN profile_id;
ALTER TABLE device_profiles DROP COLUMN tunnels;
