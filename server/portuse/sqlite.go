package portuse

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// SQLiteStore keeps port use in tunnel_activity.db (standalone servers). It doesn't close the database: the tunnel
// activity store that opened it does.
type SQLiteStore struct {
	db *sqlx.DB
}

var (
	_ Writer = (*SQLiteStore)(nil)
	_ Reader = (*SQLiteStore)(nil)
)

// NewSQLiteStore stores in db, an opened and migrated tunnel_activity.db.
func NewSQLiteStore(db *sqlx.DB) *SQLiteStore {
	return &SQLiteStore{db: db}
}

func nanosOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().UnixNano()
}

// Write adds items to their rows in one transaction (a local write: keys aren't needed).
func (s *SQLiteStore) Write(ctx context.Context, items []Item) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("port use: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, it := range items {
		if _, err := tx.ExecContext(ctx, `INSERT INTO public_port_use (tenant_id, port, protocol, tunnels_opened,
				connections, first_opened_at, last_opened_at, last_connection_at, last_client_id, last_scheme, opened_by)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (tenant_id, port, protocol) DO UPDATE SET
				tunnels_opened = public_port_use.tunnels_opened + excluded.tunnels_opened,
				connections = public_port_use.connections + excluded.connections,
				first_opened_at = CASE WHEN public_port_use.first_opened_at IS NULL THEN excluded.first_opened_at
					WHEN excluded.first_opened_at IS NULL THEN public_port_use.first_opened_at
					ELSE min(public_port_use.first_opened_at, excluded.first_opened_at) END,
				last_client_id = CASE WHEN excluded.last_opened_at >= coalesce(public_port_use.last_opened_at, excluded.last_opened_at)
					THEN excluded.last_client_id ELSE public_port_use.last_client_id END,
				last_scheme = CASE WHEN excluded.last_opened_at >= coalesce(public_port_use.last_opened_at, excluded.last_opened_at)
					THEN excluded.last_scheme ELSE public_port_use.last_scheme END,
				opened_by = CASE WHEN excluded.last_opened_at >= coalesce(public_port_use.last_opened_at, excluded.last_opened_at)
					THEN excluded.opened_by ELSE public_port_use.opened_by END,
				last_opened_at = CASE WHEN public_port_use.last_opened_at IS NULL THEN excluded.last_opened_at
					WHEN excluded.last_opened_at IS NULL THEN public_port_use.last_opened_at
					ELSE max(public_port_use.last_opened_at, excluded.last_opened_at) END,
				last_connection_at = CASE WHEN public_port_use.last_connection_at IS NULL THEN excluded.last_connection_at
					WHEN excluded.last_connection_at IS NULL THEN public_port_use.last_connection_at
					ELSE max(public_port_use.last_connection_at, excluded.last_connection_at) END`,
			string(it.Tenant), it.Port, it.Protocol, it.TunnelsOpened, it.Connections, nanosOrNil(it.FirstOpenedAt),
			nanosOrNil(it.LastOpenedAt), nanosOrNil(it.LastConnectionAt), it.ClientID, it.Scheme, validOpenedBy(it.OpenedBy)); err != nil {
			return fmt.Errorf("port use: write: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("port use: write: %w", err)
	}
	return nil
}

type sqliteRow struct {
	Tenant           string `db:"tenant_id"`
	Port             int    `db:"port"`
	Protocol         string `db:"protocol"`
	TunnelsOpened    int64  `db:"tunnels_opened"`
	Connections      int64  `db:"connections"`
	FirstOpenedAt    *int64 `db:"first_opened_at"`
	LastOpenedAt     *int64 `db:"last_opened_at"`
	LastConnectionAt *int64 `db:"last_connection_at"`
	LastClientID     string `db:"last_client_id"`
	LastScheme       string `db:"last_scheme"`
	OpenedBy         string `db:"opened_by"`
}

func fromNanos(n *int64) *time.Time {
	if n == nil {
		return nil
	}
	t := time.Unix(0, *n).UTC()
	return &t
}

// List implements Reader (organizations have no names standalone).
func (s *SQLiteStore) List(ctx context.Context, q Query) ([]Row, int64, error) {
	var where []string
	var args []any
	if q.Org != "" {
		where, args = append(where, "tenant_id = ?"), append(args, q.Org)
	}
	if !q.Since.IsZero() {
		n := q.Since.UTC().UnixNano()
		where, args = append(where, "(last_opened_at >= ? OR last_connection_at >= ?)"), append(args, n, n)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	var total int64
	if err := s.db.GetContext(ctx, &total, "SELECT count(*) FROM public_port_use"+cond, args...); err != nil {
		return nil, 0, fmt.Errorf("port use: list: %w", err)
	}
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	var rows []sqliteRow
	if err := s.db.SelectContext(ctx, &rows, `SELECT tenant_id, port, protocol, tunnels_opened, connections, first_opened_at,
			last_opened_at, last_connection_at, last_client_id, last_scheme, opened_by FROM public_port_use`+cond+`
		ORDER BY last_connection_at IS NULL, last_connection_at DESC, last_opened_at IS NULL, last_opened_at DESC,
			tenant_id, port, protocol LIMIT ? OFFSET ?`, append(args, min(limit, MaxLimit), max(q.Offset, 0))...); err != nil {
		return nil, 0, fmt.Errorf("port use: list: %w", err)
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{Org: r.Tenant, Port: r.Port, Protocol: r.Protocol, TunnelsOpened: r.TunnelsOpened,
			Connections: r.Connections, FirstOpenedAt: fromNanos(r.FirstOpenedAt), LastOpenedAt: fromNanos(r.LastOpenedAt),
			LastConnectionAt: fromNanos(r.LastConnectionAt), LastClientID: r.LastClientID, LastScheme: r.LastScheme,
			OpenedBy: r.OpenedBy})
	}
	return out, total, nil
}
