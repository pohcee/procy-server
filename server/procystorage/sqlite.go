package procystorage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore is the Store in the clients database (migration clients/021_procy_storage).
type SQLiteStore struct {
	db *sqlx.DB
}

var _ Store = (*SQLiteStore)(nil)

// NewSQLiteStore returns a store on an opened, migrated clients database.
func NewSQLiteStore(db *sqlx.DB) *SQLiteStore { return &SQLiteStore{db: db} }

// Columns of procy_storage_orgs, the same in SQLite and Postgres.
const Columns = `organization_id, measured_bytes, measured_at, reported_bytes, is_full, warned, delete_after,
	delete_reason, deleted_at`

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// UTC returns s with its times in UTC.
func UTC(s State) State {
	s.MeasuredAt, s.DeleteAfter, s.DeletedAt = utc(s.MeasuredAt), utc(s.DeleteAfter), utc(s.DeletedAt)
	return s
}

func (s *SQLiteStore) get(ctx context.Context, q sqlx.QueryerContext, org tenant.ID) (State, error) {
	var st State
	err := sqlx.GetContext(ctx, q, &st, "SELECT "+Columns+" FROM procy_storage_orgs WHERE organization_id = ?", string(org))
	if errors.Is(err, sql.ErrNoRows) {
		return State{Org: org}, nil
	}
	return UTC(st), err
}

// Get implements Store.
func (s *SQLiteStore) Get(ctx context.Context, org tenant.ID) (State, error) {
	return s.get(ctx, s.db, org)
}

// List implements Store.
func (s *SQLiteStore) List(ctx context.Context) ([]State, error) {
	var out []State
	if err := s.db.SelectContext(ctx, &out, "SELECT "+Columns+" FROM procy_storage_orgs ORDER BY organization_id"); err != nil {
		return nil, err
	}
	for i := range out {
		out[i] = UTC(out[i])
	}
	return out, nil
}

func (s *SQLiteStore) change(ctx context.Context, org tenant.ID, q string, args ...any) (State, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return State{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "INSERT INTO procy_storage_orgs (organization_id) VALUES (?) ON CONFLICT DO NOTHING", string(org)); err != nil {
		return State{}, err
	}
	if _, err := tx.ExecContext(ctx, q, append(args, string(org))...); err != nil {
		return State{}, err
	}
	st, err := s.get(ctx, tx, org)
	if err != nil {
		return State{}, err
	}
	return st, tx.Commit()
}

// Measured implements Store.
func (s *SQLiteStore) Measured(ctx context.Context, org tenant.ID, bytes int64, at time.Time) (State, error) {
	return s.change(ctx, org, "UPDATE procy_storage_orgs SET measured_bytes = ?, measured_at = ?, reported_bytes = 0 WHERE organization_id = ?",
		bytes, at.UTC())
}

// AddReported implements Store.
func (s *SQLiteStore) AddReported(ctx context.Context, org tenant.ID, n int64) (State, error) {
	return s.change(ctx, org, "UPDATE procy_storage_orgs SET reported_bytes = reported_bytes + ? WHERE organization_id = ?", max(n, 0))
}

// SetFull implements Store.
func (s *SQLiteStore) SetFull(ctx context.Context, org tenant.ID, full bool, warned, fromWarned int) (bool, error) {
	r, err := s.db.ExecContext(ctx, "UPDATE procy_storage_orgs SET is_full = ?, warned = ? WHERE organization_id = ? AND warned = ?",
		full, warned, string(org), fromWarned)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}

// ScheduleDeletion implements Store.
func (s *SQLiteStore) ScheduleDeletion(ctx context.Context, org tenant.ID, after time.Time, reason string) (State, error) {
	return s.change(ctx, org, `UPDATE procy_storage_orgs SET
		delete_after = CASE WHEN delete_after IS NULL OR delete_after > ?1 THEN ?1 ELSE delete_after END,
		delete_reason = CASE WHEN delete_reason = ?3 THEN delete_reason ELSE ?2 END
		WHERE organization_id = ?4`, after.UTC(), reason, ReasonOrganizationDeleted)
}

// CancelDeletion implements Store.
func (s *SQLiteStore) CancelDeletion(ctx context.Context, org tenant.ID, reasons []string) (bool, error) {
	if len(reasons) == 0 {
		return false, nil
	}
	q, args, err := sqlx.In(`UPDATE procy_storage_orgs SET delete_after = NULL, delete_reason = ''
		WHERE organization_id = ? AND delete_after IS NOT NULL AND delete_reason IN (?)`, string(org), reasons)
	if err != nil {
		return false, err
	}
	r, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}

// Due implements Store.
func (s *SQLiteStore) Due(ctx context.Context, now time.Time) ([]State, error) {
	var out []State
	if err := s.db.SelectContext(ctx, &out, "SELECT "+Columns+` FROM procy_storage_orgs
		WHERE delete_after IS NOT NULL AND delete_after <= ? ORDER BY delete_after`, now.UTC()); err != nil {
		return nil, err
	}
	for i := range out {
		out[i] = UTC(out[i])
	}
	return out, nil
}

// Deleted implements Store.
func (s *SQLiteStore) Deleted(ctx context.Context, org tenant.ID, at time.Time) (bool, error) {
	r, err := s.db.ExecContext(ctx, `UPDATE procy_storage_orgs SET measured_bytes = 0, measured_at = ?1, reported_bytes = 0,
		is_full = 0, warned = 0, delete_after = NULL, delete_reason = '', deleted_at = ?1
		WHERE organization_id = ?2 AND delete_after IS NOT NULL AND delete_after <= ?1`, at.UTC(), string(org))
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}

// LogDone implements Store.
func (s *SQLiteStore) LogDone(ctx context.Context, name string) (bool, error) {
	var n int
	err := s.db.GetContext(ctx, &n, "SELECT count(*) FROM procy_storage_logs WHERE name = ?", name)
	return n > 0, err
}

// MarkLog implements Store.
func (s *SQLiteStore) MarkLog(ctx context.Context, name string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO procy_storage_logs (name, ingested_at) VALUES (?, ?) ON CONFLICT DO NOTHING", name, at.UTC())
	return err
}

// PruneLogs implements Store.
func (s *SQLiteStore) PruneLogs(ctx context.Context, before time.Time) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM procy_storage_logs WHERE ingested_at < ?", before.UTC())
	return err
}
