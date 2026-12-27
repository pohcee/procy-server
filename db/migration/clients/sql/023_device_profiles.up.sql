-- Settings of devices kept on the server (server/deviceprofiles): device profiles with the client groups and devices
-- they are for, a device's own settings, and what each device was sent last. settings is JSON (share/devicesettings
-- Put).
CREATE TABLE device_profiles (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    id TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    position INTEGER NOT NULL,
    settings TEXT NOT NULL,
    created_at DATETIME NOT NULL,
    created_by TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    PRIMARY KEY (tenant_id, id)
);
CREATE UNIQUE INDEX device_profiles_name ON device_profiles (tenant_id, lower(name));

-- kind 'group': id is a client group's (client_groups.db; the server takes a deleted one out), 'client': a device's
CREATE TABLE device_profile_targets (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    profile_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('group', 'client')),
    id TEXT NOT NULL,
    PRIMARY KEY (tenant_id, profile_id, kind, id)
);
CREATE INDEX device_profile_targets_id ON device_profile_targets (tenant_id, kind, id);
CREATE TRIGGER device_profiles_delete_targets AFTER DELETE ON device_profiles
BEGIN
    DELETE FROM device_profile_targets WHERE tenant_id = OLD.tenant_id AND profile_id = OLD.id;
END;

CREATE TABLE device_settings (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    client_id TEXT NOT NULL,
    settings TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    PRIMARY KEY (tenant_id, client_id)
);

-- key names the connection and settings sent last, claim that send; reply is the JSON of the device's last answer
CREATE TABLE device_settings_status (
    tenant_id TEXT NOT NULL DEFAULT 'default',
    client_id TEXT NOT NULL,
    key TEXT NOT NULL,
    claim TEXT NOT NULL,
    sent_at DATETIME NOT NULL,
    pending BOOLEAN NOT NULL,
    error TEXT NOT NULL DEFAULT '',
    reply TEXT NOT NULL DEFAULT '',
    replied_at DATETIME,
    PRIMARY KEY (tenant_id, client_id)
);

-- What is of a device goes with it. A later migration that rebuilds clients must create this trigger again.
CREATE TRIGGER clients_delete_device_settings AFTER DELETE ON clients
BEGIN
    DELETE FROM device_profile_targets WHERE tenant_id = OLD.tenant_id AND kind = 'client' AND id = OLD.id;
    DELETE FROM device_settings WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
    DELETE FROM device_settings_status WHERE tenant_id = OLD.tenant_id AND client_id = OLD.id;
END;
