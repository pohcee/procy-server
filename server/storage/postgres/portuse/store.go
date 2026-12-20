// Package portuse is the Postgres portuse.Reader: every organization's public-port use (public_port_use, migration
// 2010), read through rport_operator_port_use in a transaction of the system tenant.
package portuse

import (
	"context"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	pu "github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/tenant"
)

// systemTenant is operator.SystemTenant (the operators' reads run in its transactions).
const systemTenant tenant.ID = "_system"

// Store is the operators' Reader in a cluster: it reads every organization's rows in a transaction of the
// system tenant, whatever the tenant of the context.
type Store struct {
	db *sqlx.DB
}

var _ pu.Reader = (*Store)(nil)

// New reads through db, the application connection.
func New(db *sqlx.DB) *Store {
	return &Store{db: db}
}

type pgRow struct {
	Org              string     `db:"org"`
	OrgName          string     `db:"org_name"`
	Port             int        `db:"port"`
	Protocol         string     `db:"protocol"`
	TunnelsOpened    int64      `db:"tunnels_opened"`
	Connections      int64      `db:"connections"`
	FirstOpenedAt    *time.Time `db:"first_opened_at"`
	LastOpenedAt     *time.Time `db:"last_opened_at"`
	LastConnectionAt *time.Time `db:"last_connection_at"`
	LastClientID     string     `db:"last_client_id"`
	LastScheme       string     `db:"last_scheme"`
	OpenedBy         string     `db:"opened_by"`
	Total            int64      `db:"total"`
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

const pgListSQL = "SELECT * FROM rport_operator_port_use($1, $2, $3, $4)"

// List implements Reader.
func (r *Store) List(ctx context.Context, q pu.Query) ([]pu.Row, int64, error) {
	var org, since any
	if q.Org != "" {
		org = q.Org
	}
	if !q.Since.IsZero() {
		since = q.Since.UTC()
	}
	limit := q.Limit
	if limit <= 0 {
		limit = pu.DefaultLimit
	}
	out := []pu.Row{}
	var total int64
	err := postgres.InTenantID(ctx, r.db, systemTenant, func(tx *sqlx.Tx) error {
		var rows []pgRow
		if err := tx.SelectContext(ctx, &rows, pgListSQL, org, since, limit, q.Offset); err != nil {
			return err
		}
		for _, p := range rows {
			out = append(out, pu.Row{Org: p.Org, OrgName: p.OrgName, Port: p.Port, Protocol: p.Protocol,
				TunnelsOpened: p.TunnelsOpened, Connections: p.Connections, FirstOpenedAt: utc(p.FirstOpenedAt),
				LastOpenedAt: utc(p.LastOpenedAt), LastConnectionAt: utc(p.LastConnectionAt), LastClientID: p.LastClientID,
				LastScheme: p.LastScheme, OpenedBy: p.OpenedBy})
			total = p.Total
		}
		if len(rows) == 0 && q.Offset > 0 {
			// a page past the end has no row to carry the count
			if err := tx.SelectContext(ctx, &rows, pgListSQL, org, since, 1, 0); err != nil {
				return err
			}
			if len(rows) > 0 {
				total = rows[0].Total
			}
		}
		return nil
	})
	if err != nil {
		return nil, 0, fmt.Errorf("port use: list: %w", err)
	}
	return out, total, nil
}
