package features

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore keeps the switches and requests in clients.db (standalone servers; migration clients/019). A standalone
// server has no operators, so they stay empty there; the store is the same as on Postgres. It doesn't close the
// database.
type SQLiteStore struct {
	db *sqlx.DB
}

var _ Store = (*SQLiteStore)(nil)

// NewSQLiteStore stores in db, an opened and migrated clients.db.
func NewSQLiteStore(db *sqlx.DB) *SQLiteStore { return &SQLiteStore{db: db} }

const requestColumns = "tenant_id, id, key, status, message, answer, created_at, created_by, decided_at, decided_by"

func tenantOf(ctx context.Context) (string, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return "", fmt.Errorf("features: %w", err)
	}
	return string(tid), nil
}

func utc(rs []Request) []Request {
	for i := range rs {
		rs[i].CreatedAt = rs[i].CreatedAt.UTC()
		if rs[i].DecidedAt != nil {
			t := rs[i].DecidedAt.UTC()
			rs[i].DecidedAt = &t
		}
	}
	return rs
}

// Switches implements Store.
func (s *SQLiteStore) Switches(ctx context.Context) ([]Switch, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var out []Switch
	if err := s.db.SelectContext(ctx, &out, `SELECT key, enabled, limit_bytes, changed_at, changed_by
		FROM organization_features WHERE tenant_id = ? ORDER BY key`, tid); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].ChangedAt = out[i].ChangedAt.UTC()
	}
	return out, nil
}

// PutSwitch implements Store.
func (s *SQLiteStore) PutSwitch(ctx context.Context, sw Switch) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO organization_features (tenant_id, key, enabled, limit_bytes, changed_at, changed_by)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (tenant_id, key) DO UPDATE SET enabled = excluded.enabled,
			limit_bytes = excluded.limit_bytes, changed_at = excluded.changed_at, changed_by = excluded.changed_by`,
		tid, string(sw.Key), sw.Enabled, sw.LimitBytes, sw.ChangedAt.UTC(), sw.ChangedBy)
	return err
}

// Requests implements Store.
func (s *SQLiteStore) Requests(ctx context.Context) ([]Request, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var out []Request
	if err := s.db.SelectContext(ctx, &out, "SELECT "+requestColumns+
		" FROM feature_requests WHERE tenant_id = ? ORDER BY created_at DESC, rowid DESC", tid); err != nil {
		return nil, err
	}
	return utc(out), nil
}

// AddRequest implements Store.
func (s *SQLiteStore) AddRequest(ctx context.Context, r Request) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var n int
	if err := tx.GetContext(ctx, &n, "SELECT count(*) FROM feature_requests WHERE tenant_id = ? AND key = ? AND status = ?",
		tid, string(r.Key), StatusOpen); err != nil {
		return err
	}
	if n > 0 {
		return ErrRequestOpen
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO feature_requests (tenant_id, id, key, status, message, answer, created_at, created_by)
		VALUES (?, ?, ?, ?, ?, '', ?, ?)`, tid, r.ID, string(r.Key), StatusOpen, r.Message, r.CreatedAt.UTC(), r.CreatedBy); err != nil {
		return err
	}
	return tx.Commit()
}

// CloseRequest implements Store.
func (s *SQLiteStore) CloseRequest(ctx context.Context, key Key, id, status, answer, by string, at time.Time) (*Request, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var r Request
	err = tx.GetContext(ctx, &r, "SELECT "+requestColumns+
		" FROM feature_requests WHERE tenant_id = ? AND key = ? AND status = ? AND (? = '' OR id = ?)",
		tid, string(key), StatusOpen, id, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	at = at.UTC()
	if _, err := tx.ExecContext(ctx, `UPDATE feature_requests SET status = ?, answer = ?, decided_at = ?, decided_by = ?
		WHERE tenant_id = ? AND id = ?`, status, answer, at, by, tid, r.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	r.Status, r.Answer, r.DecidedAt, r.DecidedBy = status, answer, &at, by
	return &utc([]Request{r})[0], nil
}

// AllRequests implements Store.
func (s *SQLiteStore) AllRequests(ctx context.Context, status string) ([]Request, error) {
	var out []Request
	if err := s.db.SelectContext(ctx, &out, "SELECT "+requestColumns+
		" FROM feature_requests WHERE (? = '' OR status = ?) AND substr(tenant_id, 1, 1) <> '_' ORDER BY created_at, tenant_id, id",
		status, status); err != nil {
		return nil, err
	}
	return utc(out), nil
}

// HasOperators implements Store: a standalone server has none.
func (s *SQLiteStore) HasOperators(context.Context) (bool, error) { return false, nil }
