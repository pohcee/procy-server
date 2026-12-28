package deviceprofiles

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore is the Store in the clients database (migration clients/023_device_profiles).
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
	if err != nil {
		return "", fmt.Errorf("device profiles: %w", err)
	}
	return id, nil
}

// write runs fn in a transaction that begins with a write (sqlite.InTx), so what fn reads doesn't change until its end.
func (s *SQLiteStore) write(ctx context.Context, label string, fn func(tx *sqlx.Tx, tid tenant.ID) error) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	return sqlite.InTx(ctx, s.db, label, s.log, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM device_profiles WHERE tenant_id = ? AND id = ''", tid); err != nil {
			return err
		}
		return fn(tx, tid)
	})
}

func (s *SQLiteStore) list(ctx context.Context, where string, args ...any) ([]Profile, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	args = append([]any{tid}, args...)
	var rows []ProfileRow
	if err := s.db.SelectContext(ctx, &rows, "SELECT "+ProfileColumns+" FROM device_profiles WHERE tenant_id = ?"+where+
		" ORDER BY position, id", args...); err != nil {
		return nil, err
	}
	var targets []Target
	if err := s.db.SelectContext(ctx, &targets, "SELECT profile_id, kind, id FROM device_profile_targets WHERE tenant_id = ?", tid); err != nil {
		return nil, err
	}
	return FromRows(rows, targets)
}

func (s *SQLiteStore) List(ctx context.Context) ([]Profile, error) { return s.list(ctx, "") }

func (s *SQLiteStore) Get(ctx context.Context, id string) (*Profile, error) {
	list, err := s.list(ctx, " AND id = ?", id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func nameTaken(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrNameTaken
	}
	return err
}

func writeTargets(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, p *Profile) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM device_profile_targets WHERE tenant_id = ? AND profile_id = ?", tid, p.ID); err != nil {
		return err
	}
	add := func(kind string, ids []string) error {
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, "INSERT INTO device_profile_targets (tenant_id, profile_id, kind, id) VALUES (?, ?, ?, ?)",
				tid, p.ID, kind, id); err != nil {
				return err
			}
		}
		return nil
	}
	if err := add(TargetGroup, p.ClientGroupIDs); err != nil {
		return err
	}
	return add(TargetClient, p.ClientIDs)
}

func (s *SQLiteStore) Insert(ctx context.Context, p *Profile) error {
	in := *p
	if err := in.Validate(); err != nil {
		return err
	}
	in.ID = uuid.NewString()
	err := s.write(ctx, "insert device profile", func(tx *sqlx.Tx, tid tenant.ID) error {
		var has struct {
			N    int `db:"n"`
			Last int `db:"last"`
		}
		if err := tx.GetContext(ctx, &has, "SELECT count(*) AS n, coalesce(max(position), 0) AS last FROM device_profiles WHERE tenant_id = ?", tid); err != nil {
			return err
		}
		if has.N >= MaxProfiles {
			return ErrTooMany
		}
		in.Position = has.Last + 1
		r := ToRow(&in)
		if _, err := tx.ExecContext(ctx, "INSERT INTO device_profiles (tenant_id, "+ProfileColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			tid, r.ID, r.Name, r.Description, r.Position, r.Settings, r.Tunnels, r.Storage, r.CreatedAt, r.CreatedBy, r.UpdatedAt, r.UpdatedBy); err != nil {
			return nameTaken(err)
		}
		return writeTargets(ctx, tx, tid, &in)
	})
	if err != nil {
		return err
	}
	*p = in
	return nil
}

func (s *SQLiteStore) Update(ctx context.Context, p *Profile) (bool, error) {
	in := *p
	if err := in.Validate(); err != nil {
		return false, err
	}
	found := false
	err := s.write(ctx, "update device profile", func(tx *sqlx.Tx, tid tenant.ID) error {
		r := ToRow(&in)
		res, err := tx.ExecContext(ctx, `UPDATE device_profiles SET name = ?, description = ?, settings = ?, tunnels = ?, storage = ?, updated_at = ?,
			updated_by = ? WHERE tenant_id = ? AND id = ?`, r.Name, r.Description, r.Settings, r.Tunnels, r.Storage, r.UpdatedAt, r.UpdatedBy, tid, r.ID)
		if err != nil {
			return nameTaken(err)
		}
		n, err := res.RowsAffected()
		if found = n > 0; err != nil || !found {
			return err
		}
		return writeTargets(ctx, tx, tid, &in)
	})
	if err != nil {
		return false, err
	}
	if found {
		*p = in
	}
	return found, nil
}

