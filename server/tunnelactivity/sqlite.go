package tunnelactivity

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore keeps tunnel activity in tunnel_activity.db (standalone servers): it is the Recorder's Writer and the
// API's Reader. Reads are scoped to the tenant of their context; a connection that hasn't ended is active when it
// started after this process did, lost otherwise. Familiar sources are unknown (nil).
type SQLiteStore struct {
	db      *sqlx.DB
	started time.Time
}

var (
	_ Writer = (*SQLiteStore)(nil)
	_ Reader = (*SQLiteStore)(nil)
)

// NewSQLiteStore stores in db, an opened and migrated tunnel_activity.db; started is when this process started.
func NewSQLiteStore(db *sqlx.DB, started time.Time) *SQLiteStore {
	return &SQLiteStore{db: db, started: started}
}

func nanos(t time.Time) int64 { return t.UTC().UnixNano() }

// Write upserts cs by tenant and key; a connection that has ended is never changed again.
func (s *SQLiteStore) Write(ctx context.Context, cs []Connection) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("tunnel activity: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, c := range cs {
		it := c.Item()
		var ended any
		if it.EndedAt != nil {
			ended = nanos(*it.EndedAt)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO tunnel_connections (tenant_id, conn_key, node_id, client_id, tunnel_id,
				protocol, scheme, local_port, remote, source_ip, source_port, status, reason, attempts, started_at, ended_at,
				bytes_to_device, bytes_to_user, username, encryption, path)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (tenant_id, conn_key) DO UPDATE SET status = excluded.status, reason = excluded.reason,
				attempts = excluded.attempts, ended_at = excluded.ended_at, bytes_to_device = excluded.bytes_to_device,
				bytes_to_user = excluded.bytes_to_user,
				path = CASE WHEN excluded.path <> '' THEN excluded.path ELSE tunnel_connections.path END
			WHERE tunnel_connections.ended_at IS NULL`,
			it.TenantID, it.ConnKey, it.NodeID, it.ClientID, it.TunnelID, it.Protocol, it.Scheme, it.LocalPort, it.Remote,
			it.SourceIP, it.SourcePort, it.Status, it.Reason, it.Attempts, nanos(it.StartedAt), ended, it.BytesToDevice,
			it.BytesToUser, it.Username, it.Encryption, it.Path); err != nil {
			return fmt.Errorf("tunnel activity: write: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("tunnel activity: write: %w", err)
	}
	return nil
}

// openKeptFor is how much longer than the retention a connection without an end is kept, counted from its start:
// a connection may stay open for weeks. Lost ones (the process restarted) go after it too.
const openKeptFor = 60 * 24 * time.Hour

// DeleteBefore deletes the connections of every tenant that ended before t (the retention), and those without an
// end that started openKeptFor before it.
func (s *SQLiteStore) DeleteBefore(ctx context.Context, t time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM tunnel_connections WHERE coalesce(ended_at, started_at + ?) < ?",
		openKeptFor.Nanoseconds(), nanos(t))
	if err != nil {
		return 0, fmt.Errorf("tunnel activity: delete: %w", err)
	}
	return res.RowsAffected()
}

// Close closes the database.
func (s *SQLiteStore) Close() error { return s.db.Close() }

type sqliteRow struct {
	ConnKey       string        `db:"conn_key"`
	TenantID      string        `db:"tenant_id"`
	NodeID        string        `db:"node_id"`
	ClientID      string        `db:"client_id"`
	TunnelID      string        `db:"tunnel_id"`
	Protocol      string        `db:"protocol"`
	Scheme        string        `db:"scheme"`
	LocalPort     int           `db:"local_port"`
	Remote        string        `db:"remote"`
	SourceIP      string        `db:"source_ip"`
	SourcePort    int           `db:"source_port"`
	Status        string        `db:"status"`
	Reason        string        `db:"reason"`
	Attempts      int           `db:"attempts"`
	StartedAt     int64         `db:"started_at"`
	EndedAt       sql.NullInt64 `db:"ended_at"`
	BytesToDevice int64         `db:"bytes_to_device"`
	BytesToUser   int64         `db:"bytes_to_user"`
	Username      string        `db:"username"`
	Encryption    string        `db:"encryption"`
	Path          string        `db:"path"`
}

func (s *SQLiteStore) entry(r sqliteRow) Entry {
	e := Entry{Connection: Connection{
		Key: r.ConnKey, TenantID: tenant.ID(r.TenantID), NodeID: r.NodeID, ClientID: r.ClientID, TunnelID: r.TunnelID,
		Protocol: Protocol(r.Protocol), Scheme: r.Scheme, LocalPort: r.LocalPort, Remote: r.Remote, SourceIP: r.SourceIP,
		SourcePort: r.SourcePort, Status: Status(r.Status), Reason: r.Reason, Attempts: r.Attempts,
		StartedAt: time.Unix(0, r.StartedAt).UTC(), BytesToDevice: r.BytesToDevice, BytesToUser: r.BytesToUser,
		Username: r.Username, Encryption: r.Encryption, Path: r.Path,
	}}
	switch {
	case r.EndedAt.Valid:
		t := time.Unix(0, r.EndedAt.Int64).UTC()
		e.EndedAt = &t
		e.State = StateClosed
	case r.StartedAt >= nanos(s.started):
		e.State = StateActive
	default:
		e.State = StateLost
	}
	return e
}

// List returns a page of the context's tenant's connections matching f, newest first, and how many match.
func (s *SQLiteStore) List(ctx context.Context, f Filter) ([]Entry, int64, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("tunnel activity: %w", err)
	}
	where := []string{"tenant_id = ?"}
	args := []any{string(tid)}
	eq := func(col, v string) {
		if v != "" {
			where = append(where, col+" = ?")
			args = append(args, v)
		}
	}
	eq("client_id", f.ClientID)
	eq("tunnel_id", f.TunnelID)
	eq("node_id", f.NodeID)
	eq("source_ip", f.SourceIP)
	eq("username", f.Username)
	if len(f.Status) > 0 {
		where = append(where, "status IN (?"+strings.Repeat(", ?", len(f.Status)-1)+")")
		for _, st := range f.Status {
			args = append(args, string(st))
		}
	}
	switch f.State {
	case StateClosed:
		where = append(where, "ended_at IS NOT NULL")
	case StateActive:
		where = append(where, "ended_at IS NULL AND started_at >= ?")
		args = append(args, nanos(s.started))
	case StateLost:
		where = append(where, "ended_at IS NULL AND started_at < ?")
		args = append(args, nanos(s.started))
	}
	if !f.Since.IsZero() {
		where = append(where, "started_at >= ?")
		args = append(args, nanos(f.Since))
	}
	if !f.Until.IsZero() {
		where = append(where, "started_at < ?")
		args = append(args, nanos(f.Until))
	}
	cond := strings.Join(where, " AND ")
	var total int64
	if err := s.db.GetContext(ctx, &total, "SELECT count(*) FROM tunnel_connections WHERE "+cond, args...); err != nil {
		return nil, 0, fmt.Errorf("tunnel activity: list: %w", err)
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 500)
	var rows []sqliteRow
	if err := s.db.SelectContext(ctx, &rows, `SELECT conn_key, tenant_id, node_id, client_id, tunnel_id, protocol, scheme,
			local_port, remote, source_ip, source_port, status, reason, attempts, started_at, ended_at, bytes_to_device,
			bytes_to_user, username, encryption, path
		FROM tunnel_connections WHERE `+cond+` ORDER BY started_at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, limit, max(f.Offset, 0))...); err != nil {
		return nil, 0, fmt.Errorf("tunnel activity: list: %w", err)
	}
	out := make([]Entry, len(rows))
	for i, r := range rows {
		out[i] = s.entry(r)
	}
	return out, total, nil
}

