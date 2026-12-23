// Package agentaccess is the Postgres storage of agent access (tables agent_settings, agents, agent_tokens,
// agent_tools and agent_calls, migration 2300), on the application role under row-level security. Every time is set
// and compared with now() of the database, the clock all nodes share; the agent's row is locked (FOR UPDATE) while
// its limits are checked, so that nodes keep them together.
package agentaccess

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	aa "github.com/pohcee/procy-server/server/agentaccess"
	"github.com/pohcee/procy-server/server/storage/postgres"
)

// Store keeps agent access through db, the application connection.
type Store struct {
	db *sqlx.DB
	// shift is added to now() (tests move the clock forward with it)
	shift time.Duration
}

var _ aa.Store = (*Store)(nil)

// New stores through db.
func New(db *sqlx.DB) *Store { return &Store{db: db} }

// now is the SQL of the store's clock, with $1 the shift in milliseconds.
const now = `(now() + $1::bigint * interval '1 millisecond')`

func (s *Store) ms() int64 { return s.shift.Milliseconds() }

func wrap(err error) error {
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sql.ErrNoRows):
		return aa.ErrNotFound
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		return aa.ErrExists
	case errors.Is(err, aa.ErrNotFound), errors.Is(err, aa.ErrLimit), errors.Is(err, aa.ErrConflict):
		return err
	}
	return fmt.Errorf("agent access: %w", err)
}

func (s *Store) in(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
	return wrap(postgres.InTenant(ctx, s.db, fn))
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return aa.ErrNotFound
	}
	return nil
}

// Settings implements aa.Store.
func (s *Store) Settings(ctx context.Context) (aa.Settings, error) {
	var out aa.Settings
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		err := tx.GetContext(ctx, &out, `SELECT enabled, updated_at, updated_by FROM agent_settings`)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	})
	if out.UpdatedAt != nil {
		u := out.UpdatedAt.UTC()
		out.UpdatedAt = &u
	}
	return out, err
}

// SetSettings implements aa.Store.
func (s *Store) SetSettings(ctx context.Context, enabled bool, by string) (aa.Settings, error) {
	var at time.Time
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &at, `INSERT INTO agent_settings (tenant_id, enabled, updated_at, updated_by)
			VALUES (current_setting('rport.tenant_id'), $2, `+now+`, $3)
			ON CONFLICT (tenant_id) DO UPDATE SET enabled = excluded.enabled, updated_at = excluded.updated_at,
			updated_by = excluded.updated_by RETURNING updated_at`, s.ms(), enabled, by)
	})
	if err != nil {
		return aa.Settings{}, err
	}
	at = at.UTC()
	return aa.Settings{Enabled: enabled, UpdatedAt: &at, UpdatedBy: by}, nil
}

const agentColumns = `id, name, description, enabled, rate_per_minute, max_concurrent, created_at, created_by, updated_at, updated_by`

func utcAgent(a *aa.Agent) { a.CreatedAt, a.UpdatedAt = a.CreatedAt.UTC(), a.UpdatedAt.UTC() }

// Agents implements aa.Store.
func (s *Store) Agents(ctx context.Context) ([]aa.Agent, error) {
	out := []aa.Agent{}
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &out, `SELECT `+agentColumns+` FROM agents ORDER BY name`)
	})
	for i := range out {
		utcAgent(&out[i])
	}
	return out, err
}

// Agent implements aa.Store.
func (s *Store) Agent(ctx context.Context, id string) (*aa.Agent, error) {
	var a aa.Agent
	if err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &a, `SELECT `+agentColumns+` FROM agents WHERE id = $1`, id)
	}); err != nil {
		return nil, err
	}
	utcAgent(&a)
	return &a, nil
}

// CreateAgent implements aa.Store.
func (s *Store) CreateAgent(ctx context.Context, a *aa.Agent) error {
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &a.CreatedAt, `INSERT INTO agents (tenant_id, `+agentColumns+`)
			VALUES (current_setting('rport.tenant_id'), $2, $3, $4, $5, $6, $7, `+now+`, $8, `+now+`, $8) RETURNING created_at`,
			s.ms(), a.ID, a.Name, a.Description, a.Enabled, a.RatePerMinute, a.MaxConcurrent, a.CreatedBy)
	})
	if err != nil {
		return err
	}
	a.CreatedAt = a.CreatedAt.UTC()
	a.UpdatedAt, a.UpdatedBy = a.CreatedAt, a.CreatedBy
	return nil
}

