-- Approvals of recorded desktops (release 3, server/accessrequests). Request kinds need nothing new: kind takes
-- 'recorded_desktop' and 'recorded_session' (a terminal or a desktop) as it took 'recorded_terminal', with the scope in
-- the kind columns and the marker in the service columns (2340), so that 0.35 reads them as a service that covers
-- nothing. 0.36 and 0.37 don't know them, and their one rule (accessrequests.Allows) lets nothing through for them.
--
-- A client group's policy allows recorded terminals, recorded desktops or both: recorded_terminal_only stays the flag
-- that a group requires recorded sessions (0.37 reads it, as recorded terminals only), and recorded_kind says which
-- ('' with the flag: terminals, as 0.37 sets it). Only this release writes recorded_kind; a 0.37 node beside it, or
-- after going back, writes the flag alone. The trigger keeps the two together whoever writes: a group whose flag is
-- turned off has no kind left, so that turning it on again from 0.37 means recorded terminals, as it says there.
--
-- recording_settings.end_unrecorded_desktops_before is end_unrecorded_before (2230) for desktops: an administrator
-- ended the open desktops that aren't recorded, in an organization that requires them to be.
--
-- No new table, grant or SECURITY DEFINER function: the tables keep their row-level security and grants, and the
-- trigger function runs as whoever writes.
ALTER TABLE access_request_policies ADD COLUMN recorded_kind text NOT NULL DEFAULT ''
    CHECK (recorded_kind IN ('', 'recorded_terminal', 'recorded_desktop', 'recorded_session'));

CREATE FUNCTION rport_access_policy_kind() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT NEW.recorded_terminal_only THEN
        NEW.recorded_kind := '';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER recorded_kind BEFORE INSERT OR UPDATE ON access_request_policies
    FOR EACH ROW EXECUTE FUNCTION rport_access_policy_kind();

ALTER TABLE recording_settings ADD COLUMN end_unrecorded_desktops_before timestamptz NULL;
