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
	err = s.db.SelectContext(ctx, &list, `SELECT group_id, approver_group, max_minutes, recorded_terminal_only, recorded_kind,
		updated_at, updated_by FROM access_request_policies WHERE tenant_id = ? ORDER BY group_id`, tid)
	if err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	for i := range list {
		list[i].UpdatedAt = list[i].UpdatedAt.UTC()
		list[i].RecordedKind = list[i].Recorded()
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
	p.RecordedKind = p.Recorded()
	if p.KeepRecorded {
		p.RecordedTerminalOnly, p.RecordedKind = false, "" // a new policy
	}
	if p.KeepKind {
		p.RecordedKind = "" // a new policy, or one turned on: recorded terminals
	}
	// KeepRecorded and KeepKind: a stored policy keeps its values, decided in the one statement
	var out struct {
		On   bool   `db:"recorded_terminal_only"`
		Kind string `db:"recorded_kind"`
	}
	err = s.db.GetContext(ctx, &out, `INSERT INTO access_request_policies (tenant_id, group_id,
		approver_group, max_minutes, recorded_terminal_only, recorded_kind, updated_at, updated_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (tenant_id, group_id) DO UPDATE SET approver_group = excluded.approver_group,
		max_minutes = excluded.max_minutes,
		recorded_terminal_only = CASE WHEN ? THEN access_request_policies.recorded_terminal_only ELSE excluded.recorded_terminal_only END,
		recorded_kind = CASE WHEN ? OR ? AND excluded.recorded_terminal_only AND access_request_policies.recorded_terminal_only
			THEN access_request_policies.recorded_kind ELSE excluded.recorded_kind END,
		updated_at = excluded.updated_at, updated_by = excluded.updated_by
		RETURNING recorded_terminal_only, recorded_kind`,
		tid, p.GroupID, p.ApproverGroup, p.MaxMinutes, p.RecordedTerminalOnly, p.RecordedKind, p.UpdatedAt, p.UpdatedBy,
		p.KeepRecorded, p.KeepRecorded, p.KeepKind)
	if err != nil {
		return Policy{}, fmt.Errorf("access requests: %w", err)
	}
	p.RecordedTerminalOnly, p.RecordedKind = out.On, out.Kind
	p.RecordedKind = p.Recorded()
	p.KeepRecorded, p.KeepKind = false, false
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
	var rows []struct {
		Policy
		ClientID sql.NullString `db:"client_id"`
	}
	q, args := gatingSQLite(tid, clientIDs)
	if err := s.db.SelectContext(ctx, &rows, q, args...); err != nil {
		return Gating{}, fmt.Errorf("access requests: %w", err)
	}
	g := Gating{Policies: []Policy{}, Held: map[string][]string{}}
	var members []Member
	for _, r := range rows {
		if n := len(g.Policies); n == 0 || g.Policies[n-1].GroupID != r.GroupID {
			p := r.Policy
			p.UpdatedAt = p.UpdatedAt.UTC()
			p.RecordedKind = p.Recorded()
			g.Policies = append(g.Policies, p)
		}
		if r.ClientID.Valid {
			members = append(members, Member{GroupID: r.GroupID, ClientID: r.ClientID.String})
		}
	}
	g.Held = HeldFrom(members)
	return g, nil
}

// gatingSQLite is the statement of Gating, and its arguments: each policy, with the clients asked for that it holds
// (none: a row with an empty client).
func gatingSQLite(tid string, clientIDs []string) (string, []any) {
	in := func(col string) (string, []any) {
		switch {
		case clientIDs == nil:
			return "", nil
		case len(clientIDs) == 0:
			return " AND 0", nil
		}
		args := make([]any, 0, len(clientIDs))
		for _, id := range clientIDs {
			args = append(args, id)
		}
		return " AND " + col + " IN (?" + strings.Repeat(", ?", len(clientIDs)-1) + ")", args
	}
	own, ownArgs := in("m.client_id")
	byAuth, authArgs := in("c.id")
	q := `SELECT p.group_id, p.approver_group, p.max_minutes, p.recorded_terminal_only, p.recorded_kind, p.updated_at, p.updated_by, h.client_id
		FROM access_request_policies p LEFT JOIN (` + heldSQLite(own, byAuth) + `) h ON h.group_id = p.group_id
		WHERE p.tenant_id = ? ORDER BY p.group_id, h.client_id`
	args := append(append(append([]any{tid}, ownArgs...), tid), authArgs...)
	return q, append(args, tid)
}