// UpdateAgent implements aa.Store.
func (s *Store) UpdateAgent(ctx context.Context, a *aa.Agent) error {
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &a.UpdatedAt, `UPDATE agents SET description = $2, enabled = $3, rate_per_minute = $4,
			max_concurrent = $5, updated_at = `+now+`, updated_by = $6 WHERE id = $7 RETURNING updated_at`,
			s.ms(), a.Description, a.Enabled, a.RatePerMinute, a.MaxConcurrent, a.UpdatedBy, a.ID)
	})
	a.UpdatedAt = a.UpdatedAt.UTC()
	return err
}

// DeleteAgent implements aa.Store.
func (s *Store) DeleteAgent(ctx context.Context, id string) error {
	return s.in(ctx, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM agent_tokens WHERE agent_id = $1`, id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM agents WHERE id = $1`, id)
		return affected(res, err)
	})
}

//nolint:gosec // G101: column names
const tokenColumns = `id, agent_id, name, hash, created_at, created_by, expires_at, last_used_at`

func utcToken(t *aa.Token) {
	t.CreatedAt = t.CreatedAt.UTC()
	t.ExpiresAt, t.LastUsedAt = utcPtr(t.ExpiresAt), utcPtr(t.LastUsedAt)
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// Tokens implements aa.Store.
func (s *Store) Tokens(ctx context.Context, agentID string) ([]aa.Token, error) {
	out := []aa.Token{}
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &out, `SELECT `+tokenColumns+` FROM agent_tokens WHERE agent_id = $1 ORDER BY created_at, id`, agentID)
	})
	for i := range out {
		utcToken(&out[i])
	}
	return out, err
}

// Token implements aa.Store.
func (s *Store) Token(ctx context.Context, id string) (*aa.Token, error) {
	var t aa.Token
	if err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &t, `SELECT `+tokenColumns+` FROM agent_tokens WHERE id = $1`, id)
	}); err != nil {
		return nil, err
	}
	utcToken(&t)
	return &t, nil
}

// CreateToken implements aa.Store.
func (s *Store) CreateToken(ctx context.Context, t *aa.Token) error {
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &t.CreatedAt, `INSERT INTO agent_tokens (tenant_id, id, agent_id, name, hash, created_at,
			created_by, expires_at) SELECT current_setting('rport.tenant_id'), $2, $3, $4, $5, `+now+`, $6, $7
			WHERE EXISTS (SELECT 1 FROM agents WHERE id = $3) RETURNING created_at`,
			s.ms(), t.ID, t.AgentID, t.Name, t.Hash, t.CreatedBy, utcPtr(t.ExpiresAt))
	})
	t.CreatedAt = t.CreatedAt.UTC()
	return err
}

// DeleteToken implements aa.Store.
func (s *Store) DeleteToken(ctx context.Context, agentID, id string) error {
	return s.in(ctx, func(tx *sqlx.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM agent_tokens WHERE agent_id = $1 AND id = $2`, agentID, id)
		return affected(res, err)
	})
}

// TouchToken implements aa.Store.
func (s *Store) TouchToken(ctx context.Context, id string) error {
	return s.in(ctx, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE agent_tokens SET last_used_at = `+now+` WHERE id = $2
			AND (last_used_at IS NULL OR last_used_at < `+now+` - interval '1 minute')`, s.ms(), id)
		return err
	})
}

// Tools implements aa.Store.
func (s *Store) Tools(ctx context.Context) ([]aa.Tool, error) {
	rows := []aa.ToolRow{}
	if err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &rows, `SELECT `+toolSelect+` FROM agent_tools ORDER BY name`)
	}); err != nil {
		return nil, err
	}
	return aa.ToolsOf(rows)
}

// toolSelect reads the columns of aa.ToolRow (spec as text).
const toolSelect = `id, name, title, description, kind, approval, enabled, version, spec::text AS spec, created_at, created_by, updated_at, updated_by`

// Tool implements aa.Store.
func (s *Store) Tool(ctx context.Context, id string) (*aa.Tool, error) {
	var r aa.ToolRow
	if err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &r, `SELECT `+toolSelect+` FROM agent_tools WHERE id = $1`, id)
	}); err != nil {
		return nil, err
	}
	t, err := r.Tool()
	return &t, err
}

