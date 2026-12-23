-- Recordings of terminal sessions in the browser (standalone; Postgres keeps the same in migration 2230). Times are
-- Unix milliseconds (UTC). Chunks are compressed and encrypted with their recording's key (data_key), which is itself
-- encrypted with the vault key: deleting the recording's row leaves nothing readable.
CREATE TABLE recording_settings (
    tenant_id      TEXT    NOT NULL PRIMARY KEY,
    mode           TEXT    NOT NULL CHECK (mode IN ('off', 'on', 'required')),
    retention_days INTEGER NOT NULL CHECK (retention_days > 0),
    updated_at     INTEGER NOT NULL,
    updated_by     TEXT    NOT NULL DEFAULT '',
    -- after a shortening: recordings are kept as long as before (previous_retention_days) for 7 days from then
    previous_retention_days INTEGER NOT NULL DEFAULT 0,
    retention_changed_at    INTEGER NOT NULL DEFAULT 0,
    -- terminals that aren't recorded and started before then are ended, on every server
    end_unrecorded_before   INTEGER NOT NULL DEFAULT 0
);

-- What the recordings of an organization store, counted as each chunk is added and each recording deleted.
CREATE TABLE recording_usage (
    tenant_id    TEXT    NOT NULL PRIMARY KEY,
    stored_bytes INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE session_recordings (
    tenant_id    TEXT    NOT NULL,
    id           TEXT    NOT NULL,
    session_id   TEXT    NOT NULL DEFAULT '',
    client_id    TEXT    NOT NULL,
    client_name  TEXT    NOT NULL DEFAULT '',
    username     TEXT    NOT NULL,
    login        TEXT    NOT NULL DEFAULT '',
    kind         TEXT    NOT NULL,
    host         TEXT    NOT NULL DEFAULT '',
    port         INTEGER NOT NULL DEFAULT 0,
    cols         INTEGER NOT NULL DEFAULT 0,
    rows         INTEGER NOT NULL DEFAULT 0,
    started_at   INTEGER NOT NULL,
    ended_at     INTEGER NULL,
    seen_at      INTEGER NOT NULL,
    state        TEXT    NOT NULL CHECK (state IN ('recording', 'complete', 'truncated', 'failed', 'interrupted')),
    end_reason   TEXT    NOT NULL DEFAULT '',
    required     INTEGER NOT NULL DEFAULT 0,
    output_bytes INTEGER NOT NULL DEFAULT 0,
    stored_bytes INTEGER NOT NULL DEFAULT 0,
    chunks       INTEGER NOT NULL DEFAULT 0,
    duration_ms  INTEGER NOT NULL DEFAULT 0,
    data_key     TEXT    NOT NULL CHECK (data_key <> ''),
    seal         BLOB    NULL, -- of a finished recording: what it was, sealed with data_key
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX session_recordings_started ON session_recordings (tenant_id, started_at DESC);
CREATE INDEX session_recordings_state ON session_recordings (tenant_id, state, seen_at);

CREATE TABLE session_recording_chunks (
    tenant_id    TEXT    NOT NULL,
    recording_id TEXT    NOT NULL,
    seq          INTEGER NOT NULL,
    at_ms        INTEGER NOT NULL,
    output_bytes INTEGER NOT NULL,
    data         BLOB    NOT NULL,
    PRIMARY KEY (tenant_id, recording_id, seq)
);