// heldSQLite selects (group_id, client_id) of the clients held: by their own membership, and by the credential of
// another's that wasn't shared, without a row of their own (Store.Gating). Arguments: tenant, own's, tenant, byAuth's.
func heldSQLite(own, byAuth string) string {
	return `SELECT m.group_id, m.client_id FROM access_request_members m WHERE m.tenant_id = ? AND NOT m.released` + own + `
		UNION ` + byAuthSQLite + byAuth
}

// byAuthSQLite selects (group_id, client_id) of the clients held by another's credential (argument: tenant).
const byAuthSQLite = `SELECT s.group_id, c.id FROM clients c JOIN access_request_members s
		ON s.tenant_id = c.tenant_id AND s.client_auth_id = c.client_auth_id
		WHERE c.tenant_id = ? AND c.client_auth_id <> '' AND NOT s.auth_shared AND NOT s.released AND s.client_id <> c.id
		AND NOT EXISTS (SELECT 1 FROM access_request_members x WHERE x.tenant_id = c.tenant_id AND x.group_id = s.group_id
			AND x.client_id = c.id)`

// noteSQLite records a membership (arguments: client, now, client, client, tenant, group): with the client's stored
// credential, and whether another client that isn't held in any group (by its own membership or through the
// credential) already uses it; a released one is a membership again.
const noteSQLite = `INSERT INTO access_request_members (tenant_id, group_id, client_id, since,
					client_auth_id, auth_shared)
				SELECT p.tenant_id, p.group_id, ?, ?, coalesce(c.client_auth_id, ''),
					coalesce(c.client_auth_id, '') <> '' AND EXISTS (SELECT 1 FROM clients o WHERE o.tenant_id = p.tenant_id
						AND o.client_auth_id = c.client_auth_id AND o.id <> ?
						AND NOT EXISTS (SELECT 1 FROM access_request_members x
							WHERE x.tenant_id = p.tenant_id AND x.client_id = o.id AND NOT x.released)
						AND NOT EXISTS (SELECT 1 FROM access_request_members x
							WHERE x.tenant_id = p.tenant_id AND x.client_auth_id = o.client_auth_id AND x.client_id <> o.id
							AND NOT x.auth_shared AND NOT x.released))
				FROM access_request_policies p LEFT JOIN clients c ON c.tenant_id = p.tenant_id AND c.id = ?
				WHERE p.tenant_id = ? AND p.group_id = ?
				ON CONFLICT (tenant_id, group_id, client_id) DO UPDATE SET released = 0, left_at = NULL, via_auth = 0,
					since = excluded.since, client_auth_id = excluded.client_auth_id, auth_shared = excluded.auth_shared
				WHERE access_request_members.released`

