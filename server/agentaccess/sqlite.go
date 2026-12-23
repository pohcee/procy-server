package agentaccess

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore keeps agent access in clients.db (standalone servers; migration clients/012). Its clock is this
// process's: a standalone server is one machine. It doesn't close the database.
type SQLiteStore struct {
	db  *sqlx.DB
	now func() time.Time
	mu  sync.Mutex // writes that read first (limits)
}

var _ Store = (*SQLiteStore)(nil)

// NewSQLiteStore stores in db, an opened and migrated clients.db.
func NewSQLiteStore(db *sqlx.DB) *SQLiteStore { return &SQLiteStore{db: db, now: time.Now} }

// SetClock replaces the store's clock (tests).
func (s *SQLiteStore) SetClock(now func() time.Time) { s.now = now }

func (s *SQLiteStore) clock() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

func tenantOf(ctx context.Context) (string, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return "", fmt.Errorf("agent access: %w", err)
	}
	return string(tid), nil
}

func wrapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case strings.Contains(err.Error(), "UNIQUE constraint failed"):
		return ErrExists
	}
	return fmt.Errorf("agent access: %w", err)
}

// Settings implements Store.
func (s *SQLiteStore) Settings(ctx context.Context) (Settings, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return Settings{}, err
	}
	var out Settings
	err = s.db.GetContext(ctx, &out, `SELECT enabled, updated_at, updated_by FROM agent_settings WHERE tenant_id = ?`, tid)
	if errors.Is(err, sql.ErrNoRows) {
		return Settings{}, nil
	}
	return out, wrapErr(err)
}

// SetSettings implements Store.
func (s *SQLiteStore) SetSettings(ctx context.Context, enabled bool, by string) (Settings, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return Settings{}, err
	}
	now := s.clock()
	_, err = s.db.ExecContext(ctx, `INSERT INTO agent_settings (tenant_id, enabled, updated_at, updated_by) VALUES (?, ?, ?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET enabled = excluded.enabled, updated_at = excluded.updated_at,
		updated_by = excluded.updated_by`, tid, enabled, now, by)
	if err != nil {
		return Settings{}, wrapErr(err)
	}
	return Settings{Enabled: enabled, UpdatedAt: &now, UpdatedBy: by}, nil
}

const agentColumns = `id, name, description, enabled, rate_per_minute, max_concurrent, created_at, created_by, updated_at, updated_by`

func utcAgent(a *Agent) { a.CreatedAt, a.UpdatedAt = a.CreatedAt.UTC(), a.UpdatedAt.UTC() }

// Agents implements Store.
func (s *SQLiteStore) Agents(ctx context.Context) ([]Agent, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	out := []Agent{}
	err = s.db.SelectContext(ctx, &out, `SELECT `+agentColumns+` FROM agents WHERE tenant_id = ? ORDER BY name`, tid)
	for i := range out {
		utcAgent(&out[i])
	}
	return out, wrapErr(err)
}

// Agent implements Store.
func (s *SQLiteStore) Agent(ctx context.Context, id string) (*Agent, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var a Agent
	if err := s.db.GetContext(ctx, &a, `SELECT `+agentColumns+` FROM agents WHERE tenant_id = ? AND id = ?`, tid, id); err != nil {
		return nil, wrapErr(err)
	}
	utcAgent(&a)
	return &a, nil
}

// CreateAgent implements Store.
func (s *SQLiteStore) CreateAgent(ctx context.Context, a *Agent) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	a.CreatedAt = s.clock()
	a.UpdatedAt, a.UpdatedBy = a.CreatedAt, a.CreatedBy
	_, err = s.db.ExecContext(ctx, `INSERT INTO agents (tenant_id, `+agentColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tid, a.ID, a.Name, a.Description, a.Enabled, a.RatePerMinute, a.MaxConcurrent, a.CreatedAt, a.CreatedBy, a.UpdatedAt, a.UpdatedBy)
	return wrapErr(err)
}

