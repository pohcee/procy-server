// Package directconn is the Postgres storage of the organizations' setting for direct connections (table
// direct_connections, migration 2690).
package directconn

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	dc "github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/storage/postgres"
)

// PostgresStore keeps the settings through the application role, in transactions of the tenant (row-level security).
type PostgresStore struct {
	db *sqlx.DB
}

var _ dc.Store = (*PostgresStore)(nil)

// NewPostgresStore stores through db, the application connection.
func NewPostgresStore(db *sqlx.DB) *PostgresStore { return &PostgresStore{db: db} }

func (s *PostgresStore) one(ctx context.Context, query string, args ...any) (st dc.Setting, err error) {
	err = postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		var r dc.Row
		if err := tx.GetContext(ctx, &r, query, args...); err != nil {
			return err
		}
		st, err = r.Decode()
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return dc.Setting{}, nil
	}
	if err != nil {
		return dc.Setting{}, fmt.Errorf("direct connections: %w", err)
	}
	return st, nil
}

// Get implements Store.
func (s *PostgresStore) Get(ctx context.Context) (dc.Setting, error) {
	return s.one(ctx, "SELECT setting, updated_at, updated_by FROM direct_connections")
}

// Set implements Store.
func (s *PostgresStore) Set(ctx context.Context, st dc.Setting, by string) (dc.Setting, error) {
	b, err := json.Marshal(st)
	if err != nil {
		return dc.Setting{}, err
	}
	return s.one(ctx, `INSERT INTO direct_connections (tenant_id, setting, updated_at, updated_by)
		VALUES (current_setting('rport.tenant_id'), $1, now(), $2)
		ON CONFLICT (tenant_id) DO UPDATE SET setting = EXCLUDED.setting, updated_at = EXCLUDED.updated_at, updated_by = EXCLUDED.updated_by
		RETURNING setting, updated_at, updated_by`, string(b), by)
}
