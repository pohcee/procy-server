-- Back to 0.36, which knows no recorded desktops: requests of the new kinds would let nothing through there, and are
-- ended (running) or canceled (pending), so that nobody holds one that a later release would honor again. A group
-- that allowed recorded desktops (or both) stays one that requires recorded sessions: 0.36 reads it as recorded
-- terminals only, the narrowest it knows, and approvers decide again what to allow.
UPDATE access_requests SET ended_at = strftime('%Y-%m-%d %H:%M:%f', 'now'), ended_by = 'rportd migrate', end_reason = 'revoked'
WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'approved' AND ended_at IS NULL
    AND datetime(ends_at) > datetime('now');
UPDATE access_requests SET state = 'cancelled', ended_at = strftime('%Y-%m-%d %H:%M:%f', 'now'), ended_by = 'rportd migrate'
WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'pending';
ALTER TABLE access_request_policies DROP COLUMN recorded_kind;