// UpdateAgent implements Store.
func (s *SQLiteStore) UpdateAgent(ctx context.Context, a *Agent) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	a.UpdatedAt = s.clock()
	res, err := s.db.ExecContext(ctx, `UPDATE agents SET description = ?, enabled = ?, rate_per_minute = ?, max_concurrent = ?,
		updated_at = ?, updated_by = ? WHERE tenant_id = ? AND id = ?`,
		a.Description, a.Enabled, a.RatePerMinute, a.MaxConcurrent, a.UpdatedAt, a.UpdatedBy, tid, a.ID)
	return affected(res, err)
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return wrapErr(err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return wrapErr(err)
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteAgent implements Store.
func (s *SQLiteStore) DeleteAgent(ctx context.Context, id string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return wrapErr(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM agent_tokens WHERE tenant_id = ? AND agent_id = ?`, tid, id); err != nil {
		return wrapErr(err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM agents WHERE tenant_id = ? AND id = ?`, tid, id)
	if err := affected(res, err); err != nil {
		return err
	}
	return wrapErr(tx.Commit())
}

//nolint:gosec // G101: column names
const tokenColumns = `id, agent_id, name, hash, created_at, created_by, expires_at, last_used_at`

// Tokens implements Store.
func (s *SQLiteStore) Tokens(ctx context.Context, agentID string) ([]Token, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	out := []Token{}
	err = s.db.SelectContext(ctx, &out, `SELECT `+tokenColumns+` FROM agent_tokens WHERE tenant_id = ? AND agent_id = ?
		ORDER BY created_at, id`, tid, agentID)
	for i := range out {
		utcToken(&out[i])
	}
	return out, wrapErr(err)
}

func utcToken(t *Token) {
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

// Token implements Store.
func (s *SQLiteStore) Token(ctx context.Context, id string) (*Token, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var t Token
	if err := s.db.GetContext(ctx, &t, `SELECT `+tokenColumns+` FROM agent_tokens WHERE tenant_id = ? AND id = ?`, tid, id); err != nil {
		return nil, wrapErr(err)
	}
	utcToken(&t)
	return &t, nil
}

// CreateToken implements Store.
func (s *SQLiteStore) CreateToken(ctx context.Context, t *Token) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	t.CreatedAt = s.clock()
	res, err := s.db.ExecContext(ctx, `INSERT INTO agent_tokens (tenant_id, id, agent_id, name, hash, created_at, created_by, expires_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM agents WHERE tenant_id = ? AND id = ?)`,
		tid, t.ID, t.AgentID, t.Name, t.Hash, t.CreatedAt, t.CreatedBy, utcPtr(t.ExpiresAt), tid, t.AgentID)
	return affected(res, err)
}

// DeleteToken implements Store.
func (s *SQLiteStore) DeleteToken(ctx context.Context, agentID, id string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM agent_tokens WHERE tenant_id = ? AND agent_id = ? AND id = ?`, tid, agentID, id)
	return affected(res, err)
}

// TouchToken implements Store.
func (s *SQLiteStore) TouchToken(ctx context.Context, id string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	now := s.clock()
	_, err = s.db.ExecContext(ctx, `UPDATE agent_tokens SET last_used_at = ? WHERE tenant_id = ? AND id = ?
		AND (last_used_at IS NULL OR last_used_at < ?)`, now, tid, id, now.Add(-time.Minute))
	return wrapErr(err)
}

// ToolRow is a stored tool (both stores).
type ToolRow struct {
	ID          string    `db:"id"`
	Name        string    `db:"name"`
	Title       string    `db:"title"`
	Description string    `db:"description"`
	Kind        string    `db:"kind"`
	Approval    string    `db:"approval"`
	Enabled     bool      `db:"enabled"`
	Version     int       `db:"version"`
	Spec        string    `db:"spec"`
	CreatedAt   time.Time `db:"created_at"`
	CreatedBy   string    `db:"created_by"`
	UpdatedAt   time.Time `db:"updated_at"`
	UpdatedBy   string    `db:"updated_by"`
}

const ToolColumns = `id, name, title, description, kind, approval, enabled, version, spec, created_at, created_by, updated_at, updated_by`

// Tool is the tool of a stored row (both stores).
func (r ToolRow) Tool() (Tool, error) {
	t := Tool{ID: r.ID, Name: r.Name, Title: r.Title, Description: r.Description, Kind: r.Kind, Approval: r.Approval,
		Enabled: r.Enabled, Version: r.Version, CreatedAt: r.CreatedAt.UTC(), CreatedBy: r.CreatedBy,
		UpdatedAt: r.UpdatedAt.UTC(), UpdatedBy: r.UpdatedBy}
	var spec Spec
	if err := json.Unmarshal([]byte(r.Spec), &spec); err != nil {
		return Tool{}, fmt.Errorf("agent access: tool %s: %w", r.ID, err)
	}
	t.SetSpec(spec)
	if t.ClientIDs == nil {
		t.ClientIDs = []string{}
	}
	if t.AgentIDs == nil {
		t.AgentIDs = []string{}
	}
	return t, nil
}

// SpecJSON is the stored form of t's spec.
func SpecJSON(t *Tool) (string, error) {
	b, err := json.Marshal(t.Spec())
	return string(b), err
}

// Tools implements Store.
func (s *SQLiteStore) Tools(ctx context.Context) ([]Tool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	rows := []ToolRow{}
	if err := s.db.SelectContext(ctx, &rows, `SELECT `+ToolColumns+` FROM agent_tools WHERE tenant_id = ? ORDER BY name`, tid); err != nil {
		return nil, wrapErr(err)
	}
	return ToolsOf(rows)
}

// ToolsOf converts stored rows.
func ToolsOf(rows []ToolRow) ([]Tool, error) {
	out := make([]Tool, 0, len(rows))
	for _, r := range rows {
		t, err := r.Tool()
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// Tool implements Store.
func (s *SQLiteStore) Tool(ctx context.Context, id string) (*Tool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var r ToolRow
	if err := s.db.GetContext(ctx, &r, `SELECT `+ToolColumns+` FROM agent_tools WHERE tenant_id = ? AND id = ?`, tid, id); err != nil {
		return nil, wrapErr(err)
	}
	t, err := r.Tool()
	return &t, err
}

// CreateTool implements Store.
func (s *SQLiteStore) CreateTool(ctx context.Context, t *Tool) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	spec, err := SpecJSON(t)
	if err != nil {
		return err
	}
	t.Version, t.CreatedAt = 1, s.clock()
	t.UpdatedAt, t.UpdatedBy = t.CreatedAt, t.CreatedBy
	_, err = s.db.ExecContext(ctx, `INSERT INTO agent_tools (tenant_id, `+ToolColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tid, t.ID, t.Name, t.Title, t.Description, t.Kind, t.Approval, t.Enabled, t.Version, spec, t.CreatedAt, t.CreatedBy, t.UpdatedAt, t.UpdatedBy)
	return wrapErr(err)
}

// UpdateTool implements Store.
func (s *SQLiteStore) UpdateTool(ctx context.Context, t *Tool) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	spec, err := SpecJSON(t)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t.UpdatedAt = s.clock()
	res, err := s.db.ExecContext(ctx, `UPDATE agent_tools SET name = ?, title = ?, description = ?, kind = ?, approval = ?, enabled = ?,
		version = version + 1, spec = ?, updated_at = ?, updated_by = ? WHERE tenant_id = ? AND id = ?`,
		t.Name, t.Title, t.Description, t.Kind, t.Approval, t.Enabled, spec, t.UpdatedAt, t.UpdatedBy, tid, t.ID)
	if err := affected(res, err); err != nil {
		return err
	}
	return wrapErr(s.db.GetContext(ctx, &t.Version, `SELECT version FROM agent_tools WHERE tenant_id = ? AND id = ?`, tid, t.ID))
}

// DeleteTool implements Store.
func (s *SQLiteStore) DeleteTool(ctx context.Context, id string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM agent_tools WHERE tenant_id = ? AND id = ?`, tid, id)
	return affected(res, err)
}

// CallRow is a stored call (both stores).
type CallRow struct {
	ID          string     `db:"id"`
	AgentID     string     `db:"agent_id"`
	ToolID      string     `db:"tool_id"`
	ToolVersion int        `db:"tool_version"`
	ClientID    string     `db:"client_id"`
	Fingerprint string     `db:"fingerprint"`
	State       string     `db:"state"`
	RequestID   string     `db:"request_id"`
	Params      string     `db:"params"`
	Outcome     string     `db:"outcome"`
	Result      string     `db:"result"`
	CreatedAt   time.Time  `db:"created_at"`
	StartedAt   *time.Time `db:"started_at"`
	FinishedAt  *time.Time `db:"finished_at"`
}

const CallColumns = `id, agent_id, tool_id, tool_version, client_id, fingerprint, state, request_id, params, outcome, result, created_at, started_at, finished_at`

func (r CallRow) Call() Call {
	c := Call{ID: r.ID, AgentID: r.AgentID, ToolID: r.ToolID, ToolVersion: r.ToolVersion, ClientID: r.ClientID,
		Fingerprint: r.Fingerprint, State: r.State, RequestID: r.RequestID, Result: r.Result, CreatedAt: r.CreatedAt.UTC(),
		StartedAt: utcPtr(r.StartedAt), FinishedAt: utcPtr(r.FinishedAt)}
	_ = json.Unmarshal([]byte(r.Params), &c.Params)
	_ = json.Unmarshal([]byte(r.Outcome), &c.Outcome)
	if c.Params == nil {
		c.Params = map[string]any{}
	}
	return c
}

// CallsOf converts stored rows.
func CallsOf(rows []CallRow) []Call {
	out := make([]Call, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Call())
	}
	return out
}

