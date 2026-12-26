// Package sharedstorage is the Postgres storage of shared storage (tables shared_storage, shared_storage_rules and
// shared_storage_sessions, migration 2620): a sharedstorage.Store of the application role, in transactions of the
// tenant of its context (row-level security).
package sharedstorage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/sharedstorage"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/tenant"
)

// Store is a sharedstorage.Store on the tables of migration 2620.
type Store struct {
	db *sqlx.DB
}

var _ sharedstorage.Store = (*Store)(nil)

// NewStore returns a store on db (the application role, migrated).
func NewStore(db *sqlx.DB) *Store {
	return &Store{db: db}
}

func (s *Store) inTenant(ctx context.Context, fn func(tx *sqlx.Tx, tid tenant.ID) error) error {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return fmt.Errorf("shared storage: %w", err)
	}
	return postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error { return fn(tx, tid) })
}

func (s *Store) GetSettings(ctx context.Context) (*sharedstorage.Settings, error) {
	var out *sharedstorage.Settings
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		var v sharedstorage.Settings
		err := tx.GetContext(ctx, &v, "SELECT tenant_id, "+sharedstorage.SettingsColumns+" FROM shared_storage WHERE tenant_id = $1", string(tid))
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		v = sharedstorage.UTCSettings(v)
		out = &v
		return nil
	})
	return out, err
}

func (s *Store) SaveSettings(ctx context.Context, in *sharedstorage.Settings) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		v := sharedstorage.UTCSettings(*in)
		v.TenantID = tid
		_, err := tx.NamedExecContext(ctx, `INSERT INTO shared_storage (tenant_id, `+sharedstorage.SettingsColumns+`)
			VALUES (:tenant_id, :enabled, :name, :place, :location_id, :folder, :off_since, :created_at, :created_by,
			:updated_at, :updated_by)
			ON CONFLICT (tenant_id) DO UPDATE SET enabled = excluded.enabled, name = excluded.name, place = excluded.place,
			location_id = excluded.location_id, folder = excluded.folder, off_since = excluded.off_since,
			updated_at = excluded.updated_at, updated_by = excluded.updated_by`, v)
		return err
	})
}

func (s *Store) ListRules(ctx context.Context) ([]sharedstorage.Rule, error) {
	out := []sharedstorage.Rule{}
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		out = out[:0]
		return tx.SelectContext(ctx, &out, "SELECT "+sharedstorage.RuleColumns+
			` FROM shared_storage_rules WHERE tenant_id = $1 ORDER BY group_name COLLATE "C", folder COLLATE "C"`, string(tid))
	})
	return out, err
}

func (s *Store) ReplaceRules(ctx context.Context, rules []sharedstorage.Rule) error {
	for i := range rules {
		if rules[i].ID == "" {
			rules[i].ID = uuid.NewString()
		}
	}
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM shared_storage_rules WHERE tenant_id = $1", string(tid)); err != nil {
			return err
		}
		for _, r := range rules {
			if _, err := tx.ExecContext(ctx, "INSERT INTO shared_storage_rules (tenant_id, "+sharedstorage.RuleColumns+
				") VALUES ($1, $2, $3, $4, $5)", string(tid), r.ID, r.Group, r.Folder, string(r.Access)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) InsertSession(ctx context.Context, in *sharedstorage.Session) error {
	v := sharedstorage.UTCSession(*in)
	if v.ID == "" {
		v.ID = uuid.NewString()
	}
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		v.TenantID = tid
		_, err := tx.NamedExecContext(ctx, `INSERT INTO shared_storage_sessions (tenant_id, `+sharedstorage.SessionColumns+`)
			VALUES (:tenant_id, :id, :username, :computer, :mount, :read_only, :asked_read_only, :capabilities, :bytes_written, :bytes_read, :opened_at,
			:seen_at, :ended_at, :ended_by)`, v)
		return err
	})
	if err != nil {
		return err
	}
	*in = v
	return nil
}

func (s *Store) GetSession(ctx context.Context, id string) (*sharedstorage.Session, error) {
	var out *sharedstorage.Session
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		var v sharedstorage.Session
		err := tx.GetContext(ctx, &v, "SELECT tenant_id, "+sharedstorage.SessionColumns+
			" FROM shared_storage_sessions WHERE tenant_id = $1 AND id = $2", string(tid), id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		v = sharedstorage.UTCSession(v)
		out = &v
		return nil
	})
	return out, err
}

func (s *Store) exec(ctx context.Context, query string, args ...any) (int64, error) {
	var n int64
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		res, err := tx.ExecContext(ctx, query, append([]any{string(tid)}, args...)...)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

func (s *Store) TouchSession(ctx context.Context, id string, written, read int64, at time.Time) (bool, error) {
	n, err := s.exec(ctx, `UPDATE shared_storage_sessions SET bytes_written = greatest(bytes_written, $3),
		bytes_read = greatest(bytes_read, $4), seen_at = $5 WHERE tenant_id = $1 AND id = $2 AND ended_at IS NULL`,
		id, written, read, at.UTC())
	return n > 0, err
}

func (s *Store) SetSessionReadOnly(ctx context.Context, id string, readOnly bool) (bool, error) {
	n, err := s.exec(ctx, `UPDATE shared_storage_sessions SET read_only = $3
		WHERE tenant_id = $1 AND id = $2 AND ended_at IS NULL`, id, readOnly)
	return n > 0, err
}

func (s *Store) EndSession(ctx context.Context, id, by string, at time.Time) (bool, error) {
	n, err := s.exec(ctx, `UPDATE shared_storage_sessions SET ended_at = $3, ended_by = $4
		WHERE tenant_id = $1 AND id = $2 AND ended_at IS NULL`, id, at.UTC(), by)
	return n > 0, err
}

func (s *Store) ListSessions(ctx context.Context, username string, since time.Time) ([]sharedstorage.Session, error) {
	out := []sharedstorage.Session{}
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		out = out[:0]
		return tx.SelectContext(ctx, &out, `SELECT tenant_id, `+sharedstorage.SessionColumns+` FROM shared_storage_sessions
			WHERE tenant_id = $1 AND ($2 = '' OR username = $2) AND seen_at >= $3 ORDER BY opened_at DESC, id COLLATE "C"`,
			string(tid), username, since.UTC())
	})
	for i := range out {
		out[i] = sharedstorage.UTCSession(out[i])
	}
	return out, err
}

func (s *Store) PruneSessions(ctx context.Context, before time.Time) (int64, error) {
	return s.exec(ctx, "DELETE FROM shared_storage_sessions WHERE tenant_id = $1 AND seen_at < $2", before.UTC())
}