// CreateTool implements aa.Store.
func (s *Store) CreateTool(ctx context.Context, t *aa.Tool) error {
	spec, err := aa.SpecJSON(t)
	if err != nil {
		return err
	}
	err = s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &t.CreatedAt, `INSERT INTO agent_tools (tenant_id, id, name, title, description, kind, approval,
			enabled, version, spec, created_at, created_by, updated_at, updated_by)
			VALUES (current_setting('rport.tenant_id'), $2, $3, $4, $5, $6, $7, $8, 1, $9::jsonb, `+now+`, $10, `+now+`, $10)
			RETURNING created_at`, s.ms(), t.ID, t.Name, t.Title, t.Description, t.Kind, t.Approval, t.Enabled, spec, t.CreatedBy)
	})
	if err != nil {
		return err
	}
	t.Version, t.CreatedAt = 1, t.CreatedAt.UTC()
	t.UpdatedAt, t.UpdatedBy = t.CreatedAt, t.CreatedBy
	return nil
}

// UpdateTool implements aa.Store.
func (s *Store) UpdateTool(ctx context.Context, t *aa.Tool) error {
	spec, err := aa.SpecJSON(t)
	if err != nil {
		return err
	}
	var out struct {
		Version   int       `db:"version"`
		UpdatedAt time.Time `db:"updated_at"`
	}
	err = s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &out, `UPDATE agent_tools SET name = $2, title = $3, description = $4, kind = $5, approval = $6,
			enabled = $7, version = version + 1, spec = $8::jsonb, updated_at = `+now+`, updated_by = $9 WHERE id = $10
			RETURNING version, updated_at`, s.ms(), t.Name, t.Title, t.Description, t.Kind, t.Approval, t.Enabled, spec, t.UpdatedBy, t.ID)
	})
	if err != nil {
		return err
	}
	t.Version, t.UpdatedAt = out.Version, out.UpdatedAt.UTC()
	return nil
}

// DeleteTool implements aa.Store.
func (s *Store) DeleteTool(ctx context.Context, id string) error {
	return s.in(ctx, func(tx *sqlx.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM agent_tools WHERE id = $1`, id)
		return affected(res, err)
	})
}

// callSelect reads the columns of aa.CallRow (JSON as text).
const callSelect = `id, agent_id, tool_id, tool_version, client_id, fingerprint, state, request_id, params::text AS params,
	outcome::text AS outcome, result, created_at, started_at, finished_at`

// lockAgent locks the agent's row for a check of its limits, and fails with ErrNotFound for none.
func lockAgent(ctx context.Context, tx *sqlx.Tx, agentID string) error {
	var id string
	return tx.GetContext(ctx, &id, `SELECT id FROM agents WHERE id = $1 FOR UPDATE`, agentID)
}

func (s *Store) checkLimits(ctx context.Context, tx *sqlx.Tx, a aa.Agent, running, rate bool) error {
	if running {
		var n int
		if err := tx.GetContext(ctx, &n, `SELECT count(*) FROM agent_calls WHERE agent_id = $2 AND state = 'running'
			AND heartbeat_at > `+now+` - $3::bigint * interval '1 millisecond'`, s.ms(), a.ID, aa.RunningStale.Milliseconds()); err != nil {
			return err
		}
		if n >= a.MaxConcurrent {
			return aa.ErrLimit
		}
	}
	if rate {
		var n int
		if err := tx.GetContext(ctx, &n, `SELECT count(*) FROM agent_calls WHERE agent_id = $2 AND created_at > `+now+` - interval '1 minute'`,
			s.ms(), a.ID); err != nil {
			return err
		}
		if n >= a.RatePerMinute {
			return aa.ErrLimit
		}
	}
	return nil
}

// BeginCall implements aa.Store.
func (s *Store) BeginCall(ctx context.Context, c *aa.Call, a aa.Agent) error {
	running := c.State == aa.CallRunning
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		if err := lockAgent(ctx, tx, a.ID); err != nil {
			return err
		}
		if err := s.checkLimits(ctx, tx, a, running, true); err != nil {
			return err
		}
		return tx.GetContext(ctx, &c.CreatedAt, `INSERT INTO agent_calls (tenant_id, id, agent_id, tool_id, tool_version, client_id,
			fingerprint, state, request_id, params, outcome, created_at, started_at, heartbeat_at)
			VALUES (current_setting('rport.tenant_id'), $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb, $11::jsonb, `+now+`,
			CASE WHEN $12 THEN `+now+` END, CASE WHEN $12 THEN `+now+` END) RETURNING created_at`,
			s.ms(), c.ID, c.AgentID, c.ToolID, c.ToolVersion, c.ClientID, c.Fingerprint, c.State, c.RequestID,
			aa.JSONText(c.Params), aa.JSONText(c.Outcome), running)
	})
	if err != nil {
		return err
	}
	c.CreatedAt = c.CreatedAt.UTC()
	if running {
		at := c.CreatedAt
		c.StartedAt = &at
	}
	return nil
}

// WaitingCall implements aa.Store.
func (s *Store) WaitingCall(ctx context.Context, agentID, fingerprint string) (*aa.Call, error) {
	var r aa.CallRow
	if err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &r, `SELECT `+callSelect+` FROM agent_calls WHERE agent_id = $2 AND fingerprint = $3
			AND state = 'waiting' AND created_at > `+now+` - $4::bigint * interval '1 millisecond'
			ORDER BY created_at DESC LIMIT 1`, s.ms(), agentID, fingerprint, aa.WaitingFor.Milliseconds())
	}); err != nil {
		return nil, err
	}
	c := r.Call()
	return &c, nil
}

// SetCallRequest implements aa.Store.
func (s *Store) SetCallRequest(ctx context.Context, id, requestID string) error {
	return s.in(ctx, func(tx *sqlx.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE agent_calls SET request_id = $1 WHERE id = $2`, requestID, id)
		return affected(res, err)
	})
}