// JSONText is v as stored JSON text.
func JSONText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// BeginCall implements Store.
func (s *SQLiteStore) BeginCall(ctx context.Context, c *Call, a Agent) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	if err := s.checkLimits(ctx, tid, a, now, c.State == CallRunning, true); err != nil {
		return err
	}
	c.CreatedAt = now
	var started, heartbeat *time.Time
	if c.State == CallRunning {
		started, heartbeat = &now, &now
		c.StartedAt = started
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO agent_calls (tenant_id, id, agent_id, tool_id, tool_version, client_id, fingerprint,
		state, request_id, params, outcome, created_at, started_at, heartbeat_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tid, c.ID, c.AgentID, c.ToolID, c.ToolVersion, c.ClientID, c.Fingerprint, c.State, c.RequestID, JSONText(c.Params),
		JSONText(c.Outcome), now, started, heartbeat)
	return wrapErr(err)
}

func (s *SQLiteStore) checkLimits(ctx context.Context, tid string, a Agent, now time.Time, running, rate bool) error {
	var exists int
	if err := s.db.GetContext(ctx, &exists, `SELECT count(*) FROM agents WHERE tenant_id = ? AND id = ?`, tid, a.ID); err != nil {
		return wrapErr(err)
	}
	if exists == 0 {
		return ErrNotFound
	}
	if running {
		var n int
		if err := s.db.GetContext(ctx, &n, `SELECT count(*) FROM agent_calls WHERE tenant_id = ? AND agent_id = ? AND state = 'running'
			AND heartbeat_at > ?`, tid, a.ID, now.Add(-RunningStale)); err != nil {
			return wrapErr(err)
		}
		if n >= a.MaxConcurrent {
			return ErrLimit
		}
	}
	if rate {
		var n int
		if err := s.db.GetContext(ctx, &n, `SELECT count(*) FROM agent_calls WHERE tenant_id = ? AND agent_id = ? AND created_at > ?`,
			tid, a.ID, now.Add(-time.Minute)); err != nil {
			return wrapErr(err)
		}
		if n >= a.RatePerMinute {
			return ErrLimit
		}
	}
	return nil
}

