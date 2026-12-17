package remoteaccess

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/drivelist"
	"github.com/pohcee/procy-server/server/storage/postgres"
)

// Drives is a drivelist.Store on the client_drives table.
type Drives struct{ db *sqlx.DB }

var _ drivelist.Store = (*Drives)(nil)

// NewDrives returns a store on db (migrated).
func NewDrives(db *sqlx.DB) *Drives { return &Drives{db: db} }

// staleDrives is when the rows of a process that died are deleted.
const staleDrives = time.Hour

func (s *Drives) Report(ctx context.Context, drives []drivelist.Drive) (end []string, err error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		end = nil
		for _, d := range drives {
			info, err := json.Marshal(d)
			if err != nil {
				return err
			}
			var ends bool
			if err := tx.GetContext(ctx, &ends, `INSERT INTO client_drives (tenant_id, id, info, seen_at) VALUES ($1, $2, $3, now())
				ON CONFLICT (tenant_id, id) DO UPDATE SET info = excluded.info, seen_at = excluded.seen_at
				RETURNING end_requested`, string(tid), d.ID, string(info)); err != nil {
				return err
			}
			if ends {
				end = append(end, d.ID)
			}
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM client_drives WHERE tenant_id = $1 AND seen_at < now() - $2 * interval '1 second'",
			string(tid), staleDrives.Seconds())
		return err
	})
	return end, err
}

func (s *Drives) Remove(ctx context.Context, id string) error {
	return s.exec(ctx, "DELETE FROM client_drives WHERE tenant_id = $1 AND id = $2", id)
}

func (s *Drives) RequestEnd(ctx context.Context, id string) error {
	return s.exec(ctx, "UPDATE client_drives SET end_requested = true WHERE tenant_id = $1 AND id = $2", id)
}

func (s *Drives) exec(ctx context.Context, query, id string) error {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return err
	}
	return postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, query, string(tid), id)
		return err
	})
}

func (s *Drives) List(ctx context.Context) ([]drivelist.Drive, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var rows []string
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &rows, `SELECT info FROM client_drives
			WHERE tenant_id = $1 AND NOT end_requested AND seen_at > now() - $2 * interval '1 second'`,
			string(tid), drivelist.Lost.Seconds())
	})
	if err != nil {
		return nil, err
	}
	list := make([]drivelist.Drive, len(rows))
	for i, row := range rows {
		if err := json.Unmarshal([]byte(row), &list[i]); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(list, func(a, b drivelist.Drive) int {
		return cmp.Or(a.StartedAt.Compare(b.StartedAt), strings.Compare(a.ID, b.ID))
	})
	return list, nil
}
