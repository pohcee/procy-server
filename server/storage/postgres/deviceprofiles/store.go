// Package deviceprofiles is the Postgres storage of device profiles, devices' own settings and what devices were sent
// (migration 2650), for the application role.
package deviceprofiles

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/tenant"
)

// Store is a deviceprofiles.Store, in transactions of the tenant of its context (row-level security).
type Store struct{ db *sqlx.DB }

var _ deviceprofiles.Store = (*Store)(nil)

// NewStore returns a store on db (the application role, migrated).
func NewStore(db *sqlx.DB) *Store { return &Store{db: db} }

func (s *Store) inTenant(ctx context.Context, fn func(tx *sqlx.Tx, tid string) error) error {
	tid, err := postgres.TenantOf(ctx)
	if err == nil {
		err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error { return fn(tx, string(tid)) })
	}
	var pe *pgconn.PgError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "device_profiles_name":
		return deviceprofiles.ErrNameTaken
	case errors.As(err, &pe) && pe.Code == "23503" && pe.ConstraintName == "device_profile_groups_group":
		return errors2.APIError{Message: "client_group_ids: a group doesn't exist any more", HTTPStatus: http.StatusBadRequest,
			ErrCode: "unknown_group"}
	case errors.As(err, &errors2.APIError{}):
		return err
	}
	return fmt.Errorf("device profiles: %w", err)
}

// lockAll makes changes of the list of profiles of an organization one at a time, until tx ends.
func lockAll(ctx context.Context, tx *sqlx.Tx, tid string) error {
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('device_profiles/' || $1, 0))", tid)
	return err
}

const targetsOf = `SELECT profile_id, 'group' AS kind, group_id AS id FROM device_profile_groups WHERE tenant_id = $1
	UNION ALL SELECT profile_id, 'client', client_id FROM device_profile_clients WHERE tenant_id = $1`

func (s *Store) list(ctx context.Context, where string, args ...any) (out []deviceprofiles.Profile, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid string) error {
		var rows []deviceprofiles.ProfileRow
		if err := tx.SelectContext(ctx, &rows, "SELECT "+deviceprofiles.ProfileColumns+" FROM device_profiles WHERE tenant_id = $1"+where+
			" ORDER BY position, id", append([]any{tid}, args...)...); err != nil {
			return err
		}
		var targets []deviceprofiles.Target
		if len(rows) > 0 {
			if err := tx.SelectContext(ctx, &targets, targetsOf, tid); err != nil {
				return err
			}
		}
		out, err = deviceprofiles.FromRows(rows, targets)
		return err
	})
	return out, err
}

func (s *Store) List(ctx context.Context) ([]deviceprofiles.Profile, error) { return s.list(ctx, "") }

func (s *Store) Get(ctx context.Context, id string) (*deviceprofiles.Profile, error) {
	list, err := s.list(ctx, " AND id = $2", id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func writeTargets(ctx context.Context, tx *sqlx.Tx, tid string, p *deviceprofiles.Profile) error {
	for _, t := range []string{"device_profile_groups", "device_profile_clients"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+t+" WHERE tenant_id = $1 AND profile_id = $2", tid, p.ID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_profile_groups (tenant_id, profile_id, group_id)
		SELECT $1, $2, unnest($3::text[])`, tid, p.ID, p.ClientGroupIDs); err != nil {
		return err
	}
	ids := slices.Clone(p.ClientIDs)
	slices.Sort(ids) // locked in one order everywhere
	for _, id := range ids {
		ok, err := postgres.LockClient(ctx, tx, tenant.ID(tid), id)
		if err != nil {
			return err
		}
		if !ok {
			return errors2.APIError{Message: "client_ids: no device " + id + " in this organization",
				HTTPStatus: http.StatusBadRequest, ErrCode: "unknown_client"}
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO device_profile_clients (tenant_id, profile_id, client_id)
		SELECT $1, $2, unnest($3::text[])`, tid, p.ID, ids)
	return err
}

func (s *Store) Insert(ctx context.Context, p *deviceprofiles.Profile) error {
	in := *p
	if err := in.Validate(); err != nil {
		return err
	}
	in.ID = uuid.NewString()
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid string) error {
		if err := lockAll(ctx, tx, tid); err != nil {
			return err
		}
		var has struct {
			N    int `db:"n"`
			Last int `db:"last"`
		}
		if err := tx.GetContext(ctx, &has, "SELECT count(*) AS n, coalesce(max(position), 0) AS last FROM device_profiles WHERE tenant_id = $1", tid); err != nil {
			return err
		}
		if has.N >= deviceprofiles.MaxProfiles {
			return deviceprofiles.ErrTooMany
		}
		in.Position = has.Last + 1
		r := deviceprofiles.ToRow(&in)
		if _, err := tx.ExecContext(ctx, "INSERT INTO device_profiles (tenant_id, "+deviceprofiles.ProfileColumns+
			") VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)",
			tid, r.ID, r.Name, r.Description, r.Position, r.Settings, r.Tunnels, r.Storage, r.CreatedAt, r.CreatedBy, r.UpdatedAt, r.UpdatedBy); err != nil {
			return err
		}
		return writeTargets(ctx, tx, tid, &in)
	})
	if err != nil {
		return err
	}
	*p = in
	return nil
}

func (s *Store) Update(ctx context.Context, p *deviceprofiles.Profile) (bool, error) {
	in := *p
	if err := in.Validate(); err != nil {
		return false, err
	}
	found := false
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid string) error {
		r := deviceprofiles.ToRow(&in)
		res, err := tx.ExecContext(ctx, `UPDATE device_profiles SET name = $3, description = $4, settings = $5, updated_at = $6,
			updated_by = $7, tunnels = $8, storage = $9 WHERE tenant_id = $1 AND id = $2`, tid, r.ID, r.Name, r.Description, r.Settings, r.UpdatedAt, r.UpdatedBy, r.Tunnels, r.Storage)
		if err != nil {
			return err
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

func (s *Store) Delete(ctx context.Context, id string) (found bool, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid string) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM device_profiles WHERE tenant_id = $1 AND id = $2", tid, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		found = n > 0
		return err
	})
	return found, err
}

