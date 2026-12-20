package publicports

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore keeps the settings in clients.db (standalone servers; migration clients/008). It doesn't close the
// database.
type SQLiteStore struct {
	db *sqlx.DB
}

var _ Store = (*SQLiteStore)(nil)

// NewSQLiteStore stores in db, an opened and migrated clients.db.
func NewSQLiteStore(db *sqlx.DB) *SQLiteStore {
	return &SQLiteStore{db: db}
}

type settingRow struct {
	Mode      string    `db:"mode"`
	UpdatedAt time.Time `db:"updated_at"`
	UpdatedBy string    `db:"updated_by"`
}

func (r settingRow) setting() (Setting, error) {
	m, err := ParseMode(r.Mode)
	if err != nil {
		return Setting{}, fmt.Errorf("public ports: stored %w", err)
	}
	return Setting{Mode: m, UpdatedAt: r.UpdatedAt.UTC(), UpdatedBy: r.UpdatedBy}, nil
}

// Get implements Store.
func (s *SQLiteStore) Get(ctx context.Context) (Setting, bool, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return Setting{}, false, fmt.Errorf("public ports: %w", err)
	}
	var r settingRow
	err = s.db.GetContext(ctx, &r, "SELECT mode, updated_at, updated_by FROM public_ports WHERE tenant_id = ?", string(tid))
	if errors.Is(err, sql.ErrNoRows) {
		return Setting{}, false, nil
	}
	if err != nil {
		return Setting{}, false, fmt.Errorf("public ports: %w", err)
	}
	st, err := r.setting()
	return st, err == nil, err
}

// Set implements Store.
func (s *SQLiteStore) Set(ctx context.Context, mode Mode, by string) (Setting, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return Setting{}, fmt.Errorf("public ports: %w", err)
	}
	if _, err := ParseMode(string(mode)); err != nil {
		return Setting{}, err
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO public_ports (tenant_id, mode, updated_at, updated_by) VALUES (?, ?, ?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET mode = excluded.mode, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		string(tid), string(mode), now, by); err != nil {
		return Setting{}, fmt.Errorf("public ports: %w", err)
	}
	return Setting{Mode: mode, UpdatedAt: now, UpdatedBy: by}, nil
}

// Init implements Store.
func (s *SQLiteStore) Init(ctx context.Context, tid tenant.ID, mode Mode) error {
	if tid == "" {
		return fmt.Errorf("public ports: %w", tenant.ErrMissing)
	}
	if _, err := ParseMode(string(mode)); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO public_ports (tenant_id, mode, updated_at, updated_by) VALUES (?, ?, ?, '')
		ON CONFLICT (tenant_id) DO NOTHING`, string(tid), string(mode), time.Now().UTC().Truncate(time.Millisecond)); err != nil {
		return fmt.Errorf("public ports: %w", err)
	}
	return nil
}
