-- Release 1 has no AI agents: their running approvals end and their pending requests are canceled, so that a login of
-- the same name made there can't use them.
UPDATE access_requests SET ended_at = strftime('%Y-%m-%d %H:%M:%f', 'now'), ended_by = 'rportd migrate', end_reason = 'revoked'
WHERE state = 'approved' AND ended_at IS NULL AND datetime(ends_at) > datetime('now') AND (requested_by GLOB 'agent:*/*'
    OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = access_requests.tenant_id AND a.request_id = access_requests.id));
UPDATE access_requests SET state = 'cancelled'
WHERE state = 'pending' AND (requested_by GLOB 'agent:*/*'
    OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = access_requests.tenant_id AND a.request_id = access_requests.id));
DROP TABLE IF EXISTS agent_request_counts;
DROP TABLE IF EXISTS agent_requests;
DROP TABLE IF EXISTS agent_calls;
DROP TABLE IF EXISTS agent_tools;
DROP TABLE IF EXISTS agent_tokens;
DROP TABLE IF EXISTS agents;
DROP TABLE IF EXISTS agent_settings;