// StartWaiting implements aa.Store.
func (s *Store) StartWaiting(ctx context.Context, id string, a aa.Agent) (*aa.Call, error) {
	var r aa.CallRow
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		if err := lockAgent(ctx, tx, a.ID); err != nil {
			return err
		}
		if err := s.checkLimits(ctx, tx, a, true, false); err != nil {
			return err
		}
		err := tx.GetContext(ctx, &r, `UPDATE agent_calls SET state = 'running', started_at = `+now+`, heartbeat_at = `+now+`
			WHERE id = $2 AND agent_id = $3 AND state = 'waiting' RETURNING `+callSelect, s.ms(), id, a.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return aa.ErrConflict
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	c := r.Call()
	return &c, nil
}

// FinishCall implements aa.Store.
func (s *Store) FinishCall(ctx context.Context, id, state string, o aa.Outcome, result string) error {
	return s.in(ctx, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE agent_calls SET state = $2, outcome = $3::jsonb, result = $4, finished_at = `+now+`
			WHERE id = $5`, s.ms(), state, aa.JSONText(o), result, id)
		return err
	})
}

// Heartbeat implements aa.Store.
func (s *Store) Heartbeat(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return s.in(ctx, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE agent_calls SET heartbeat_at = `+now+` WHERE state = 'running' AND id = ANY($2)`,
			s.ms(), ids)
		return err
	})
}

// Call implements aa.Store.
func (s *Store) Call(ctx context.Context, id string) (*aa.Call, error) {
	var r aa.CallRow
	if err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &r, `SELECT `+callSelect+` FROM agent_calls WHERE id = $1`, id)
	}); err != nil {
		return nil, err
	}
	c := r.Call()
	return &c, nil
}

// ListCalls implements aa.Store.
func (s *Store) ListCalls(ctx context.Context, f aa.CallFilter) ([]aa.Call, error) {
	rows := []aa.CallRow{}
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &rows, `SELECT `+callSelect+` FROM agent_calls WHERE ($1 = '' OR agent_id = $1)
			AND ($2 = '' OR tool_id = $2) AND ($3 = '' OR state = $3) ORDER BY created_at DESC, id LIMIT $4`,
			f.AgentID, f.ToolID, f.State, aa.CallLimit(f.Limit))
	})
	if err != nil {
		return nil, err
	}
	return aa.CallsOf(rows), nil
}

// SweepCalls implements aa.Store.
func (s *Store) SweepCalls(ctx context.Context) ([]aa.Call, error) {
	rows := []aa.CallRow{}
	err := s.in(ctx, func(tx *sqlx.Tx) error {
		if err := tx.SelectContext(ctx, &rows, `UPDATE agent_calls SET finished_at = `+now+`,
			state = CASE WHEN state = 'waiting' THEN 'expired' ELSE 'failed' END,
			outcome = CASE WHEN state = 'waiting' THEN outcome
				ELSE outcome || jsonb_build_object('error', 'the server running the call stopped') END
			WHERE (state = 'waiting' AND created_at <= `+now+` - $2::bigint * interval '1 millisecond')
				OR (state = 'running' AND heartbeat_at <= `+now+` - $3::bigint * interval '1 millisecond')
			RETURNING `+callSelect, s.ms(), aa.WaitingFor.Milliseconds(), aa.StaleFailAfter.Milliseconds()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE agent_calls SET result = '' WHERE result <> ''
			AND created_at <= `+now+` - $2::bigint * interval '1 millisecond'`, s.ms(), aa.ResultsFor.Milliseconds()); err != nil {
			return err
		}
		return s.sweepRequests(ctx, tx)
	})
	if err != nil {
		return nil, err
	}
	return aa.CallsOf(rows), nil
}
