-- Back to 0.36, which knows no recorded desktops: requests of the new kinds would let nothing through there, and are
-- ended (running) or canceled (pending), so that nobody holds one that a later release would honor again. A group
-- that allowed recorded desktops (or both) stays one that requires recorded sessions: 0.36 reads it as recorded
-- terminals only, the narrowest it knows, and approvers decide again what to allow. So that no running approval allows
-- a terminal where it allowed a desktop only, the running approvals of the device and of a recorded terminal end in an
-- organization with such a group (which devices a group holds isn't in the database).
UPDATE access_requests SET ended_at = strftime('%Y-%m-%d %H:%M:%f', 'now'), ended_by = 'rportd migrate', end_reason = 'revoked'
WHERE kind IN ('device', 'recorded_terminal') AND state = 'approved' AND ended_at IS NULL
    AND datetime(ends_at) > datetime('now')
    AND tenant_id IN (SELECT tenant_id FROM access_request_policies WHERE recorded_terminal_only
        AND recorded_kind = 'recorded_desktop');
UPDATE access_requests SET ended_at = strftime('%Y-%m-%d %H:%M:%f', 'now'), ended_by = 'rportd migrate', end_reason = 'revoked'
WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'approved' AND ended_at IS NULL
    AND datetime(ends_at) > datetime('now');
UPDATE access_requests SET state = 'cancelled', ended_at = strftime('%Y-%m-%d %H:%M:%f', 'now'), ended_by = 'rportd migrate'
WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'pending';
ALTER TABLE access_request_policies DROP COLUMN recorded_kind;
