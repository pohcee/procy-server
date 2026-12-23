-- The approval of a recorded terminal (an access request's ID) that a recording was made under; '' for none.
ALTER TABLE session_recordings ADD COLUMN access_request_id TEXT NOT NULL DEFAULT '';
CREATE INDEX session_recordings_access_request ON session_recordings (tenant_id, access_request_id)
    WHERE access_request_id <> '';
