package agentaccess

import (
	"context"
	"time"

	"github.com/jmoiron/sqlx"

	aa "github.com/pohcee/procy-server/server/agentaccess"
)

// AddRequest implements aa.Store.
func (s *Store) AddRequest(ctx context.Context, r *aa.AgentRequest) error {
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &r.CreatedAt, `INSERT INTO agent_requests (tenant_id, request_id, agent_id, purpose, client_id,
			scope, tool_id, call_id, summary, args, body, body_bytes, content_type, hidden, cleared, created_at)
			VALUES (current_setting('rport.tenant_id'), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, `+now+`)
			RETURNING created_at`, s.ms(), r.RequestID, r.AgentID, r.Purpose, r.ClientID, r.Scope, r.ToolID, r.CallID,
			r.Summary, r.ArgsText, r.Body, r.BodyBytes, r.ContentType, r.HiddenText, r.Cleared)
	})
	r.CreatedAt = r.CreatedAt.UTC()
	return err
}

// Request implements aa.Store.
func (s *Store) Request(ctx context.Context, requestID string) (*aa.AgentRequest, error) {
	var r aa.AgentRequest
	if err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &r, `SELECT `+aa.RequestColumns+` FROM agent_requests WHERE request_id = $1`, requestID)
	}); err != nil {
		return nil, err
	}
	r.CreatedAt = r.CreatedAt.UTC()
	return &r, nil
}

// Requests implements aa.Store.
func (s *Store) Requests(ctx context.Context, f aa.RequestFilter) ([]aa.AgentRequest, error) {
	out := []aa.AgentRequest{}
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &out, `SELECT `+aa.RequestColumns+` FROM agent_requests WHERE ($2 = '' OR agent_id = $2)
			AND ($3 = '' OR tool_id = $3) AND ($4 = '' OR client_id = $4) AND ($5 = '' OR purpose = $5)
			AND (NOT $7 OR NOT cleared)
			AND created_at > `+now+` - $6::bigint * interval '1 millisecond' ORDER BY created_at DESC, request_id LIMIT 100`,
			s.ms(), f.AgentID, f.ToolID, f.ClientID, f.Purpose, aa.RequestsLookBack.Milliseconds(), f.Holding)
	})
	for i := range out {
		out[i].CreatedAt = out[i].CreatedAt.UTC()
	}
	return out, err
}

// ClearRequestDetails implements aa.Store.
func (s *Store) ClearRequestDetails(ctx context.Context, requestID string) error {
	return s.in(ctx, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE agent_requests SET args = '', body = '', cleared = true WHERE request_id = $1`, requestID)
		return err
	})
}

// CountRequest implements aa.Store.
func (s *Store) CountRequest(ctx context.Context, agentID string) (int, error) {
	var n int
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &n, `INSERT INTO agent_request_counts (tenant_id, agent_id, minute, n)
			VALUES (current_setting('rport.tenant_id'), $2, date_trunc('minute', `+now+`), 1)
			ON CONFLICT (tenant_id, agent_id, minute) DO UPDATE SET n = agent_request_counts.n + 1 RETURNING n`, s.ms(), agentID)
	})
	return n, err
}

// sweepRequests clears the details of calls that don't wait, and deletes old requests, calls and counts (in SweepCalls).
func (s *Store) sweepRequests(ctx context.Context, tx *sqlx.Tx) error {
	ms := func(d time.Duration) int64 { return d.Milliseconds() }
	for _, q := range []struct {
		sql string
		arg int64
	}{
		{`UPDATE agent_requests SET args = '', body = '', cleared = true WHERE NOT cleared AND purpose = 'call' AND (created_at <= ` + now + ` - $2::bigint * interval '1 millisecond'
			OR call_id NOT IN (SELECT id FROM agent_calls WHERE state = 'waiting'))`, ms(aa.WaitingFor)},
		{`DELETE FROM agent_requests WHERE created_at <= ` + now + ` - $2::bigint * interval '1 millisecond'`, ms(aa.CallsKeptFor)},
		{`DELETE FROM agent_calls WHERE created_at <= ` + now + ` - $2::bigint * interval '1 millisecond'
			AND state NOT IN ('waiting', 'running')`, ms(aa.CallsKeptFor)},
		{`DELETE FROM agent_request_counts WHERE minute < ` + now + ` - $2::bigint * interval '1 millisecond'`, ms(2 * time.Minute)},
	} {
		if _, err := tx.ExecContext(ctx, q.sql, s.ms(), q.arg); err != nil {
			return err
		}
	}
	return nil
}
