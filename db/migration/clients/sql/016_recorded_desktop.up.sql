-- Approvals of recorded desktops (server/accessrequests, release 3; Postgres keeps the same in migration 2460). Request
-- kinds 'recorded_desktop' and 'recorded_session' (a terminal or a desktop) are stored as 'recorded_terminal' is
-- (013). A client group allows recorded terminals, recorded desktops or both: recorded_terminal_only stays the flag
-- that 0.36 reads, and recorded_kind says which ('' with the flag: terminals).
ALTER TABLE access_request_policies ADD COLUMN recorded_kind TEXT NOT NULL DEFAULT ''
    CHECK (recorded_kind IN ('', 'recorded_terminal', 'recorded_desktop', 'recorded_session'));
