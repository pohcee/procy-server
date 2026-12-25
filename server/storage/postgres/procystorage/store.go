// Package procystorage is the Postgres storage of Procy storage (tables procy_storage_orgs and procy_storage_logs,
// migration 2630): rows of the system tenant, read and written in its transactions, so that they outlive the
// organizations they are about.
package procystorage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/procystorage"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/tenant"
)

// systemTenant owns the rows.
const systemTenant tenant.ID = "_system"

// Store is a procystorage.Store on the tables of migration 2630 (application role).
type Store struct {
	db *sqlx.DB
}

var (
	_ procystorage.Store = (*Store)(nil)
	_ procystorage.Gone  = (*Store)(nil)
)

// NewStore returns a store on db (the application role, migrated).
func NewStore(db *sqlx.DB) *Store { return &Store{db: db} }

func (s *Store) inSystem(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
	return postgres.InTenantID(ctx, s.db, systemTenant, fn)
}

func get(ctx context.Context, tx *sqlx.Tx, org tenant.ID) (procystorage.State, error) {
	var st procystorage.State
	err := tx.GetContext(ctx, &st, "SELECT "+procystorage.Columns+
		" FROM procy_storage_orgs WHERE tenant_id = '_system' AND organization_id = $1", string(org))
	if errors.Is(err, sql.ErrNoRows) {
		return procystorage.State{Org: org}, nil
	}
	return procystorage.UTC(st), err
}

// Get implements procystorage.Store.
func (s *Store) Get(ctx context.Context, org tenant.ID) (st procystorage.State, err error) {
	err = s.inSystem(ctx, func(tx *sqlx.Tx) error {
		st, err = get(ctx, tx, org)
		return err
	})
	return st, err
}

func (s *Store) list(ctx context.Context, where string, args ...any) ([]procystorage.State, error) {
	var out []procystorage.State
	err := s.inSystem(ctx, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &out, "SELECT "+procystorage.Columns+" FROM procy_storage_orgs WHERE tenant_id = '_system'"+where, args...)
	})
	for i := range out {
		out[i] = procystorage.UTC(out[i])
	}
	return out, err
}

// List implements procystorage.Store.
func (s *Store) List(ctx context.Context) ([]procystorage.State, error) {
	return s.list(ctx, " ORDER BY organization_id")
}

// change creates org's row if needed, runs q ($1 is the organization) and returns the row.
func (s *Store) change(ctx context.Context, org tenant.ID, q string, args ...any) (st procystorage.State, err error) {
	err = s.inSystem(ctx, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO procy_storage_orgs (organization_id) VALUES ($1) ON CONFLICT DO NOTHING", string(org)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, q, append([]any{string(org)}, args...)...); err != nil {
			return err
		}
		st, err = get(ctx, tx, org)
		return err
	})
	return st, err
}

// Measured implements procystorage.Store.
func (s *Store) Measured(ctx context.Context, org tenant.ID, bytes int64, at time.Time) (procystorage.State, error) {
	return s.change(ctx, org, `UPDATE procy_storage_orgs SET measured_bytes = $2, measured_at = $3, reported_bytes = 0
		WHERE tenant_id = '_system' AND organization_id = $1`, bytes, at.UTC())
}

// AddReported implements procystorage.Store.
func (s *Store) AddReported(ctx context.Context, org tenant.ID, n int64) (procystorage.State, error) {
	return s.change(ctx, org, `UPDATE procy_storage_orgs SET reported_bytes = reported_bytes + $2
		WHERE tenant_id = '_system' AND organization_id = $1`, max(n, 0))
}

// SetFull implements procystorage.Store.
func (s *Store) SetFull(ctx context.Context, org tenant.ID, full bool, warned, fromWarned int) (ok bool, err error) {
	err = s.inSystem(ctx, func(tx *sqlx.Tx) error {
		r, err := tx.ExecContext(ctx, `UPDATE procy_storage_orgs SET is_full = $2, warned = $3
			WHERE tenant_id = '_system' AND organization_id = $1 AND warned = $4`, string(org), full, warned, fromWarned)
		if err != nil {
			return err
		}
		n, err := r.RowsAffected()
		ok = n > 0
		return err
	})
	return ok, err
}

