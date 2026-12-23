-- How long a request asked for, kept when an approver gives less (minutes then holds the approved length). 0: not
-- known (a request approved before this column).
ALTER TABLE access_requests ADD COLUMN asked_minutes INTEGER NOT NULL DEFAULT 0;
UPDATE access_requests SET asked_minutes = minutes WHERE state <> 'approved';
