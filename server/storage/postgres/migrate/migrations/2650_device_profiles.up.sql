-- Settings of devices kept on the server (server/deviceprofiles; clients.db 023_device_profiles): device profiles with
-- the client groups and devices they are for, a device's own settings, and what each device was sent last. settings is
-- the JSON of share/devicesettings Put, reply that of its Reply, as text: the server reads them whole.
--
-- Only the application role reads and writes them: the api processes work out each device's settings and send them
-- through the process that holds the device. What is of a device or a client group goes with it.
CREATE TABLE device_profiles (
    tenant_id   text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id          text        NOT NULL,
    name        text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    position    integer     NOT NULL,
    settings    text        NOT NULL,
    created_at  timestamptz NOT NULL,
    created_by  text        NOT NULL,
    updated_at  timestamptz NOT NULL,
    updated_by  text        NOT NULL,
    PRIMARY KEY (tenant_id, id)
);
CREATE UNIQUE INDEX device_profiles_name ON device_profiles (tenant_id, lower(name));
SELECT rport_enable_rls('device_profiles');
SELECT rport_track_changes('device_profiles', 'device_profiles', 'id');

CREATE TABLE device_profile_groups (
    tenant_id  text NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    profile_id text NOT NULL,
    group_id   text COLLATE "C" NOT NULL,
    PRIMARY KEY (tenant_id, profile_id, group_id),
    FOREIGN KEY (tenant_id, profile_id) REFERENCES device_profiles (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT device_profile_groups_group FOREIGN KEY (tenant_id, group_id) REFERENCES client_groups (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX device_profile_groups_id ON device_profile_groups (tenant_id, group_id);
SELECT rport_enable_rls('device_profile_groups');

CREATE TABLE device_profile_clients (
    tenant_id  text NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    profile_id text NOT NULL,
    client_id  text NOT NULL,
    PRIMARY KEY (tenant_id, profile_id, client_id),
    FOREIGN KEY (tenant_id, profile_id) REFERENCES device_profiles (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX device_profile_clients_id ON device_profile_clients (tenant_id, client_id);
SELECT rport_enable_rls('device_profile_clients');

CREATE TABLE device_settings (
    tenant_id  text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    client_id  text        NOT NULL,
    settings   text        NOT NULL,
    updated_at timestamptz NOT NULL,
    updated_by text        NOT NULL,
    PRIMARY KEY (tenant_id, client_id),
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE
);
SELECT rport_enable_rls('device_settings');
SELECT rport_track_changes('device_settings', 'device_settings', 'client_id');

-- key names the connection and settings sent last, claim that send, so that one api process does it
CREATE TABLE device_settings_status (
    tenant_id  text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    client_id  text        NOT NULL,
    key        text        NOT NULL,
    claim      text        NOT NULL,
    sent_at    timestamptz NOT NULL,
    pending    boolean     NOT NULL,
    error      text        NOT NULL DEFAULT '',
    reply      text        NOT NULL DEFAULT '',
    replied_at timestamptz,
    PRIMARY KEY (tenant_id, client_id),
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id) ON DELETE CASCADE
);
SELECT rport_enable_rls('device_settings_status');
