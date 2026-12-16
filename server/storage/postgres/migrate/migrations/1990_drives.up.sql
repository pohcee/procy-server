-- Drives: folders of devices that are open on the computers of users (server/drivelist), and credentials for Windows shares.
-- Only api processes use them.

ALTER TABLE client_credentials DROP CONSTRAINT client_credentials_type_check;
ALTER TABLE client_credentials ADD CONSTRAINT client_credentials_type_check CHECK (type IN ('ssh', 'rdp', 'smb'));

-- A drive runs in one api process, which renews seen_at and looks at end_requested every few seconds. Rows of a process
-- that died are ignored after a while, and deleted later. info is a JSON document written and read as text.
CREATE TABLE client_drives (
    tenant_id     text        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id            text        NOT NULL,
    info          text        NOT NULL,
    seen_at       timestamptz NOT NULL,
    end_requested boolean     NOT NULL DEFAULT false,
    PRIMARY KEY (tenant_id, id)
);
SELECT rport_enable_rls('client_drives');