// Values returns what the context's tenant's connections can be filtered by.
func (s *SQLiteStore) Values(ctx context.Context) (Values, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return Values{}, fmt.Errorf("tunnel activity: %w", err)
	}
	var v Values
	for col, into := range map[string]*[]string{"username": &v.Usernames, "source_ip": &v.SourceIPs, "node_id": &v.NodeIDs} {
		if err := s.db.SelectContext(ctx, into, "SELECT "+col+" FROM tunnel_connections WHERE tenant_id = ? AND "+col+" <> '' GROUP BY "+col+
			" ORDER BY max(started_at) DESC LIMIT ?", string(tid), MaxValues+1); err != nil {
			return Values{}, fmt.Errorf("tunnel activity: values: %w", err)
		}
	}
	return v.Cut(), nil
}

// Summary returns the context's tenant's activity since since; Active counts the connections open now.
func (s *SQLiteStore) Summary(ctx context.Context, since time.Time) (Summary, error) {
	sum := Summary{Since: since, ByNode: []NodeCount{}}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return sum, fmt.Errorf("tunnel activity: %w", err)
	}
	var totals struct {
		Allowed, Denied, DeniedAttempts, Failed, DistinctSources int64
	}
	if err := s.db.GetContext(ctx, &totals, `SELECT
			coalesce(sum(status = 'allowed'), 0) AS allowed, coalesce(sum(status = 'denied'), 0) AS denied,
			coalesce(sum(CASE WHEN status = 'denied' THEN attempts ELSE 0 END), 0) AS deniedattempts,
			coalesce(sum(status = 'failed'), 0) AS failed, count(DISTINCT source_ip) AS distinctsources
		FROM tunnel_connections WHERE tenant_id = ? AND started_at >= ?`, string(tid), nanos(since)); err != nil {
		return sum, fmt.Errorf("tunnel activity: summary: %w", err)
	}
	sum.Allowed, sum.Denied, sum.DeniedAttempts, sum.Failed, sum.DistinctSources =
		totals.Allowed, totals.Denied, totals.DeniedAttempts, totals.Failed, totals.DistinctSources
	if err := s.db.GetContext(ctx, &sum.Active, `SELECT count(*) FROM tunnel_connections
		WHERE tenant_id = ? AND ended_at IS NULL AND started_at >= ?`, string(tid), nanos(s.started)); err != nil {
		return sum, fmt.Errorf("tunnel activity: summary: %w", err)
	}
	// NodeCount has no db tags: the columns are named as sqlx maps its fields (lower case)
	if err := s.db.SelectContext(ctx, &sum.ByNode, `SELECT node_id AS nodeid,
			coalesce(sum(status = 'allowed'), 0) AS allowed, coalesce(sum(status = 'denied'), 0) AS denied,
			coalesce(sum(CASE WHEN status = 'denied' THEN attempts ELSE 0 END), 0) AS deniedattempts,
			coalesce(sum(status = 'failed'), 0) AS failed
		FROM tunnel_connections WHERE tenant_id = ? AND started_at >= ? GROUP BY node_id ORDER BY node_id`,
		string(tid), nanos(since)); err != nil {
		return sum, fmt.Errorf("tunnel activity: summary: %w", err)
	}
	return sum, nil
}

