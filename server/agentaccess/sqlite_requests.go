package agentaccess

import (
	"context"
	"time"
)

// AddRequest implements Store.
func (s *SQLiteStore) AddRequest(ctx context.Context, r *AgentRequest) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	r.CreatedAt = s.clock()
	_, err = s.db.ExecContext(ctx, `INSERT INTO agent_requests (tenant_id, request_id, agent_id, purpose, client_id, scope,
		tool_id, call_id, summary, args, body, body_bytes, content_type, hidden, cleared, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tid, r.RequestID, r.AgentID, r.Purpose, r.ClientID, r.Scope, r.ToolID, r.CallID, r.Summary, r.ArgsText, r.Body, r.BodyBytes,
		r.ContentType, r.HiddenText, r.Cleared, r.CreatedAt)
	return wrapErr(err)
}

// Request implements Store.
func (s *SQLiteStore) Request(ctx context.Context, requestID string) (*AgentRequest, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var r AgentRequest
	if err := s.db.GetContext(ctx, &r, `SELECT `+RequestColumns+` FROM agent_requests WHERE tenant_id = ? AND request_id = ?`,
		tid, requestID); err != nil {
		return nil, wrapErr(err)
	}
	r.CreatedAt = r.CreatedAt.UTC()
	return &r, nil
}

// Requests implements Store.
func (s *SQLiteStore) Requests(ctx context.Context, f RequestFilter) ([]AgentRequest, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	out := []AgentRequest{}
	err = s.db.SelectContext(ctx, &out, `SELECT `+RequestColumns+` FROM agent_requests WHERE tenant_id = ?
		AND (? = '' OR agent_id = ?) AND (? = '' OR tool_id = ?) AND (? = '' OR client_id = ?) AND (? = '' OR purpose = ?)
		AND (? = 0 OR cleared = 0) AND created_at > ? ORDER BY created_at DESC, request_id LIMIT 100`,
		tid, f.AgentID, f.AgentID, f.ToolID, f.ToolID, f.ClientID, f.ClientID, f.Purpose, f.Purpose, f.Holding, s.clock().Add(-RequestsLookBack))
	for i := range out {
		out[i].CreatedAt = out[i].CreatedAt.UTC()
	}
	return out, wrapErr(err)
}

// ClearRequestDetails implements Store.
func (s *SQLiteStore) ClearRequestDetails(ctx context.Context, requestID string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE agent_requests SET args = '', body = '', cleared = 1 WHERE tenant_id = ? AND request_id = ?`,
		tid, requestID)
	return wrapErr(err)
}

// CountRequest implements Store.
func (s *SQLiteStore) CountRequest(ctx context.Context, agentID string) (int, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return 0, err
	}
	var n int
	err = s.db.GetContext(ctx, &n, `INSERT INTO agent_request_counts (tenant_id, agent_id, minute, n) VALUES (?, ?, ?, 1)
		ON CONFLICT (tenant_id, agent_id, minute) DO UPDATE SET n = n + 1 RETURNING n`,
		tid, agentID, s.clock().Truncate(time.Minute))
	return n, wrapErr(err)
}

// sweepRequests clears the details of calls that don't wait, and deletes old requests, calls and counts (in SweepCalls).
func (s *SQLiteStore) sweepRequests(ctx context.Context, tid string) error {
	now := s.clock()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE agent_requests SET args = '', body = '', cleared = 1 WHERE tenant_id = ? AND cleared = 0 AND purpose = 'call' AND (created_at <= ? OR call_id NOT IN
			(SELECT id FROM agent_calls WHERE tenant_id = ? AND state = 'waiting'))`, []any{tid, now.Add(-WaitingFor), tid}},
		{`DELETE FROM agent_requests WHERE tenant_id = ? AND created_at <= ?`, []any{tid, now.Add(-CallsKeptFor)}},
		{`DELETE FROM agent_calls WHERE tenant_id = ? AND created_at <= ? AND state NOT IN ('waiting', 'running')`, []any{tid, now.Add(-CallsKeptFor)}},
		{`DELETE FROM agent_request_counts WHERE tenant_id = ? AND minute < ?`, []any{tid, now.Add(-2 * time.Minute)}},
	} {
		if _, err := s.db.ExecContext(ctx, q.sql, q.args...); err != nil {
			return wrapErr(err)
		}
	}
	return nil
}