func (s *Store) SetOrder(ctx context.Context, ids []string) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid string) error {
		if err := lockAll(ctx, tx, tid); err != nil {
			return err
		}
		var have []string
		if err := tx.SelectContext(ctx, &have, "SELECT id FROM device_profiles WHERE tenant_id = $1", tid); err != nil {
			return err
		}
		if !deviceprofiles.SameSet(have, ids) {
			return deviceprofiles.ErrOrder
		}
		_, err := tx.ExecContext(ctx, `UPDATE device_profiles p SET position = o.n FROM unnest($2::text[]) WITH ORDINALITY AS o (id, n)
			WHERE p.tenant_id = $1 AND p.id = o.id AND p.position <> o.n`, tid, ids)
		return err
	})
}

// ForgetGroup does nothing: a group's rows go with it (foreign key).
func (s *Store) ForgetGroup(context.Context, string) error { return nil }

func (s *Store) selectOwn(ctx context.Context, where string, args ...any) (out []deviceprofiles.Own, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid string) error {
		var rows []deviceprofiles.OwnRow
		if err := tx.SelectContext(ctx, &rows, `SELECT client_id, settings, updated_at, updated_by FROM device_settings
			WHERE tenant_id = $1`+where+` ORDER BY client_id COLLATE "C"`, append([]any{tid}, args...)...); err != nil {
			return err
		}
		out, err = deviceprofiles.OwnFromRows(rows)
		return err
	})
	return out, err
}

func (s *Store) ListOwn(ctx context.Context) ([]deviceprofiles.Own, error) {
	return s.selectOwn(ctx, "")
}

func (s *Store) GetOwn(ctx context.Context, clientID string) (*deviceprofiles.Own, error) {
	list, err := s.selectOwn(ctx, " AND client_id = $2", clientID)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func (s *Store) SaveOwn(ctx context.Context, o deviceprofiles.Own) (found bool, err error) {
	if err := deviceprofiles.ValidateSettings(&o.Settings); err != nil {
		return false, err
	}
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid string) (err error) {
		if found, err = postgres.LockClient(ctx, tx, tenant.ID(tid), o.ClientID); err != nil || !found {
			return err
		}
		if o.Settings.Monitoring == nil {
			_, err = tx.ExecContext(ctx, "DELETE FROM device_settings WHERE tenant_id = $1 AND client_id = $2", tid, o.ClientID)
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO device_settings (tenant_id, client_id, settings, updated_at, updated_by)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT (tenant_id, client_id) DO UPDATE SET settings = EXCLUDED.settings,
			updated_at = EXCLUDED.updated_at, updated_by = EXCLUDED.updated_by`, tid, o.ClientID,
			deviceprofiles.SettingsJSON(o.Settings), o.UpdatedAt.UTC(), o.UpdatedBy)
		return err
	})
	return found, err
}

func (s *Store) selectStatus(ctx context.Context, where string, args ...any) (out []deviceprofiles.Status, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid string) error {
		var rows []deviceprofiles.StatusRow
		if err := tx.SelectContext(ctx, &rows, "SELECT "+deviceprofiles.StatusColumns+" FROM device_settings_status WHERE tenant_id = $1"+where,
			append([]any{tid}, args...)...); err != nil {
			return err
		}
		out, err = deviceprofiles.StatusFromRows(rows)
		return err
	})
	return out, err
}

func (s *Store) ListStatus(ctx context.Context) ([]deviceprofiles.Status, error) {
	return s.selectStatus(ctx, "")
}

func (s *Store) GetStatus(ctx context.Context, clientID string) (*deviceprofiles.Status, error) {
	list, err := s.selectStatus(ctx, " AND client_id = $2", clientID)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func (s *Store) Claim(ctx context.Context, clientID, key, claim string, stale time.Time, force bool) (got bool, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid string) error {
		got = false
		if ok, err := postgres.LockClient(ctx, tx, tenant.ID(tid), clientID); err != nil || !ok {
			return err
		}
		// one statement: of several processes one gets the row
		res, err := tx.ExecContext(ctx, `INSERT INTO device_settings_status AS st (tenant_id, client_id, key, claim, sent_at, pending)
			VALUES ($1, $2, $3, $4, now(), true) ON CONFLICT (tenant_id, client_id) DO UPDATE SET key = EXCLUDED.key,
			claim = EXCLUDED.claim, sent_at = EXCLUDED.sent_at, pending = true, error = ''
			WHERE $6 OR st.key <> EXCLUDED.key OR st.error <> '' OR st.pending AND st.sent_at <= $5`, tid, clientID, key, claim, stale.UTC(), force)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		got = n > 0
		return err
	})
	return got && err == nil, err
}

func (s *Store) Finish(ctx context.Context, clientID, claim string, reply *devicesettings.Reply, errText string) (latest bool, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid string) error {
		var text *string
		if reply != nil {
			t := deviceprofiles.ReplyJSON(reply)
			text = &t
		}
		res, err := tx.ExecContext(ctx, `UPDATE device_settings_status SET pending = false, error = $4, reply = coalesce($5, reply),
			replied_at = CASE WHEN $5::text IS NULL THEN replied_at ELSE now() END
			WHERE tenant_id = $1 AND client_id = $2 AND claim = $3`, tid, clientID, claim, errText, text)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		latest = n > 0
		return err
	})
	return latest, err
}
