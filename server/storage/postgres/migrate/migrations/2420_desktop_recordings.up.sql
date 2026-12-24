-- Recordings of remote desktops (release 3), beside the terminal recordings of 2230 (recordings.db 003 on a standalone
-- server). A desktop recording is a row of session_recordings with kind 'desktop'; its pictures are blobs outside the
-- database (server/recordings/blobstore), and desktop_recording_parts lists them. No new function, grant or SECURITY
-- DEFINER: the new table has row-level security like the others, and only api processes use it.
--
-- A node of 0.37 beside this release, and going back to 0.37: desktop rows keep chunks, stored_bytes and seal at their
-- defaults (0, 0, NULL), so 0.37 lists them as recordings without output, replays nothing, reads them as unsealed, and
-- counts nothing of them in the terminals' usage (its hourly reconcile sums stored_bytes). Its retention deletes their
-- rows; the blobs are left for this release's sweeper, which deletes blobs without a row after a day. Its settings
-- writes name their columns and leave desktop_mode alone.

-- off, on or required, apart from terminals; same retention
ALTER TABLE recording_settings
    ADD COLUMN desktop_mode text NOT NULL DEFAULT 'off' CHECK (desktop_mode IN ('off', 'on', 'required'));

-- what desktop recordings store, apart from terminals
ALTER TABLE recording_usage ADD COLUMN desktop_bytes bigint NOT NULL DEFAULT 0;

ALTER TABLE session_recordings
    -- blobs counted, numbers 0 to blobs-1, each with its row in desktop_recording_parts
    ADD COLUMN blobs          integer     NOT NULL DEFAULT 0 CHECK (blobs >= 0),
    -- sealed blobs plus 256 bytes each: the limits of desktops count these
    ADD COLUMN desktop_bytes  bigint      NOT NULL DEFAULT 0,
    -- the least time between two pictures at the start, in milliseconds
    ADD COLUMN picture_every_ms integer   NOT NULL DEFAULT 0,
    -- set when a deletion started: the blobs go, then the row; such a row is not listed
    ADD COLUMN deleting_at    timestamptz NULL,
    -- how many blobs the sweeper found missing last
    ADD COLUMN missing_blobs  integer     NOT NULL DEFAULT 0,
    -- the seal of an ended desktop recording (seal stays NULL, so that 0.37 reads it as unsealed)
    ADD COLUMN desktop_seal   bytea       NULL;

CREATE TABLE desktop_recording_parts (
    tenant_id    text    NOT NULL,
    recording_id text    NOT NULL,
    seq          integer NOT NULL CHECK (seq >= 0),
    at_ms        bigint  NOT NULL,
    end_ms       bigint  NOT NULL,
    -- the part starts with a whole picture: replay can start there
    screen       boolean NOT NULL,
    -- the size of the screen at the part's start, 0 before the first whole picture
    width        integer NOT NULL,
    height       integer NOT NULL,
    plain_bytes  integer NOT NULL,
    stored_bytes integer NOT NULL,
    -- the authentication tag of the sealed blob, for the recording's seal
    tag          bytea   NOT NULL,
    PRIMARY KEY (tenant_id, recording_id, seq),
    FOREIGN KEY (tenant_id, recording_id) REFERENCES session_recordings (tenant_id, id) ON DELETE CASCADE
);
SELECT rport_enable_rls('desktop_recording_parts');

-- The ID of the store of desktop recordings that each node sees (blobstore.ID), so that a node whose store isn't the
-- others' stops recording. Not tenant-scoped, like nodes; written by api processes once a minute. A node that writes
-- nothing (0.37, no store, or its store failed its check) counts for nothing; 0.37 ignores the table.
CREATE TABLE desktop_stores (
    node_id  text PRIMARY KEY CHECK (node_id ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$'),
    store_id text        NOT NULL CHECK (store_id ~ '^[0-9a-f]{32}$'),
    seen_at  timestamptz NOT NULL DEFAULT now()
);