// Counts are one tunnel's (a door's) connections since a time.
type Counts struct {
	Connections int64 `json:"connections"` // allowed
	Denied      int64 `json:"denied"`      // denied attempts
	Failed      int64 `json:"failed"`
	Bytes       int64 `json:"bytes"` // both ways
}

// TunnelCounts counts the connections of the context's tenant's tunnel tunnelID (a door's ID) that started at or
// after since.
func (s *SQLiteStore) TunnelCounts(ctx context.Context, tunnelID string, since time.Time) (Counts, error) {
	var c Counts
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return c, fmt.Errorf("tunnel activity: %w", err)
	}
	if err := s.db.GetContext(ctx, &c, `SELECT
			coalesce(sum(status = 'allowed'), 0) AS connections,
			coalesce(sum(CASE WHEN status = 'denied' THEN max(attempts, 1) ELSE 0 END), 0) AS denied,
			coalesce(sum(status = 'failed'), 0) AS failed,
			coalesce(sum(bytes_to_device + bytes_to_user), 0) AS bytes
		FROM tunnel_connections WHERE tenant_id = ? AND tunnel_id = ? AND started_at >= ?`,
		string(tid), tunnelID, nanos(since)); err != nil {
		return c, fmt.Errorf("tunnel activity: counts: %w", err)
	}
	return c, nil
}
