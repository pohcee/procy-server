package directconn

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore keeps the settings in clients.db (standalone servers; migration clients/027). It doesn't close the
// database.
type SQLiteStore struct {
	db *sqlx.DB
}

var _ Store = (*SQLiteStore)(nil)

// NewSQLiteStore stores in db, an opened and migrated clients.db.
func NewSQLiteStore(db *sqlx.DB) *SQLiteStore { return &SQLiteStore{db: db} }

// Row is a setting as both databases have it.
type Row struct {
	Setting   []byte    `db:"setting"`
	UpdatedAt time.Time `db:"updated_at"`
	UpdatedBy string    `db:"updated_by"`
}

// Decode returns the row's setting.
func (r Row) Decode() (Setting, error) {
	s := Setting{}
	if err := json.Unmarshal(r.Setting, &s); err != nil {
		return Setting{}, fmt.Errorf("direct connections: the stored setting: %w", err)
	}
	s.UpdatedAt, s.UpdatedBy = r.UpdatedAt.UTC(), r.UpdatedBy
	return s, nil
}

// Get implements Store.
func (s *SQLiteStore) Get(ctx context.Context) (Setting, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return Setting{}, fmt.Errorf("direct connections: %w", err)
	}
	var r Row
	err = s.db.GetContext(ctx, &r, "SELECT setting, updated_at, updated_by FROM direct_connections WHERE tenant_id = ?", string(tid))
	if errors.Is(err, sql.ErrNoRows) {
		return Setting{}, nil
	}
	if err != nil {
		return Setting{}, fmt.Errorf("direct connections: %w", err)
	}
	return r.Decode()
}

// Set implements Store.
func (s *SQLiteStore) Set(ctx context.Context, st Setting, by string) (Setting, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return Setting{}, fmt.Errorf("direct connections: %w", err)
	}
	b, err := json.Marshal(st)
	if err != nil {
		return Setting{}, err
	}
	st.UpdatedAt, st.UpdatedBy = time.Now().UTC().Truncate(time.Millisecond), by
	if _, err := s.db.ExecContext(ctx, `INSERT INTO direct_connections (tenant_id, setting, updated_at, updated_by) VALUES (?, ?, ?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET setting = excluded.setting, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		string(tid), string(b), st.UpdatedAt, by); err != nil {
		return Setting{}, fmt.Errorf("direct connections: %w", err)
	}
	return st, nil
}