// ScheduleDeletion implements procystorage.Store.
func (s *Store) ScheduleDeletion(ctx context.Context, org tenant.ID, after time.Time, reason string) (procystorage.State, error) {
	return s.change(ctx, org, `UPDATE procy_storage_orgs SET
		delete_after = CASE WHEN delete_after IS NULL OR delete_after > $2 THEN $2 ELSE delete_after END,
		delete_reason = CASE WHEN delete_reason = $4 THEN delete_reason ELSE $3 END
		WHERE tenant_id = '_system' AND organization_id = $1`, after.UTC(), reason, procystorage.ReasonOrganizationDeleted)
}

// CancelDeletion implements procystorage.Store.
func (s *Store) CancelDeletion(ctx context.Context, org tenant.ID, reasons []string) (ok bool, err error) {
	err = s.inSystem(ctx, func(tx *sqlx.Tx) error {
		r, err := tx.ExecContext(ctx, `UPDATE procy_storage_orgs SET delete_after = NULL, delete_reason = ''
			WHERE tenant_id = '_system' AND organization_id = $1 AND delete_after IS NOT NULL AND delete_reason = ANY($2)`,
			string(org), reasons)
		if err != nil {
			return err
		}
		n, err := r.RowsAffected()
		ok = n > 0
		return err
	})
	return ok, err
}

// Gone implements procystorage.Gone: org is in deleted_tenant_ids (migration 1550), which only the deletion of an
// organization writes.
func (s *Store) Gone(ctx context.Context, org tenant.ID) (gone bool, err error) {
	err = s.db.GetContext(ctx, &gone, "SELECT EXISTS (SELECT 1 FROM deleted_tenant_ids WHERE id = $1)", string(org))
	return gone, err
}

// Due implements procystorage.Store.
func (s *Store) Due(ctx context.Context, now time.Time) ([]procystorage.State, error) {
	return s.list(ctx, " AND delete_after IS NOT NULL AND delete_after <= $1 ORDER BY delete_after", now.UTC())
}

// Deleted implements procystorage.Store.
func (s *Store) Deleted(ctx context.Context, org tenant.ID, at time.Time) (ok bool, err error) {
	err = s.inSystem(ctx, func(tx *sqlx.Tx) error {
		r, err := tx.ExecContext(ctx, `UPDATE procy_storage_orgs SET measured_bytes = 0, measured_at = $2, reported_bytes = 0,
			is_full = false, warned = 0, delete_after = NULL, delete_reason = '', deleted_at = $2
			WHERE tenant_id = '_system' AND organization_id = $1 AND delete_after IS NOT NULL AND delete_after <= $2`,
			string(org), at.UTC())
		if err != nil {
			return err
		}
		n, err := r.RowsAffected()
		ok = n > 0
		return err
	})
	return ok, err
}

// LogDone implements procystorage.Store.
func (s *Store) LogDone(ctx context.Context, name string) (done bool, err error) {
	err = s.inSystem(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &done, "SELECT EXISTS (SELECT 1 FROM procy_storage_logs WHERE tenant_id = '_system' AND name = $1)", name)
	})
	return done, err
}

// MarkLog implements procystorage.Store.
func (s *Store) MarkLog(ctx context.Context, name string, at time.Time) error {
	return s.inSystem(ctx, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO procy_storage_logs (name, ingested_at) VALUES ($1, $2) ON CONFLICT DO NOTHING", name, at.UTC())
		return err
	})
}

// PruneLogs implements procystorage.Store.
func (s *Store) PruneLogs(ctx context.Context, before time.Time) error {
	return s.inSystem(ctx, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM procy_storage_logs WHERE tenant_id = '_system' AND ingested_at < $1", before.UTC())
		return err
	})
}