// NoteMembers implements Store.
func (s *SQLiteStore) NoteMembers(ctx context.Context, matching map[string][]string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	now := s.clock()
	for clientID, groups := range matching {
		for _, g := range groups {
			if _, err := s.db.ExecContext(ctx, noteSQLite, clientID, now, clientID, clientID, tid, g); err != nil {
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

// HoldByAuth implements Store.
func (s *SQLiteStore) HoldByAuth(ctx context.Context) ([]Member, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var found []struct {
		GroupID      string `db:"group_id"`
		ClientID     string `db:"id"`
		ClientAuthID string `db:"client_auth_id"`
	}
	if err := tx.SelectContext(ctx, &found, `SELECT DISTINCT s.group_id, c.id, c.client_auth_id FROM clients c
		JOIN access_request_members s ON s.tenant_id = c.tenant_id AND s.client_auth_id = c.client_auth_id
		WHERE c.tenant_id = ? AND c.client_auth_id <> '' AND NOT s.auth_shared AND NOT s.released AND s.client_id <> c.id
		AND NOT EXISTS (SELECT 1 FROM access_request_members x WHERE x.tenant_id = c.tenant_id AND x.group_id = s.group_id
			AND x.client_id = c.id) ORDER BY s.group_id, c.id`, tid); err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	now := s.clock()
	out := []Member{}
	for _, f := range found {
		if _, err := tx.ExecContext(ctx, `INSERT INTO access_request_members (tenant_id, group_id, client_id, since, left_at,
			client_auth_id, via_auth) VALUES (?, ?, ?, ?, ?, ?, 1) ON CONFLICT DO NOTHING`,
			tid, f.GroupID, f.ClientID, now, now, f.ClientAuthID); err != nil {
			return nil, fmt.Errorf("access requests: %w", err)
		}
		at := now.UTC()
		out = append(out, Member{GroupID: f.GroupID, ClientID: f.ClientID, Since: at, LeftAt: &at, ClientAuthID: f.ClientAuthID,
			ViaAuth: true})
	}
	return out, tx.Commit()
}

// Members implements Store.
func (s *SQLiteStore) Members(ctx context.Context) ([]Member, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	list := []Member{}
	if err := s.db.SelectContext(ctx, &list, `SELECT `+MemberColumns+` FROM access_request_members
		WHERE tenant_id = ? ORDER BY group_id, client_id`, tid); err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	return utcMembers(list), nil
}

// utcMembers sets the times of list in UTC.
func utcMembers(list []Member) []Member {
	for i := range list {
		list[i].Since = list[i].Since.UTC()
		list[i].LeftAt = utc(list[i].LeftAt)
	}
	return list
}

// SetLeft implements Store.
func (s *SQLiteStore) SetLeft(ctx context.Context, clientID, groupID string, left bool) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	q := `UPDATE access_request_members SET left_at = ? WHERE tenant_id = ? AND group_id = ? AND client_id = ?
		AND left_at IS NULL AND NOT released`
	args := []any{s.clock(), tid, groupID, clientID}
	if !left {
		q = `UPDATE access_request_members SET left_at = NULL WHERE tenant_id = ? AND group_id = ? AND client_id = ?
			AND left_at IS NOT NULL AND NOT released`
		args = args[1:]
	}
	res, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return false, fmt.Errorf("access requests: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SetNotice implements Store.
func (s *SQLiteStore) SetNotice(ctx context.Context, m Member) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE access_request_members SET mailed_on = ?, audit_day = ?, audit_count = ?
		WHERE tenant_id = ? AND group_id = ? AND client_id = ?`, m.MailedOn, m.AuditDay, m.AuditCount, tid, m.GroupID,
		m.ClientID); err != nil {
		return fmt.Errorf("access requests: %w", err)
	}
	return nil
}

// ReleaseMember implements Store.
func (s *SQLiteStore) ReleaseMember(ctx context.Context, clientID, groupID string) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE access_request_members SET released = 1, left_at = NULL
		WHERE tenant_id = ? AND group_id = ? AND client_id = ? AND NOT released`, tid, groupID, clientID)
	if err != nil {
		return false, fmt.Errorf("access requests: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ClientKnown implements Store.
func (s *SQLiteStore) ClientKnown(ctx context.Context, clientID string) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	var known bool
	if err := s.db.GetContext(ctx, &known, `SELECT EXISTS (SELECT 1 FROM access_request_members WHERE tenant_id = ? AND client_id = ?)
		OR EXISTS (SELECT 1 FROM access_requests WHERE tenant_id = ? AND client_id = ?)`, tid, clientID, tid, clientID); err != nil {
		return false, fmt.Errorf("access requests: %w", err)
	}
	return known, nil
}

// DeviceExists implements Store.
func (s *SQLiteStore) DeviceExists(ctx context.Context, clientID string) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	var exists bool
	if err := s.db.GetContext(ctx, &exists, `SELECT EXISTS (SELECT 1 FROM clients WHERE tenant_id = ? AND id = ?)`,
		tid, clientID); err != nil {
		return false, fmt.Errorf("access requests: %w", err)
	}
	return exists, nil
}

// RequestRow is a row of access_requests, for both stores.
type RequestRow struct {
	ID          string     `db:"id"`
	ClientID    string     `db:"client_id"`
	RequestedBy string     `db:"requested_by"`
	ServiceHost string     `db:"service_host"`
	ServicePort int        `db:"service_port"`
	Kind        string     `db:"kind"`
	KindHost    string     `db:"kind_service_host"`
	KindPort    int        `db:"kind_service_port"`
	Reason      string     `db:"reason"`
	Minutes     int        `db:"minutes"`
	Asked       int        `db:"asked_minutes"`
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
const RequestColumns = `id, client_id, requested_by, service_host, service_port, kind, kind_service_host,
	kind_service_port, reason, minutes, asked_minutes, state, created_at, decided_by, decided_at, comment, starts_at,
	ends_at, ended_at, ended_by, end_reason, first_used_at`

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
		FirstUsedAt: utc(r.FirstUsedAt), AskedMinutes: r.Asked,
	}
	if out.AskedMinutes == 0 { // approved before the asked time was kept
		out.AskedMinutes = r.Minutes
	}
	out.Kind = r.Kind
	host, port := r.ServiceHost, r.ServicePort
	if r.Kind != KindDevice {
		// the service columns hold LegacyMarkerPort for nodes of release 1 (ServiceColumns): the scope is here
		host, port = r.KindHost, r.KindPort
	}
	if port > 0 {
		out.Service = &Service{Host: host, Port: port}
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

// LegacyMarkerPort is the service_port of every request that isn't of KindDevice, with service_host "". Servers of
// release 1 (0.35.0) know no kinds: they read service_host and service_port as the scope of any request, and a service
// with port -1 covers no connection and isn't the whole device, so such a request lets nothing through there, pending
// (one of them approving it keeps the columns) or approved. The databases check it.
const LegacyMarkerPort = -1

// Columns are what a request stores of its kind and scope.
type Columns struct {
	ServiceHost, KindHost string
	ServicePort, KindPort int
	Kind                  string
}

// ServiceColumns returns the kind and scope columns of r: a device request in the service columns, any other kind in
// the kind columns, with the service columns holding LegacyMarkerPort.
func ServiceColumns(r *Request) Columns {
	host, port := "", 0
	if r.Service != nil {
		host, port = r.Service.Host, r.Service.Port
	}
	kind := r.Kind
	if kind == "" {
		kind = KindDevice
	}
	if kind == KindDevice {
		return Columns{Kind: kind, ServiceHost: host, ServicePort: port}
	}
	return Columns{Kind: kind, ServicePort: LegacyMarkerPort, KindHost: host, KindPort: port}
}

// NarrowSQL is the SET clause of an approval that narrows a device request to kind (with one placeholder, the kind):
// its scope moves to the kind columns and the service columns get the marker. It reads the columns before the update,
// as SQL does. Nothing for kind "" or KindDevice.
func NarrowSQL(placeholder string) string {
	return `kind = ` + placeholder + `, kind_service_host = service_host, kind_service_port = service_port,
		service_host = '', service_port = -1`
}

// Create implements Store.
func (s *SQLiteStore) Create(ctx context.Context, r *Request) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	r.CreatedAt = s.clock()
	r.State, r.AskedMinutes = StatePending, r.Minutes
	c := ServiceColumns(r)
	r.Kind = c.Kind
	_, err = s.db.ExecContext(ctx, `INSERT INTO access_requests (tenant_id, id, client_id, requested_by, service_host,
		service_port, kind, kind_service_host, kind_service_port, reason, minutes, asked_minutes, state, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tid, r.ID, r.ClientID, r.RequestedBy, c.ServiceHost, c.ServicePort, c.Kind, c.KindHost, c.KindPort, r.Reason,
		r.Minutes, r.Minutes, r.State, r.CreatedAt)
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
	if len(f.ClientIDs) > 0 {
		where = append(where, "client_id IN (?"+strings.Repeat(", ?", len(f.ClientIDs)-1)+")")
		for _, id := range f.ClientIDs {
			args = append(args, id)
		}
	}
	if f.Kind != "" {
		where, args = append(where, "kind = ?"), append(args, f.Kind)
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
func (s *SQLiteStore) Approve(ctx context.Context, id, by string, minutes int, comment string, pendingFor time.Duration, kind string) (*Request, error) {
	return s.change(ctx, id, func(r *Request, now time.Time) (string, []any, error) {
		if r.State != StatePending || !now.Before(r.CreatedAt.Add(pendingFor)) || by == r.RequestedBy {
			return "", nil, ErrConflict
		}
		set, args := `state = 'approved', decided_by = ?, decided_at = ?, comment = ?, starts_at = ?, ends_at = ?, minutes = ?`,
			[]any{by, now, comment, now, now.Add(time.Duration(minutes) * time.Minute), minutes}
		switch {
		case kind == "" || kind == r.Kind:
		case r.Kind == KindDevice && narrower(r.Kind, kind):
			set, args = set+", "+NarrowSQL("?"), append(args, kind)
		case narrower(r.Kind, kind): // a part of recorded sessions: the scope is in the kind columns already
			set, args = set+", kind = ?", append(args, kind)
		default:
			return "", nil, ErrWider
		}
		return set, args, nil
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

// NarrowToRecorded implements Store.
func (s *SQLiteStore) NarrowToRecorded(ctx context.Context, kind string, clientIDs []string) ([]Request, error) {
	tid, err := tenantOf(ctx)
	if err != nil || len(clientIDs) == 0 {
		return []Request{}, err
	}
	if !IsRecordedKind(kind) {
		return nil, fmt.Errorf("access requests: narrowing to %q", kind)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := s.clock()
	in := "?" + strings.Repeat(", ?", len(clientIDs)-1)
	cond := `tenant_id = ? AND kind = 'device' AND client_id IN (` + in + `)
		AND (state = 'pending' OR (state = 'approved' AND ended_at IS NULL AND ends_at > ?))`
	args := []any{tid}
	for _, id := range clientIDs {
		args = append(args, id)
	}
	args = append(args, now)
	var ids []string
	if err := tx.SelectContext(ctx, &ids, `SELECT id FROM access_requests WHERE `+cond, args...); err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	out := []Request{}
	if len(ids) == 0 {
		return out, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE access_requests SET `+NarrowSQL("?")+` WHERE `+cond,
		append([]any{kind}, args...)...); err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	for _, id := range ids {
		r, err := s.get(ctx, tx, tid, id)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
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
