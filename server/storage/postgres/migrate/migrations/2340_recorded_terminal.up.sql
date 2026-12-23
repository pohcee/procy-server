-- Recorded terminal approvals (server/accessrequests, stream H). A request has a kind: 'device' (release 1) or
-- 'recorded_terminal'. Nodes of release 1 (0.35.0) read service_host and service_port as the scope of every request,
-- so a request of another kind keeps service_host '' and service_port -1 there (a service that covers nothing, pending
-- or approved, also after such a node approves it) and its own scope in kind_service_host and kind_service_port.
-- No new table, function or grant: the tables keep their row-level security and grants.
ALTER TABLE access_requests DROP CONSTRAINT access_requests_service_port_check;
ALTER TABLE access_requests
    ADD COLUMN kind              text    NOT NULL DEFAULT 'device' CHECK (kind <> ''),
    ADD COLUMN kind_service_host text    NOT NULL DEFAULT '',
    ADD COLUMN kind_service_port integer NOT NULL DEFAULT 0 CHECK (kind_service_port BETWEEN 0 AND 65535),
    ADD CONSTRAINT access_requests_kind_scope CHECK (
        kind = 'device' AND service_port BETWEEN 0 AND 65535 AND kind_service_host = '' AND kind_service_port = 0
        OR kind <> 'device' AND service_host = '' AND service_port = -1);

-- the client group's approvals are of recorded terminals only
ALTER TABLE access_request_policies ADD COLUMN recorded_terminal_only boolean NOT NULL DEFAULT false;

-- the approval of a recorded terminal that a recording was made under; '' for none
ALTER TABLE session_recordings ADD COLUMN access_request_id text NOT NULL DEFAULT '';
CREATE INDEX session_recordings_access_request ON session_recordings (tenant_id, access_request_id)
    WHERE access_request_id <> '';
