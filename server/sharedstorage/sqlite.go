package sharedstorage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore is the Store in the clients database (migration clients/020_shared_storage).
type SQLiteStore struct {
	db  *sqlx.DB
	log *logger.Logger
}

var _ Store = (*SQLiteStore)(nil)

// NewSQLiteStore returns a store on an opened, migrated clients database.
func NewSQLiteStore(db *sqlx.DB, l *logger.Logger) *SQLiteStore {
	return &SQLiteStore{db: db, log: l}
}

func tenantOf(ctx context.Context) (tenant.ID, error) {
	id, err := tenant.FromContext(ctx)
	if err != nil || id == "" {
		return "", ErrNoTenant
	}
	return id, nil
}

// Columns of the tables, for the stores.
const (
	SettingsColumns = `enabled, name, place, location_id, folder, off_since, created_at, created_by, updated_at, updated_by`
	RuleColumns     = `id, group_name, folder, access`
	SessionColumns  = `id, username, computer, mount, read_only, asked_read_only, capabilities, bytes_written, bytes_read, opened_at, seen_at, ended_at, ended_by`
)

// UTCSettings returns s with its times in UTC.
func UTCSettings(s Settings) Settings {
	s.CreatedAt, s.UpdatedAt = s.CreatedAt.UTC(), s.UpdatedAt.UTC()
	if s.OffSince != nil {
		t := s.OffSince.UTC()
		s.OffSince = &t
	}
	return s
}

// UTCSession returns s with its times in UTC.
func UTCSession(s Session) Session {
	s.OpenedAt, s.SeenAt = s.OpenedAt.UTC(), s.SeenAt.UTC()
	if s.EndedAt != nil {
		t := s.EndedAt.UTC()
		s.EndedAt = &t
	}
	return s
}

func (s *SQLiteStore) GetSettings(ctx context.Context) (*Settings, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var out Settings
	err = s.db.GetContext(ctx, &out, "SELECT tenant_id, "+SettingsColumns+" FROM shared_storage WHERE tenant_id = ?", tid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out = UTCSettings(out)
	return &out, nil
}

func (s *SQLiteStore) SaveSettings(ctx context.Context, in *Settings) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	v := UTCSettings(*in)
	v.TenantID = tid
	_, err = s.db.NamedExecContext(ctx, `INSERT INTO shared_storage (tenant_id, `+SettingsColumns+`) VALUES (:tenant_id,
		:enabled, :name, :place, :location_id, :folder, :off_since, :created_at, :created_by, :updated_at, :updated_by)
		ON CONFLICT (tenant_id) DO UPDATE SET enabled = excluded.enabled, name = excluded.name, place = excluded.place,
		location_id = excluded.location_id, folder = excluded.folder, off_since = excluded.off_since,
		updated_at = excluded.updated_at, updated_by = excluded.updated_by`, v)
	return err
}

func (s *SQLiteStore) ListRules(ctx context.Context) ([]Rule, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	out := []Rule{}
	err = s.db.SelectContext(ctx, &out, "SELECT "+RuleColumns+" FROM shared_storage_rules WHERE tenant_id = ? ORDER BY group_name, folder", tid)
	return out, err
}

func (s *SQLiteStore) ReplaceRules(ctx context.Context, rules []Rule) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	return sqlite.InTx(ctx, s.db, "replace shared storage rules", s.log, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM shared_storage_rules WHERE tenant_id = ?", tid); err != nil {
			return err
		}
		for i := range rules {
			if rules[i].ID == "" {
				rules[i].ID = uuid.NewString()
			}
			r := rules[i]
			if _, err := tx.ExecContext(ctx, "INSERT INTO shared_storage_rules (tenant_id, "+RuleColumns+") VALUES (?, ?, ?, ?, ?)",
				tid, r.ID, r.Group, r.Folder, r.Access); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *SQLiteStore) InsertSession(ctx context.Context, in *Session) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	v := UTCSession(*in)
	v.TenantID = tid
	if v.ID == "" {
		v.ID = uuid.NewString()
	}
	if _, err := s.db.NamedExecContext(ctx, `INSERT INTO shared_storage_sessions (tenant_id, `+SessionColumns+`) VALUES
		(:tenant_id, :id, :username, :computer, :mount, :read_only, :asked_read_only, :capabilities, :bytes_written, :bytes_read, :opened_at, :seen_at,
		:ended_at, :ended_by)`, v); err != nil {
		return err
	}
	*in = v
	return nil
}

func (s *SQLiteStore) GetSession(ctx context.Context, id string) (*Session, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var out Session
	err = s.db.GetContext(ctx, &out, "SELECT tenant_id, "+SessionColumns+" FROM shared_storage_sessions WHERE tenant_id = ? AND id = ?", tid, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out = UTCSession(out)
	return &out, nil
}

func (s *SQLiteStore) TouchSession(ctx context.Context, id string, written, read int64, at time.Time) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE shared_storage_sessions SET bytes_written = max(bytes_written, ?),
		bytes_read = max(bytes_read, ?), seen_at = ? WHERE tenant_id = ? AND id = ? AND ended_at IS NULL`,
		written, read, at.UTC(), tid, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *SQLiteStore) SetSessionReadOnly(ctx context.Context, id string, readOnly bool) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE shared_storage_sessions SET read_only = ?
		WHERE tenant_id = ? AND id = ? AND ended_at IS NULL`, readOnly, tid, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *SQLiteStore) EndSession(ctx context.Context, id, by string, at time.Time) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE shared_storage_sessions SET ended_at = ?, ended_by = ?
		WHERE tenant_id = ? AND id = ? AND ended_at IS NULL`, at.UTC(), by, tid, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *SQLiteStore) ListSessions(ctx context.Context, username string, since time.Time) ([]Session, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	out := []Session{}
	err = s.db.SelectContext(ctx, &out, `SELECT tenant_id, `+SessionColumns+` FROM shared_storage_sessions
		WHERE tenant_id = ? AND (? = '' OR username = ?) AND seen_at >= ? ORDER BY opened_at DESC, id`,
		tid, username, username, since.UTC())
	for i := range out {
		out[i] = UTCSession(out[i])
	}
	return out, err
}

func (s *SQLiteStore) PruneSessions(ctx context.Context, before time.Time) (int64, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, "DELETE FROM shared_storage_sessions WHERE tenant_id = ? AND seen_at < ?", tid, before.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