// WaitingCall implements Store.
func (s *SQLiteStore) WaitingCall(ctx context.Context, agentID, fingerprint string) (*Call, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var r CallRow
	err = s.db.GetContext(ctx, &r, `SELECT `+CallColumns+` FROM agent_calls WHERE tenant_id = ? AND agent_id = ? AND fingerprint = ?
		AND state = 'waiting' AND created_at > ? ORDER BY created_at DESC LIMIT 1`, tid, agentID, fingerprint, s.clock().Add(-WaitingFor))
	if err != nil {
		return nil, wrapErr(err)
	}
	c := r.Call()
	return &c, nil
}

// StartWaiting implements Store.
func (s *SQLiteStore) StartWaiting(ctx context.Context, id string, a Agent) (*Call, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	if err := s.checkLimits(ctx, tid, a, now, true, false); err != nil {
		return nil, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE agent_calls SET state = 'running', started_at = ?, heartbeat_at = ?
		WHERE tenant_id = ? AND id = ? AND state = 'waiting'`, now, now, tid, id)
	if err := affected(res, err); errors.Is(err, ErrNotFound) {
		return nil, ErrConflict
	} else if err != nil {
		return nil, err
	}
	return s.Call(ctx, id)
}

// SetCallRequest implements Store.
func (s *SQLiteStore) SetCallRequest(ctx context.Context, id, requestID string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE agent_calls SET request_id = ? WHERE tenant_id = ? AND id = ?`, requestID, tid, id)
	return affected(res, err)
}

