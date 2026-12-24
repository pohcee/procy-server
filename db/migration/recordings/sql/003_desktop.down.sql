-- Going back to 0.36, which records no desktops: their rows go, and their files are left (see the docs).
DROP TRIGGER IF EXISTS desktop_recording_parts_go;
DROP TABLE IF EXISTS desktop_recording_parts;
DELETE FROM session_recordings WHERE kind = 'desktop';
ALTER TABLE session_recordings DROP COLUMN desktop_seal;
ALTER TABLE session_recordings DROP COLUMN missing_blobs;
ALTER TABLE session_recordings DROP COLUMN deleting_at;
ALTER TABLE session_recordings DROP COLUMN picture_every_ms;
ALTER TABLE session_recordings DROP COLUMN desktop_bytes;
ALTER TABLE session_recordings DROP COLUMN blobs;
ALTER TABLE recording_usage DROP COLUMN desktop_bytes;
ALTER TABLE recording_settings DROP COLUMN desktop_mode;
