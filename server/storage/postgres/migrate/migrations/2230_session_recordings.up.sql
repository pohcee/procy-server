-- Recordings of terminal sessions in the browser (recordings.db 001 on a standalone server). Only api processes use
-- them: the device role gets no function that reads or writes them. Chunks are compressed and encrypted with their
-- recording's key (data_key), which is itself encrypted with the organization's vault key, so deleting a recording's
-- row leaves nothing readable. A recording outlives its device and its user; it goes with its organization, by
-- retention, or when an administrator deletes it.

-- One row per organization that chose; none: off.
CREATE TABLE recording_settings (
    tenant_id      text        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    mode           text        NOT NULL CHECK (mode IN ('off', 'on', 'required')),
    retention_days integer     NOT NULL CHECK (retention_days > 0),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    updated_by     text        NOT NULL DEFAULT '' CHECK (length(updated_by) <= 255),
    -- after a shortening: recordings are kept as long as before (previous_retention_days) for 7 days from then
    previous_retention_days integer     NOT NULL DEFAULT 0,
    retention_changed_at    timestamptz NULL,
    -- terminals that aren't recorded and started before then are ended, on every node
    end_unrecorded_before   timestamptz NULL
);
SELECT rport_enable_rls('recording_settings');

-- What the recordings of an organization store, counted as each chunk is added and each recording deleted: one row
-- per organization instead of a sum over its recordings.
CREATE TABLE recording_usage (
    tenant_id    text   PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    stored_bytes bigint NOT NULL DEFAULT 0
);
SELECT rport_enable_rls('recording_usage');

CREATE TABLE session_recordings (
    tenant_id    text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id           text        NOT NULL,
    session_id   text        NOT NULL DEFAULT '',
    client_id    text        NOT NULL,
    client_name  text        NOT NULL DEFAULT '',
    username     text        NOT NULL,
    login        text        NOT NULL DEFAULT '',
    kind         text        NOT NULL,
    host         text        NOT NULL DEFAULT '',
    port         integer     NOT NULL DEFAULT 0,
    cols         integer     NOT NULL DEFAULT 0,
    rows         integer     NOT NULL DEFAULT 0,
    started_at   timestamptz NOT NULL,
    ended_at     timestamptz NULL,
    seen_at      timestamptz NOT NULL,
    state        text        NOT NULL CHECK (state IN ('recording', 'complete', 'truncated', 'failed', 'interrupted')),
    end_reason   text        NOT NULL DEFAULT '',
    required     boolean     NOT NULL DEFAULT false,
    output_bytes bigint      NOT NULL DEFAULT 0,
    stored_bytes bigint      NOT NULL DEFAULT 0,
    chunks       integer     NOT NULL DEFAULT 0,
    duration_ms  bigint      NOT NULL DEFAULT 0,
    data_key     text        NOT NULL CHECK (data_key <> ''),
    seal         bytea       NULL, -- of a finished recording: what it was, sealed with data_key
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX session_recordings_started ON session_recordings (tenant_id, started_at DESC);
CREATE INDEX session_recordings_live ON session_recordings (tenant_id, seen_at) WHERE state = 'recording';
SELECT rport_enable_rls('session_recordings');

CREATE TABLE session_recording_chunks (
    tenant_id    text    NOT NULL,
    recording_id text    NOT NULL,
    seq          integer NOT NULL CHECK (seq >= 0),
    at_ms        bigint  NOT NULL,
    output_bytes integer NOT NULL,
    data         bytea   NOT NULL,
    PRIMARY KEY (tenant_id, recording_id, seq),
    FOREIGN KEY (tenant_id, recording_id) REFERENCES session_recordings (tenant_id, id) ON DELETE CASCADE
);
-- compressed and encrypted already: stored out of line without another attempt to compress
ALTER TABLE session_recording_chunks ALTER COLUMN data SET STORAGE EXTERNAL;
SELECT rport_enable_rls('session_recording_chunks');