// FinishCall implements Store.
func (s *SQLiteStore) FinishCall(ctx context.Context, id, state string, o Outcome, result string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE agent_calls SET state = ?, outcome = ?, result = ?, finished_at = ? WHERE tenant_id = ? AND id = ?`,
		state, JSONText(o), result, s.clock(), tid, id)
	return wrapErr(err)
}

// Heartbeat implements Store.
func (s *SQLiteStore) Heartbeat(ctx context.Context, ids []string) error {
	tid, err := tenantOf(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	q, args, err := sqlx.In(`UPDATE agent_calls SET heartbeat_at = ? WHERE tenant_id = ? AND state = 'running' AND id IN (?)`, s.clock(), tid, ids)
	if err != nil {
		return wrapErr(err)
	}
	_, err = s.db.ExecContext(ctx, q, args...)
	return wrapErr(err)
}

// Call implements Store.
func (s *SQLiteStore) Call(ctx context.Context, id string) (*Call, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var r CallRow
	if err := s.db.GetContext(ctx, &r, `SELECT `+CallColumns+` FROM agent_calls WHERE tenant_id = ? AND id = ?`, tid, id); err != nil {
		return nil, wrapErr(err)
	}
	c := r.Call()
	return &c, nil
}

// CallLimit bounds ListCalls.
func CallLimit(n int) int {
	if n <= 0 {
		return 100
	}
	return min(n, 1000)
}

// ListCalls implements Store.
func (s *SQLiteStore) ListCalls(ctx context.Context, f CallFilter) ([]Call, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	q := `SELECT ` + CallColumns + ` FROM agent_calls WHERE tenant_id = ?`
	args := []any{tid}
	if f.AgentID != "" {
		q += ` AND agent_id = ?`
		args = append(args, f.AgentID)
	}
	if f.ToolID != "" {
		q += ` AND tool_id = ?`
		args = append(args, f.ToolID)
	}
	if f.State != "" {
		q += ` AND state = ?`
		args = append(args, f.State)
	}
	q += ` ORDER BY created_at DESC, id LIMIT ?`
	args = append(args, CallLimit(f.Limit))
	rows := []CallRow{}
	if err := s.db.SelectContext(ctx, &rows, q, args...); err != nil {
		return nil, wrapErr(err)
	}
	return CallsOf(rows), nil
}

// SweepCalls implements Store.
func (s *SQLiteStore) SweepCalls(ctx context.Context) ([]Call, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	rows := []CallRow{}
	err = s.db.SelectContext(ctx, &rows, `SELECT `+CallColumns+` FROM agent_calls WHERE tenant_id = ? AND
		((state = 'waiting' AND created_at <= ?) OR (state = 'running' AND heartbeat_at <= ?))`,
		tid, now.Add(-WaitingFor), now.Add(-StaleFailAfter))
	if err != nil {
		return nil, wrapErr(err)
	}
	out := []Call{}
	for _, r := range rows {
		c := r.Call()
		state, o := CallExpired, c.Outcome
		if c.State == CallRunning {
			state, o.Error = CallFailed, "the server running the call stopped"
		}
		res, err := s.db.ExecContext(ctx, `UPDATE agent_calls SET state = ?, outcome = ?, finished_at = ? WHERE tenant_id = ? AND id = ? AND state = ?`,
			state, JSONText(o), now, tid, c.ID, c.State)
		if err := affected(res, err); err != nil {
			continue
		}
		c.State, c.Outcome = state, o
		out = append(out, c)
	}
	_, err = s.db.ExecContext(ctx, `UPDATE agent_calls SET result = '' WHERE tenant_id = ? AND result <> '' AND created_at <= ?`,
		tid, now.Add(-ResultsFor))
	if err != nil {
		return out, wrapErr(err)
	}
	return out, s.sweepRequests(ctx, tid)
}
