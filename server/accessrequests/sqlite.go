package accessrequests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore keeps policies and requests in clients.db (standalone servers; migration clients/010). Its clock is
// this process's: a standalone server is one machine. It doesn't close the database.
type SQLiteStore struct {
	db  *sqlx.DB
	now func() time.Time
	mu  sync.Mutex // writes that read first
}

var _ Store = (*SQLiteStore)(nil)

// NewSQLiteStore stores in db, an opened and migrated clients.db.
func NewSQLiteStore(db *sqlx.DB) *SQLiteStore {
	return &SQLiteStore{db: db, now: time.Now}
}

// SetClock replaces the store's clock (tests).
func (s *SQLiteStore) SetClock(now func() time.Time) { s.now = now }

func (s *SQLiteStore) clock() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

func tenantOf(ctx context.Context) (string, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return "", fmt.Errorf("access requests: %w", err)
	}
	return string(tid), nil
}

// Policies implements Store.
func (s *SQLiteStore) Policies(ctx context.Context) ([]Policy, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	list := []Policy{}
	err = s.db.SelectContext(ctx, &list, `SELECT group_id, approver_group, max_minutes, updated_at, updated_by
		FROM access_request_policies WHERE tenant_id = ? ORDER BY group_id`, tid)
	if err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	for i := range list {
		list[i].UpdatedAt = list[i].UpdatedAt.UTC()
	}
	return list, nil
}

