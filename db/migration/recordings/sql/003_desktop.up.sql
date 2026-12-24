-- Recordings of remote desktops (standalone; Postgres keeps the same in migration 2420). A desktop recording is a row
-- of session_recordings with kind 'desktop'; its pictures are files outside the database, listed in
-- desktop_recording_parts. Desktop rows keep chunks, stored_bytes and seal at their defaults, so that 0.36 counts
-- nothing of them in the terminals' usage and reads them as unsealed.
ALTER TABLE recording_settings ADD COLUMN desktop_mode TEXT NOT NULL DEFAULT 'off'
    CHECK (desktop_mode IN ('off', 'on', 'required'));
ALTER TABLE recording_usage ADD COLUMN desktop_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session_recordings ADD COLUMN blobs INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session_recordings ADD COLUMN desktop_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session_recordings ADD COLUMN picture_every_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session_recordings ADD COLUMN deleting_at INTEGER NULL;
ALTER TABLE session_recordings ADD COLUMN missing_blobs INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session_recordings ADD COLUMN desktop_seal BLOB NULL;

CREATE TABLE desktop_recording_parts (
    tenant_id    TEXT    NOT NULL,
    recording_id TEXT    NOT NULL,
    seq          INTEGER NOT NULL,
    at_ms        INTEGER NOT NULL,
    end_ms       INTEGER NOT NULL,
    screen       INTEGER NOT NULL,
    width        INTEGER NOT NULL,
    height       INTEGER NOT NULL,
    plain_bytes  INTEGER NOT NULL,
    stored_bytes INTEGER NOT NULL,
    tag          BLOB    NOT NULL,
    PRIMARY KEY (tenant_id, recording_id, seq)
);
-- A recording deleted by a release that doesn't know desktops (0.37 on this database) takes its parts with it; their
-- files are then swept as orphans.
CREATE TRIGGER desktop_recording_parts_go AFTER DELETE ON session_recordings
BEGIN
    DELETE FROM desktop_recording_parts WHERE tenant_id = OLD.tenant_id AND recording_id = OLD.id;
END;