func (s *SQLiteStore) Delete(ctx context.Context, id string) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, "DELETE FROM device_profiles WHERE tenant_id = ? AND id = ?", tid, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *SQLiteStore) SetOrder(ctx context.Context, ids []string) error {
	return s.write(ctx, "order device profiles", func(tx *sqlx.Tx, tid tenant.ID) error {
		var have []string
		if err := tx.SelectContext(ctx, &have, "SELECT id FROM device_profiles WHERE tenant_id = ?", tid); err != nil {
			return err
		}
		if !SameSet(have, ids) {
			return ErrOrder
		}
		for i, id := range ids {
			if _, err := tx.ExecContext(ctx, "UPDATE device_profiles SET position = ? WHERE tenant_id = ? AND id = ?", i+1, tid, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *SQLiteStore) ForgetGroup(ctx context.Context, groupID string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM device_profile_targets WHERE tenant_id = ? AND kind = 'group' AND id = ?", tid, groupID)
	return err
}

const ownColumns = "client_id, settings, updated_at, updated_by"

func (s *SQLiteStore) selectOwn(ctx context.Context, where string, args ...any) ([]Own, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var rows []OwnRow
	if err := s.db.SelectContext(ctx, &rows, "SELECT "+ownColumns+" FROM device_settings WHERE tenant_id = ?"+where+" ORDER BY client_id",
		append([]any{tid}, args...)...); err != nil {
		return nil, err
	}
	return OwnFromRows(rows)
}

func (s *SQLiteStore) ListOwn(ctx context.Context) ([]Own, error) { return s.selectOwn(ctx, "") }

func (s *SQLiteStore) GetOwn(ctx context.Context, clientID string) (*Own, error) {
	list, err := s.selectOwn(ctx, " AND client_id = ?", clientID)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

const sqliteHasClient = "SELECT EXISTS (SELECT 1 FROM clients WHERE tenant_id = ? AND id = ?)"

func (s *SQLiteStore) SaveOwn(ctx context.Context, o Own) (bool, error) {
	if err := ValidateSettings(&o.Settings); err != nil {
		return false, err
	}
	found := false
	err := s.write(ctx, "save device settings", func(tx *sqlx.Tx, tid tenant.ID) error {
		if err := tx.GetContext(ctx, &found, sqliteHasClient, tid, o.ClientID); err != nil || !found {
			return err
		}
		if o.Settings.Monitoring == nil {
			_, err := tx.ExecContext(ctx, "DELETE FROM device_settings WHERE tenant_id = ? AND client_id = ?", tid, o.ClientID)
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO device_settings (tenant_id, client_id, settings, updated_at, updated_by)
			VALUES (?, ?, ?, ?, ?) ON CONFLICT (tenant_id, client_id) DO UPDATE SET settings = excluded.settings,
			updated_at = excluded.updated_at, updated_by = excluded.updated_by`, tid, o.ClientID, SettingsJSON(o.Settings),
			o.UpdatedAt.UTC(), o.UpdatedBy)
		return err
	})
	return found, err
}

func (s *SQLiteStore) selectStatus(ctx context.Context, where string, args ...any) ([]Status, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var rows []StatusRow
	if err := s.db.SelectContext(ctx, &rows, "SELECT "+StatusColumns+" FROM device_settings_status WHERE tenant_id = ?"+where,
		append([]any{tid}, args...)...); err != nil {
		return nil, err
	}
	return StatusFromRows(rows)
}

func (s *SQLiteStore) ListStatus(ctx context.Context) ([]Status, error) {
	return s.selectStatus(ctx, "")
}

func (s *SQLiteStore) GetStatus(ctx context.Context, clientID string) (*Status, error) {
	list, err := s.selectStatus(ctx, " AND client_id = ?", clientID)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func (s *SQLiteStore) Claim(ctx context.Context, clientID, key, claim string, stale time.Time, force bool) (bool, error) {
	got := false
	err := s.write(ctx, "claim device settings", func(tx *sqlx.Tx, tid tenant.ID) error {
		got = false
		var there bool
		if err := tx.GetContext(ctx, &there, sqliteHasClient, tid, clientID); err != nil || !there {
			return err
		}
		var rows []StatusRow
		if err := tx.SelectContext(ctx, &rows, "SELECT "+StatusColumns+" FROM device_settings_status WHERE tenant_id = ? AND client_id = ?",
			tid, clientID); err != nil {
			return err
		}
		if len(rows) > 0 && !force && rows[0].Key == key && rows[0].Error == "" && (!rows[0].Pending || rows[0].SentAt.After(stale)) {
			return nil
		}
		got = true
		_, err := tx.ExecContext(ctx, `INSERT INTO device_settings_status (tenant_id, client_id, key, claim, sent_at, pending)
			VALUES (?, ?, ?, ?, ?, 1) ON CONFLICT (tenant_id, client_id) DO UPDATE SET key = excluded.key, claim = excluded.claim,
			sent_at = excluded.sent_at, pending = 1, error = ''`, tid, clientID, key, claim, time.Now().UTC())
		return err
	})
	return got && err == nil, err
}

func (s *SQLiteStore) Finish(ctx context.Context, clientID, claim string, reply *devicesettings.Reply, errText string) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	query, args := "UPDATE device_settings_status SET pending = 0, error = ?", []any{errText}
	if reply != nil {
		query += ", reply = ?, replied_at = ?"
		args = append(args, ReplyJSON(reply), time.Now().UTC())
	}
	res, err := s.db.ExecContext(ctx, query+" WHERE tenant_id = ? AND client_id = ? AND claim = ?", append(args, tid, clientID, claim)...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