// SetPolicy implements Store.
func (s *SQLiteStore) SetPolicy(ctx context.Context, p Policy) (Policy, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return Policy{}, err
	}
	if err := p.Validate(); err != nil {
		return Policy{}, err
	}
	p.UpdatedAt = s.clock()
	_, err = s.db.ExecContext(ctx, `INSERT INTO access_request_policies (tenant_id, group_id, approver_group, max_minutes, updated_at, updated_by)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (tenant_id, group_id) DO UPDATE SET approver_group = excluded.approver_group,
		max_minutes = excluded.max_minutes, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		tid, p.GroupID, p.ApproverGroup, p.MaxMinutes, p.UpdatedAt, p.UpdatedBy)
	if err != nil {
		return Policy{}, fmt.Errorf("access requests: %w", err)
	}
	return p, nil
}

// DeletePolicy implements Store.
func (s *SQLiteStore) DeletePolicy(ctx context.Context, groupID string) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("access requests: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM access_request_policies WHERE tenant_id = ? AND group_id = ?`, tid, groupID)
	if err != nil {
		return false, fmt.Errorf("access requests: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM access_request_members WHERE tenant_id = ? AND group_id = ?`, tid, groupID); err != nil {
		return false, fmt.Errorf("access requests: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, tx.Commit()
}

// Gating implements Store.
func (s *SQLiteStore) Gating(ctx context.Context, clientIDs []string) (Gating, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return Gating{}, err
	}
	// one statement: each policy, with the members asked for (none: a row with an empty client)
	var rows []struct {
		Policy
		ClientID sql.NullString `db:"client_id"`
	}
	q := `SELECT p.group_id, p.approver_group, p.max_minutes, p.updated_at, p.updated_by, m.client_id
		FROM access_request_policies p LEFT JOIN access_request_members m
		ON m.tenant_id = p.tenant_id AND m.group_id = p.group_id`
	args := []any{}
	switch {
	case clientIDs == nil:
	case len(clientIDs) == 0:
		q += ` AND 0`
	default:
		q += ` AND m.client_id IN (?` + strings.Repeat(", ?", len(clientIDs)-1) + `)`
		for _, id := range clientIDs {
			args = append(args, id)
		}
	}
	q += ` WHERE p.tenant_id = ? ORDER BY p.group_id, m.client_id`
	if err := s.db.SelectContext(ctx, &rows, q, append(args, tid)...); err != nil {
		return Gating{}, fmt.Errorf("access requests: %w", err)
	}
	g := Gating{Policies: []Policy{}, Held: map[string][]string{}}
	var members []Member
	for _, r := range rows {
		if n := len(g.Policies); n == 0 || g.Policies[n-1].GroupID != r.GroupID {
			p := r.Policy
			p.UpdatedAt = p.UpdatedAt.UTC()
			g.Policies = append(g.Policies, p)
		}
		if r.ClientID.Valid {
			members = append(members, Member{GroupID: r.GroupID, ClientID: r.ClientID.String})
		}
	}
	g.Held = HeldFrom(members)
	return g, nil
}

// NoteMembers implements Store.
func (s *SQLiteStore) NoteMembers(ctx context.Context, matching map[string][]string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	now := s.clock()
	for clientID, groups := range matching {
		for _, g := range groups {
			if _, err := s.db.ExecContext(ctx, `INSERT INTO access_request_members (tenant_id, group_id, client_id, since)
				SELECT tenant_id, group_id, ?, ? FROM access_request_policies WHERE tenant_id = ? AND group_id = ?
				ON CONFLICT (tenant_id, group_id, client_id) DO NOTHING`, clientID, now, tid, g); err != nil {
				return fmt.Errorf("access requests: %w", err)
			}
		}
	}
	return nil
}

// DeviceGating implements Store.
func (s *SQLiteStore) DeviceGating(ctx context.Context, clientID string, matching []string) (Gating, error) {
	if err := s.NoteMembers(ctx, map[string][]string{clientID: matching}); err != nil {
		return Gating{}, err
	}
	return s.Gating(ctx, []string{clientID})
}

// Members implements Store.
func (s *SQLiteStore) Members(ctx context.Context) ([]Member, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	list := []Member{}
	if err := s.db.SelectContext(ctx, &list, `SELECT group_id, client_id, since, left_at FROM access_request_members
		WHERE tenant_id = ? ORDER BY group_id, client_id`, tid); err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	for i := range list {
		list[i].Since = list[i].Since.UTC()
		if list[i].LeftAt != nil {
			t := list[i].LeftAt.UTC()
			list[i].LeftAt = &t
		}
	}
	return list, nil
}

// SetLeft implements Store.
func (s *SQLiteStore) SetLeft(ctx context.Context, clientID, groupID string, left bool) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	q := `UPDATE access_request_members SET left_at = ? WHERE tenant_id = ? AND group_id = ? AND client_id = ? AND left_at IS NULL`
	args := []any{s.clock(), tid, groupID, clientID}
	if !left {
		q = `UPDATE access_request_members SET left_at = NULL WHERE tenant_id = ? AND group_id = ? AND client_id = ? AND left_at IS NOT NULL`
		args = args[1:]
	}
	res, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return false, fmt.Errorf("access requests: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DeleteMember implements Store.
func (s *SQLiteStore) DeleteMember(ctx context.Context, clientID, groupID string) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM access_request_members WHERE tenant_id = ? AND group_id = ? AND client_id = ?`,
		tid, groupID, clientID)
	if err != nil {
		return false, fmt.Errorf("access requests: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// RequestRow is a row of access_requests, for both stores.
type RequestRow struct {
	ID          string     `db:"id"`
	ClientID    string     `db:"client_id"`
	RequestedBy string     `db:"requested_by"`
	ServiceHost string     `db:"service_host"`
	ServicePort int        `db:"service_port"`
	Reason      string     `db:"reason"`
	Minutes     int        `db:"minutes"`
	State       string     `db:"state"`
	CreatedAt   time.Time  `db:"created_at"`
	DecidedBy   string     `db:"decided_by"`
	DecidedAt   *time.Time `db:"decided_at"`
	Comment     string     `db:"comment"`
	StartsAt    *time.Time `db:"starts_at"`
	EndsAt      *time.Time `db:"ends_at"`
	EndedAt     *time.Time `db:"ended_at"`
	EndedBy     string     `db:"ended_by"`
	EndReason   string     `db:"end_reason"`
	FirstUsedAt *time.Time `db:"first_used_at"`
}

// RequestColumns are the columns of a RequestRow, for both stores.
const RequestColumns = `id, client_id, requested_by, service_host, service_port, reason, minutes, state, created_at,
	decided_by, decided_at, comment, starts_at, ends_at, ended_at, ended_by, end_reason, first_used_at`

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// Request returns the request of row r.
func (r RequestRow) Request() Request {
	out := Request{
		ID: r.ID, ClientID: r.ClientID, RequestedBy: r.RequestedBy, Reason: r.Reason, Minutes: r.Minutes, State: r.State,
		CreatedAt: r.CreatedAt.UTC(), DecidedBy: r.DecidedBy, DecidedAt: utc(r.DecidedAt), Comment: r.Comment,
		StartsAt: utc(r.StartsAt), EndsAt: utc(r.EndsAt), EndedAt: utc(r.EndedAt), EndedBy: r.EndedBy, EndReason: r.EndReason,
		FirstUsedAt: utc(r.FirstUsedAt),
	}
	if r.ServicePort != 0 {
		out.Service = &Service{Host: r.ServiceHost, Port: r.ServicePort}
	}
	return out
}

// Rows returns the requests of rows.
func Rows(rows []RequestRow) []Request {
	out := make([]Request, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Request())
	}
	return out
}

// ServiceColumns returns the service_host and service_port of r.
func ServiceColumns(r *Request) (string, int) {
	if r.Service == nil {
		return "", 0
	}
	return r.Service.Host, r.Service.Port
}

// Create implements Store.
func (s *SQLiteStore) Create(ctx context.Context, r *Request) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	r.CreatedAt = s.clock()
	r.State = StatePending
	host, port := ServiceColumns(r)
	_, err = s.db.ExecContext(ctx, `INSERT INTO access_requests (tenant_id, id, client_id, requested_by, service_host,
		service_port, reason, minutes, state, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tid, r.ID, r.ClientID, r.RequestedBy, host, port, r.Reason, r.Minutes, r.State, r.CreatedAt)
	if err != nil {
		return fmt.Errorf("access requests: %w", err)
	}
	return nil
}

func (s *SQLiteStore) get(ctx context.Context, q sqlx.QueryerContext, tid, id string) (*Request, error) {
	var row RequestRow
	err := sqlx.GetContext(ctx, q, &row, `SELECT `+RequestColumns+` FROM access_requests WHERE tenant_id = ? AND id = ?`, tid, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	r := row.Request()
	return &r, nil
}

// Get implements Store.
func (s *SQLiteStore) Get(ctx context.Context, id string) (*Request, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	return s.get(ctx, s.db, tid, id)
}

// List implements Store.
func (s *SQLiteStore) List(ctx context.Context, f Filter) ([]Request, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	where, args := []string{"tenant_id = ?"}, []any{tid}
	if f.RequestedBy != "" {
		where, args = append(where, "requested_by = ?"), append(args, f.RequestedBy)
	}
	if f.ClientID != "" {
		where, args = append(where, "client_id = ?"), append(args, f.ClientID)
	}
	if len(f.States) > 0 {
		where = append(where, "state IN (?"+strings.Repeat(", ?", len(f.States)-1)+")")
		for _, st := range f.States {
			args = append(args, st)
		}
	}
	if f.Running {
		where = append(where, "state = 'approved' AND ended_at IS NULL")
	}
	limit := f.Limit
	if limit <= 0 {
		limit = DefaultListLimit
	}
	rows := []RequestRow{}
	err = s.db.SelectContext(ctx, &rows, `SELECT `+RequestColumns+` FROM access_requests WHERE `+strings.Join(where, " AND ")+
		` ORDER BY created_at DESC, id LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	out := Rows(rows)
	if f.Running {
		now := s.clock()
		kept := out[:0]
		for _, r := range out {
			if r.Running(now) {
				kept = append(kept, r)
			}
		}
		out = kept
	}
	return out, nil
}

// change runs fn on request id in a transaction, under the store's lock: fn checks the request and returns the
// update (with ? for the tenant and id appended last), or ErrConflict.
func (s *SQLiteStore) change(ctx context.Context, id string, fn func(r *Request, now time.Time) (string, []any, error)) (*Request, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	r, err := s.get(ctx, tx, tid, id)
	if err != nil {
		return nil, err
	}
	set, args, err := fn(r, s.clock())
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE access_requests SET `+set+` WHERE tenant_id = ? AND id = ?`, append(args, tid, id)...); err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	if r, err = s.get(ctx, tx, tid, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	return r, nil
}

// Approve implements Store.
func (s *SQLiteStore) Approve(ctx context.Context, id, by string, minutes int, comment string, pendingFor time.Duration) (*Request, error) {
	return s.change(ctx, id, func(r *Request, now time.Time) (string, []any, error) {
		if r.State != StatePending || !now.Before(r.CreatedAt.Add(pendingFor)) || by == r.RequestedBy {
			return "", nil, ErrConflict
		}
		ends := now.Add(time.Duration(minutes) * time.Minute)
		return `state = 'approved', decided_by = ?, decided_at = ?, comment = ?, starts_at = ?, ends_at = ?, minutes = ?`,
			[]any{by, now, comment, now, ends, minutes}, nil
	})
}

// Deny implements Store.
func (s *SQLiteStore) Deny(ctx context.Context, id, by, comment string) (*Request, error) {
	return s.change(ctx, id, func(r *Request, now time.Time) (string, []any, error) {
		if r.State != StatePending || by == r.RequestedBy {
			return "", nil, ErrConflict
		}
		return `state = 'denied', decided_by = ?, decided_at = ?, comment = ?`, []any{by, now, comment}, nil
	})
}

// Cancel implements Store.
func (s *SQLiteStore) Cancel(ctx context.Context, id, by string) (*Request, error) {
	return s.change(ctx, id, func(r *Request, now time.Time) (string, []any, error) {
		if r.State != StatePending {
			return "", nil, ErrConflict
		}
		return `state = 'cancelled', ended_at = ?, ended_by = ?`, []any{now, by}, nil
	})
}

// End implements Store.
func (s *SQLiteStore) End(ctx context.Context, id, by, reason string) (*Request, error) {
	return s.change(ctx, id, func(r *Request, now time.Time) (string, []any, error) {
		if !r.Running(now) {
			return "", nil, ErrConflict
		}
		return `ended_at = ?, ended_by = ?, end_reason = ?`, []any{now, by, reason}, nil
	})
}

// Running implements Store.
func (s *SQLiteStore) Running(ctx context.Context, username, clientID string) ([]Grant, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	rows := []RequestRow{}
	err = s.db.SelectContext(ctx, &rows, `SELECT `+RequestColumns+` FROM access_requests WHERE tenant_id = ?
		AND requested_by = ? AND (? = '' OR client_id = ?) AND state = 'approved' AND ended_at IS NULL`, tid, username, clientID, clientID)
	if err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	now := s.clock()
	out := []Grant{}
	for _, row := range rows {
		r := row.Request()
		if r.Running(now) {
			out = append(out, Grant{Request: r, Remaining: r.EndsAt.Sub(now)})
		}
	}
	return out, nil
}

// MarkUsed implements Store.
func (s *SQLiteStore) MarkUsed(ctx context.Context, id string) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE access_requests SET first_used_at = ? WHERE tenant_id = ? AND id = ?
		AND first_used_at IS NULL`, s.clock(), tid, id)
	if err != nil {
		return false, fmt.Errorf("access requests: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// Sweep implements Store.
func (s *SQLiteStore) Sweep(ctx context.Context, pendingFor time.Duration) (expired, ended []Request, err error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	rows := []RequestRow{}
	err = s.db.SelectContext(ctx, &rows, `SELECT `+RequestColumns+` FROM access_requests WHERE tenant_id = ?
		AND (state = 'pending' OR (state = 'approved' AND end_logged = 0))`, tid)
	if err != nil {
		return nil, nil, fmt.Errorf("access requests: %w", err)
	}
	expired, ended = []Request{}, []Request{}
	for _, row := range rows {
		r := row.Request()
		switch {
		case r.State == StatePending && !now.Before(r.CreatedAt.Add(pendingFor)):
			res, err := s.db.ExecContext(ctx, `UPDATE access_requests SET state = 'expired', ended_at = ? WHERE tenant_id = ?
				AND id = ? AND state = 'pending'`, now, tid, r.ID)
			if err != nil {
				return nil, nil, fmt.Errorf("access requests: %w", err)
			}
			if n, _ := res.RowsAffected(); n > 0 {
				r.State, r.EndedAt = StateExpired, &now
				expired = append(expired, r)
			}
		case r.State == StateApproved && (r.EndedAt != nil || !now.Before(*r.EndsAt)):
			if r.EndedAt == nil {
				r.EndedAt, r.EndReason = r.EndsAt, EndExpired
			}
			_, err := s.db.ExecContext(ctx, `UPDATE access_requests SET end_logged = 1, ended_at = ?, end_reason = ?
				WHERE tenant_id = ? AND id = ?`, *r.EndedAt, r.EndReason, tid, r.ID)
			if err != nil {
				return nil, nil, fmt.Errorf("access requests: %w", err)
			}
			ended = append(ended, r)
		}
	}
	return expired, ended, nil
}
