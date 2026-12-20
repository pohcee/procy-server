package portuse

import (
	"context"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	pu "github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/storage/postgres"
)

var _ pu.OpenerReader = (*Store)(nil)

type pgOpener struct {
	Username     string    `db:"username"`
	ClientID     string    `db:"client_id"`
	Port         int       `db:"port"`
	Protocol     string    `db:"protocol"`
	OpenedBy     string    `db:"opened_by"`
	ACLClass     string    `db:"acl_class"`
	Refused      string    `db:"refused"`
	Times        int64     `db:"times"`
	LastOpenedAt time.Time `db:"last_opened_at"`
}

// Openers implements portuse.OpenerReader: who opened the public ports of the context's tenant since a time, newest
// first (public_port_openers, migration 2060, under row-level security).
func (r *Store) Openers(ctx context.Context, since time.Time) ([]pu.Opener, error) {
	out := []pu.Opener{}
	err := postgres.InTenant(ctx, r.db, func(tx *sqlx.Tx) error {
		var rows []pgOpener
		if err := tx.SelectContext(ctx, &rows, `SELECT username, client_id, port, protocol, opened_by, acl_class, refused, times,
				last_opened_at FROM public_port_openers WHERE last_opened_at >= $1
			ORDER BY last_opened_at DESC, username, client_id, port, protocol`, since.UTC()); err != nil {
			return err
		}
		for _, p := range rows {
			out = append(out, pu.Opener{Username: p.Username, ClientID: p.ClientID, Port: p.Port, Protocol: p.Protocol,
				OpenedBy: p.OpenedBy, ACLClass: p.ACLClass, Refused: p.Refused, Times: p.Times, LastOpenedAt: p.LastOpenedAt.UTC()})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("port openers: %w", err)
	}
	return out, nil
}
