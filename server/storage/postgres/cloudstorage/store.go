// Package cloudstorage is the Postgres storage of the cloud storage settings and statuses (tables storage_locations,
// storage_copies, storage_drives, storage_status and storage_pushes, migration 2600): the application role's Store,
// which also takes the push requests (cloudstorage.PushClaimer), and the DeviceStore of device processes, which
// reads and writes no table and goes through the device functions.
package cloudstorage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// Store is a cloudstorage.Store on the tables of migration 2600, in transactions of the tenant of its context
// (row-level security). It is also the cloudstorage.PushClaimer of the push requests of device processes.
type Store struct {
	db *sqlx.DB
}

var (
	_ cloudstorage.Store       = (*Store)(nil)
	_ cloudstorage.PushClaimer = (*Store)(nil)
)

// NewStore returns a store on db (the application role, migrated).
func NewStore(db *sqlx.DB) *Store {
	return &Store{db: db}
}

// inTenant runs fn in a transaction of the tenant of ctx and returns the tenant.
func (s *Store) inTenant(ctx context.Context, fn func(tx *sqlx.Tx, tid tenant.ID) error) error {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return fmt.Errorf("cloud storage: %w", err)
	}
	return postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error { return fn(tx, tid) })
}

func wrap(err error) error {
	if err == nil {
		return nil
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return fmt.Errorf("cloud storage: %w", err)
	}
	return err
}

// ---- locations

const selectLocation = "SELECT tenant_id, " + cloudstorage.LocationColumns + " FROM storage_locations "

func (s *Store) ListLocations(ctx context.Context) ([]cloudstorage.Location, error) {
	out := []cloudstorage.Location{}
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		out = out[:0]
		return tx.SelectContext(ctx, &out, selectLocation+`WHERE tenant_id = $1 AND id <> $2 ORDER BY name COLLATE "C", id`, string(tid),
			cloudstorage.SharedID)
	})
	if err != nil {
		return nil, wrap(err)
	}
	for i := range out {
		out[i] = cloudstorage.UTCLocation(out[i])
	}
	return out, nil
}

func getLocation(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) (*cloudstorage.Location, error) {
	if id == cloudstorage.SharedID {
		return nil, nil
	}
	var l cloudstorage.Location
	err := tx.GetContext(ctx, &l, selectLocation+"WHERE tenant_id = $1 AND id = $2", string(tid), id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	l = cloudstorage.UTCLocation(l)
	return &l, nil
}

func (s *Store) GetLocation(ctx context.Context, id string) (*cloudstorage.Location, error) {
	var out *cloudstorage.Location
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) (err error) {
		out, err = getLocation(ctx, tx, tid, id)
		return err
	})
	return out, wrap(err)
}

func (s *Store) InsertLocation(ctx context.Context, l *cloudstorage.Location) error {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return fmt.Errorf("cloud storage: %w", err)
	}
	in := *l
	if err := in.Validate(); err != nil {
		return err
	}
	if in.ID == "" {
		in.ID = uuid.NewString()
	}
	in.TenantID = tid
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		if err := checkLocationOverlap(ctx, tx, tid, &in); err != nil {
			return err
		}
		_, err := tx.NamedExecContext(ctx, `INSERT INTO storage_locations (tenant_id, `+cloudstorage.LocationColumns+`)
			VALUES (:tenant_id, :id, :name, :kind, :bucket, :prefix, :access, :secret, :key_email, :created_at, :created_by,
			:updated_at, :updated_by, :add_only, :keyless)`, in.Stored())
		return err
	})
	if err != nil {
		return wrap(err)
	}
	*l = cloudstorage.UTCLocation(in.Stored())
	return nil
}

func (s *Store) UpdateLocation(ctx context.Context, l *cloudstorage.Location) (bool, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return false, fmt.Errorf("cloud storage: %w", err)
	}
	in := *l
	if err := in.Validate(); err != nil {
		return false, err
	}
	in.TenantID = tid
	var stored *cloudstorage.Location
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		stored = nil
		old, err := lockLocation(ctx, tx, tid, in.ID)
		if err != nil || old == nil {
			return err
		}
		if old.Bucket != in.Bucket || old.Prefix != in.Prefix {
			used, err := locationUsed(ctx, tx, tid, in.ID)
			if err != nil {
				return err
			}
			if used {
				return cloudstorage.ErrLocationInUse
			}
		}
		if old.AddOnly != in.AddOnly {
			var uses []cloudstorage.Usage
			if err := tx.SelectContext(ctx, &uses, usages, string(tid), in.ID); err != nil {
				return err
			}
			if err := cloudstorage.CheckAddOnlyChange(old, &in, uses); err != nil {
				return err
			}
		}
		if cloudstorage.LocationMoves(old, &in) {
			if err := checkLocationOverlap(ctx, tx, tid, &in); err != nil {
				return err
			}
		}
		if _, err := tx.NamedExecContext(ctx, `UPDATE storage_locations SET name = :name, kind = :kind, bucket = :bucket,
			prefix = :prefix, access = :access, secret = :secret, key_email = :key_email, updated_at = :updated_at,
			updated_by = :updated_by, add_only = :add_only, keyless = :keyless WHERE tenant_id = :tenant_id AND id = :id`, in.Stored()); err != nil {
			return err
		}
		stored, err = getLocation(ctx, tx, tid, in.ID)
		return err
	})
	if err != nil || stored == nil {
		return false, wrap(err)
	}
	*l = *stored
	return true, nil
}

// lockLocation locks the row of a location until the end of tx (nil: the tenant has no such location), so that the
// checks of the copies and drives of a location and the write after them are one at a time: the overlap of folders,
// and the bucket and folder of a location in use.
func lockLocation(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) (*cloudstorage.Location, error) {
	var l cloudstorage.Location
	err := tx.GetContext(ctx, &l, selectLocation+"WHERE tenant_id = $1 AND id = $2 FOR NO KEY UPDATE", string(tid), id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	l = cloudstorage.UTCLocation(l)
	return &l, nil
}

// checkLocationOverlap returns a *cloudstorage.LocationOverlapError when l and another location of the tenant in its
// bucket overlap and one is add-only. A lock of the tenant's bucket until the end of tx makes the checks and writes
// of locations in one bucket one at a time.
func checkLocationOverlap(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, l *cloudstorage.Location) error {
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('storage_locations/' || $1 || '/' || $2, 0))",
		string(tid), l.Bucket); err != nil {
		return err
	}
	var others []cloudstorage.Location
	if err := tx.SelectContext(ctx, &others, selectLocation+"WHERE tenant_id = $1 AND bucket = $2 AND id <> $3 ORDER BY name, id",
		string(tid), l.Bucket, l.ID); err != nil {
		return err
	}
	return cloudstorage.CheckLocationOverlap(l, others)
}

// locationUsed reports whether a copy, drive or backup uses the location.
func locationUsed(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) (bool, error) {
	var used bool
	err := tx.GetContext(ctx, &used, `SELECT EXISTS (SELECT 1 FROM storage_copies WHERE tenant_id = $1 AND location_id = $2)
		OR EXISTS (SELECT 1 FROM storage_drives WHERE tenant_id = $1 AND location_id = $2)
		OR EXISTS (SELECT 1 FROM storage_backups WHERE tenant_id = $1 AND location_id = $2)`, string(tid), id)
	return used, err
}

// usages lists the items of location $2 with what decides whether an add-only location allows them.
const usages = `SELECT kind, id, client_id, direction, deletions, read_only FROM (
		SELECT 'copy' AS kind, id, client_id, direction, deletions, false AS read_only FROM storage_copies
			WHERE tenant_id = $1 AND location_id = $2
		UNION ALL SELECT 'drive', id, client_id, '', '', read_only FROM storage_drives WHERE tenant_id = $1 AND location_id = $2
		UNION ALL SELECT 'backup', id, client_id, '', '', false FROM storage_backups WHERE tenant_id = $1 AND location_id = $2) u
	ORDER BY client_id COLLATE "C", kind, id COLLATE "C"`

// locationInUse reports whether err is the foreign key of a copy, drive or backup refusing the deletion of its location.
func locationInUse(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23503" &&
		(pe.ConstraintName == "storage_copies_location" || pe.ConstraintName == "storage_drives_location" ||
			pe.ConstraintName == "storage_backups_location")
}

func (s *Store) DeleteLocation(ctx context.Context, id string) (bool, error) {
	found := false
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		found = false
		used, err := locationUsed(ctx, tx, tid, id)
		if err != nil {
			return err
		}
		if used {
			return cloudstorage.ErrLocationInUse
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM storage_folders WHERE tenant_id = $1 AND location_id = $2", string(tid), id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM storage_locations WHERE tenant_id = $1 AND id = $2", string(tid), id)
		if locationInUse(err) {
			// a copy or drive added meanwhile
			return cloudstorage.ErrLocationInUse
		}
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		found = n > 0
		return err
	})
	if err != nil {
		return false, wrap(err)
	}
	return found, nil
}

func (s *Store) LocationUses(ctx context.Context, id string) ([]cloudstorage.Use, error) {
	out := []cloudstorage.Use{}
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		out = out[:0]
		return tx.SelectContext(ctx, &out, `SELECT kind, id, client_id FROM (
			SELECT 'copy' AS kind, id, client_id FROM storage_copies WHERE tenant_id = $1 AND location_id = $2
			UNION ALL SELECT 'drive' AS kind, id, client_id FROM storage_drives WHERE tenant_id = $1 AND location_id = $2
			UNION ALL SELECT 'backup' AS kind, id, client_id FROM storage_backups WHERE tenant_id = $1 AND location_id = $2) u
			ORDER BY client_id COLLATE "C", kind, id COLLATE "C"`, string(tid), id)
	})
	if err != nil {
		return nil, wrap(err)
	}
	return out, nil
}

// checkRefs locks the clients row of clientID (made for a device that only a device process reported) and the
// location (lockLocation), and returns cloudstorage.ErrNoDevice or cloudstorage.ErrNoLocation when the tenant has no
// such device or location; cloudstorage.ErrAddOnly when the location is add-only and the item may not use it (allowed),
// cloudstorage.ErrBackupNeedsAddOnly for a backup in another; then a *cloudstorage.PrefixOverlapError when p overlaps
// another item of the location.
func checkRefs(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, clientID, locationID string, p cloudstorage.Placement, allowed bool) error {
	ok, err := postgres.LockClient(ctx, tx, tid, clientID)
	if err != nil {
		return err
	}
	if !ok {
		return cloudstorage.ErrNoDevice
	}
	if locationID == cloudstorage.SharedID {
		if err := ensureShared(ctx, tx, tid); err != nil {
			return err
		}
	}
	l, err := lockLocation(ctx, tx, tid, locationID)
	if err != nil {
		return err
	}
	if l == nil {
		return cloudstorage.ErrNoLocation
	}
	switch {
	case l.AddOnly && !allowed:
		return cloudstorage.ErrAddOnly
	case !l.AddOnly && p.Kind == cloudstorage.KindBackup:
		return cloudstorage.ErrBackupNeedsAddOnly
	}
	var others []cloudstorage.Placement
	if err := tx.SelectContext(ctx, &others, `SELECT kind, id, client_id, prefix, writes FROM (
		SELECT 'copy' AS kind, id, client_id, prefix, direction <> $3 AS writes
		FROM storage_copies WHERE tenant_id = $1 AND location_id = $2
		UNION ALL SELECT 'drive' AS kind, id, client_id, prefix, NOT read_only AS writes
		FROM storage_drives WHERE tenant_id = $1 AND location_id = $2
		UNION ALL SELECT 'backup' AS kind, id, client_id, prefix, true AS writes
		FROM storage_backups WHERE tenant_id = $1 AND location_id = $2) u
		ORDER BY client_id COLLATE "C", kind, id COLLATE "C"`, string(tid), locationID, storage.Download); err != nil {
		return err
	}
	return cloudstorage.CheckOverlap(p, others)
}

// ensureShared makes the location row of cloudstorage.SharedID of the tenant, if it has none.
func ensureShared(ctx context.Context, tx *sqlx.Tx, tid tenant.ID) error {
	now := time.Now().UTC()
	_, err := tx.ExecContext(ctx, `INSERT INTO storage_locations (tenant_id, `+cloudstorage.LocationColumns+`)
		VALUES ($1, $2, $3, $4, '', '', $5, '', '', $6, '', $6, '', false, false) ON CONFLICT (tenant_id, id) DO NOTHING`,
		string(tid), cloudstorage.SharedID, "Shared storage", cloudstorage.KindGCS, storage.AccessKey, now)
	return err
}

// profileHas returns cloudstorage.ErrProfileHas when clientID has the copy or drive (table) of mark already, else err, what
// checkRefs said: the one it has would count as in the way.
func profileHas(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, table, clientID string, mark cloudstorage.ProfileMark, err error) error {
	var overlap *cloudstorage.PrefixOverlapError
	if mark.ProfileID == "" || err != nil && !errors.As(err, &overlap) {
		return err
	}
	var has bool
	if err := tx.GetContext(ctx, &has, "SELECT EXISTS (SELECT 1 FROM "+table+" WHERE tenant_id = $1 AND profile_id = $2 AND profile_item_id = $3 AND client_id = $4)",
		string(tid), mark.ProfileID, mark.ProfileItemID, clientID); err != nil {
		return err
	}
	if has {
		return cloudstorage.ErrProfileHas
	}
	return err
}

// unchanged reports whether the copy or drive id (table) was last updated at was (nil: whatever is); if so, it returns
// err, what checkRefs said.
func unchanged(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, table, id string, was *time.Time, err error) (bool, error) {
	var overlap *cloudstorage.PrefixOverlapError
	if was == nil || err != nil && !errors.As(err, &overlap) {
		return err == nil, err
	}
	var same bool
	switch e := tx.GetContext(ctx, &same, "SELECT updated_at = $1 FROM "+table+" WHERE tenant_id = $2 AND id = $3 FOR UPDATE", was.UTC(), string(tid), id); {
	case errors.Is(e, sql.ErrNoRows) || e == nil && !same:
		return false, nil
	case e != nil:
		return false, e
	}
	return err == nil, err
}

// ---- copies

func selectCopies(ctx context.Context, tx *sqlx.Tx, where string, args ...any) ([]cloudstorage.Copy, error) {
	var rows []cloudstorage.CopyRow
	if err := tx.SelectContext(ctx, &rows, "SELECT tenant_id, "+cloudstorage.CopyColumns+` FROM storage_copies WHERE `+where+
		` ORDER BY client_id COLLATE "C", created_at, id COLLATE "C"`, args...); err != nil {
		return nil, err
	}
	out := make([]cloudstorage.Copy, 0, len(rows))
	for _, r := range rows {
		c, err := r.ToCopy()
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Store) copies(ctx context.Context, where string, args ...any) (out []cloudstorage.Copy, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) (err error) {
		out, err = selectCopies(ctx, tx, "tenant_id = $1"+where, append([]any{string(tid)}, args...)...)
		return err
	})
	if err != nil {
		return nil, wrap(err)
	}
	return out, nil
}

func (s *Store) ListCopies(ctx context.Context, clientID string) ([]cloudstorage.Copy, error) {
	if clientID == "" {
		return s.copies(ctx, "")
	}
	return s.copies(ctx, " AND client_id = $2", clientID)
}

func (s *Store) GetCopy(ctx context.Context, clientID, id string) (*cloudstorage.Copy, error) {
	list, err := s.copies(ctx, " AND client_id = $2 AND id = $3", clientID, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func (s *Store) InsertCopy(ctx context.Context, c *cloudstorage.Copy) error {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return fmt.Errorf("cloud storage: %w", err)
	}
	in := *c
	if err := in.Validate(); err != nil {
		return err
	}
	if in.ID == "" {
		in.ID = uuid.NewString()
	}
	in.TenantID = tid
	r, err := cloudstorage.ToCopyRow(&in)
	if err != nil {
		return err
	}
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		err := checkRefs(ctx, tx, tid, in.ClientID, in.LocationID, cloudstorage.PlacementOfCopy(&in), cloudstorage.AllowedInAddOnly(cloudstorage.KindCopy, &in, nil))
		if err := profileHas(ctx, tx, tid, "storage_copies", in.ClientID, in.ProfileMark, err); err != nil {
			return err
		}
		_, err = tx.NamedExecContext(ctx, `INSERT INTO storage_copies (tenant_id, `+cloudstorage.CopyColumns+`) VALUES (:tenant_id,
			:id, :client_id, :location_id, :source_kind, :source_path, :credential_id, :prefix, :direction, :deletions,
			:conflicts, :interval_s, :window_from, :window_to, :rate_kbps, :skip, :max_delete_pct, :paused,
			:run_requested_at, :continue_requested_at, :created_at, :created_by, :updated_at, :updated_by,
			:profile_id, :profile_item_id, :profile_folder)`, r)
		return err
	})
	if err != nil {
		return wrap(err)
	}
	*c = in
	return nil
}

func (s *Store) ListFolders(ctx context.Context) ([]cloudstorage.Folder, error) {
	var list []cloudstorage.Folder
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		list = nil
		return tx.SelectContext(ctx, &list, `SELECT location_id, parent, name, client_id, created_at FROM storage_folders
			WHERE tenant_id = $1 ORDER BY created_at, location_id, parent, name`, string(tid))
	})
	return list, wrap(err)
}

func (s *Store) ClaimFolder(ctx context.Context, f *cloudstorage.Folder) (bool, error) {
	owner := ""
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO storage_folders (tenant_id, location_id, parent, name, client_id, created_at)
			VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING`, string(tid), f.LocationID, f.Parent, f.Name, f.ClientID, f.CreatedAt.UTC()); err != nil {
			return err
		}
		return tx.GetContext(ctx, &owner, `SELECT client_id FROM storage_folders WHERE tenant_id = $1 AND location_id = $2 AND parent = $3
			AND name = $4`, string(tid), f.LocationID, f.Parent, f.Name)
	})
	return err == nil && owner == f.ClientID, wrap(err)
}

func (s *Store) UpdateCopy(ctx context.Context, c *cloudstorage.Copy) (bool, error) {
	return s.updateCopy(ctx, c, nil)
}

func (s *Store) UpdateCopyFrom(ctx context.Context, c *cloudstorage.Copy, was time.Time) (bool, error) {
	return s.updateCopy(ctx, c, &was)
}

func (s *Store) updateCopy(ctx context.Context, c *cloudstorage.Copy, was *time.Time) (bool, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return false, fmt.Errorf("cloud storage: %w", err)
	}
	in := *c
	if err := in.Validate(); err != nil {
		return false, err
	}
	in.TenantID = tid
	r, err := cloudstorage.ToCopyRow(&in)
	if err != nil {
		return false, err
	}
	found := false
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		found = false
		err := checkRefs(ctx, tx, tid, in.ClientID, in.LocationID, cloudstorage.PlacementOfCopy(&in), cloudstorage.AllowedInAddOnly(cloudstorage.KindCopy, &in, nil))
		if same, err := unchanged(ctx, tx, tid, "storage_copies", in.ID, was, err); err != nil || !same {
			return err
		}
		res, err := tx.NamedExecContext(ctx, `UPDATE storage_copies SET location_id = :location_id, source_kind = :source_kind,
			source_path = :source_path, credential_id = :credential_id, prefix = :prefix, direction = :direction,
			deletions = :deletions, conflicts = :conflicts, interval_s = :interval_s, window_from = :window_from,
			window_to = :window_to, rate_kbps = :rate_kbps, skip = :skip, max_delete_pct = :max_delete_pct,
			paused = :paused, run_requested_at = :run_requested_at, continue_requested_at = :continue_requested_at,
			updated_at = :updated_at, updated_by = :updated_by, profile_folder = :profile_folder
			WHERE tenant_id = :tenant_id AND client_id = :client_id AND id = :id`, r)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		found = n > 0
		return err
	})
	if err != nil || !found {
		return false, wrap(err)
	}
	*c = in
	return true, nil
}

func (s *Store) DeleteCopy(ctx context.Context, clientID, id string) (bool, error) {
	return s.deleteItem(ctx, "storage_copies", cloudstorage.KindCopy, clientID, id)
}

// deleteItem deletes a copy or drive (table) and its status.
func (s *Store) deleteItem(ctx context.Context, table, kind, clientID, id string) (bool, error) {
	found := false
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE tenant_id = $1 AND client_id = $2 AND id = $3", string(tid), clientID, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if found = n > 0; err != nil || !found {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM storage_status WHERE tenant_id = $1 AND client_id = $2 AND kind = $3 AND id = $4",
			string(tid), clientID, kind, id)
		return err
	})
	if err != nil {
		return false, wrap(err)
	}
	return found, nil
}

// ---- drives

func (s *Store) drives(ctx context.Context, where string, args ...any) ([]cloudstorage.Drive, error) {
	out := []cloudstorage.Drive{}
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		out = out[:0]
		return tx.SelectContext(ctx, &out, "SELECT tenant_id, "+cloudstorage.DriveColumns+" FROM storage_drives WHERE tenant_id = $1"+
			where+` ORDER BY client_id COLLATE "C", mount COLLATE "C", id COLLATE "C"`, append([]any{string(tid)}, args...)...)
	})
	if err != nil {
		return nil, wrap(err)
	}
	for i := range out {
		out[i] = cloudstorage.UTCDrive(out[i])
	}
	return out, nil
}

func (s *Store) ListDrives(ctx context.Context, clientID string) ([]cloudstorage.Drive, error) {
	if clientID == "" {
		return s.drives(ctx, "")
	}
	return s.drives(ctx, " AND client_id = $2", clientID)
}

func (s *Store) GetDrive(ctx context.Context, clientID, id string) (*cloudstorage.Drive, error) {
	list, err := s.drives(ctx, " AND client_id = $2 AND id = $3", clientID, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// mountTaken maps the unique mount of a device's drives onto cloudstorage.ErrMountTaken.
func mountTaken(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "storage_drives_mount" {
		return cloudstorage.ErrMountTaken
	}
	return err
}

func (s *Store) InsertDrive(ctx context.Context, d *cloudstorage.Drive) error {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return fmt.Errorf("cloud storage: %w", err)
	}
	in := *d
	if err := in.Validate(); err != nil {
		return err
	}
	if in.ID == "" {
		in.ID = uuid.NewString()
	}
	in.TenantID = tid
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		err := checkRefs(ctx, tx, tid, in.ClientID, in.LocationID, cloudstorage.PlacementOfDrive(&in), cloudstorage.AllowedInAddOnly(cloudstorage.KindDrive, nil, &in))
		if err := profileHas(ctx, tx, tid, "storage_drives", in.ClientID, in.ProfileMark, err); err != nil {
			return err
		}
		_, err = tx.NamedExecContext(ctx, `INSERT INTO storage_drives (tenant_id, `+cloudstorage.DriveColumns+`) VALUES (:tenant_id,
			:id, :client_id, :location_id, :prefix, :mount, :read_only, :cache_max_mb, :cache_min_free_mb, :cache_age_h,
			:save_after_s, :fresh_s, :all_users, :created_at, :created_by, :updated_at, :updated_by,
			:profile_id, :profile_item_id, :profile_folder)`, in)
		return mountTaken(err)
	})
	if err != nil {
		return wrap(err)
	}
	*d = in
	return nil
}

func (s *Store) UpdateDrive(ctx context.Context, d *cloudstorage.Drive) (bool, error) {
	return s.updateDrive(ctx, d, nil)
}

func (s *Store) UpdateDriveFrom(ctx context.Context, d *cloudstorage.Drive, was time.Time) (bool, error) {
	return s.updateDrive(ctx, d, &was)
}

func (s *Store) updateDrive(ctx context.Context, d *cloudstorage.Drive, was *time.Time) (bool, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return false, fmt.Errorf("cloud storage: %w", err)
	}
	in := *d
	if err := in.Validate(); err != nil {
		return false, err
	}
	in.TenantID = tid
	found := false
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		found = false
		err := checkRefs(ctx, tx, tid, in.ClientID, in.LocationID, cloudstorage.PlacementOfDrive(&in), cloudstorage.AllowedInAddOnly(cloudstorage.KindDrive, nil, &in))
		if same, err := unchanged(ctx, tx, tid, "storage_drives", in.ID, was, err); err != nil || !same {
			return err
		}
		res, err := tx.NamedExecContext(ctx, `UPDATE storage_drives SET location_id = :location_id, prefix = :prefix,
			mount = :mount, read_only = :read_only, cache_max_mb = :cache_max_mb, cache_min_free_mb = :cache_min_free_mb,
			cache_age_h = :cache_age_h, save_after_s = :save_after_s, fresh_s = :fresh_s, all_users = :all_users,
			updated_at = :updated_at, updated_by = :updated_by, profile_folder = :profile_folder
			WHERE tenant_id = :tenant_id AND client_id = :client_id AND id = :id`, in)
		if err != nil {
			return mountTaken(err)
		}
		n, err := res.RowsAffected()
		found = n > 0
		return err
	})
	if err != nil || !found {
		return false, wrap(err)
	}
	*d = in
	return true, nil
}

func (s *Store) DeleteDrive(ctx context.Context, clientID, id string) (bool, error) {
	return s.deleteItem(ctx, "storage_drives", cloudstorage.KindDrive, clientID, id)
}

func (s *Store) ClientsWithItems(ctx context.Context) ([]string, error) {
	out := []string{}
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		out = out[:0]
		return tx.SelectContext(ctx, &out, `SELECT client_id FROM (SELECT client_id FROM storage_copies WHERE tenant_id = $1
			UNION SELECT client_id FROM storage_drives WHERE tenant_id = $1
			UNION SELECT client_id FROM storage_backups WHERE tenant_id = $1) u ORDER BY client_id COLLATE "C"`, string(tid))
	})
	if err != nil {
		return nil, wrap(err)
	}
	return out, nil
}

// ---- statuses

func (s *Store) ListStatus(ctx context.Context, clientID string) ([]cloudstorage.Status, error) {
	var rows []cloudstorage.StatusRow
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		rows = nil
		q := "SELECT " + cloudstorage.StatusColumns + " FROM storage_status WHERE tenant_id = $1"
		args := []any{string(tid)}
		if clientID != "" {
			q += " AND client_id = $2"
			args = append(args, clientID)
		}
		return tx.SelectContext(ctx, &rows, q+` ORDER BY client_id COLLATE "C", kind, id COLLATE "C"`, args...)
	})
	if err != nil {
		return nil, wrap(err)
	}
	out := make([]cloudstorage.Status, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ToStatus())
	}
	return out, nil
}

// itemExists reports whether the tenant has the item of a status: a copy or drive of the client, or the client
// itself (whose clients row is made for a device that only a device process reported: the status belongs to it).
func itemExists(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, clientID, kind, id string) (bool, error) {
	var q string
	switch kind {
	case cloudstorage.KindCopy:
		q = `SELECT EXISTS (SELECT 1 FROM storage_copies WHERE tenant_id = $1 AND client_id = $2 AND id = $3)
			OR EXISTS (SELECT 1 FROM storage_backups WHERE tenant_id = $1 AND client_id = $2 AND id = $3)`
	case cloudstorage.KindDrive:
		q = "SELECT EXISTS (SELECT 1 FROM storage_drives WHERE tenant_id = $1 AND client_id = $2 AND id = $3)"
	case cloudstorage.KindDevice:
		if id != clientID {
			return false, nil
		}
		return postgres.LockClient(ctx, tx, tid, clientID)
	default:
		return false, nil
	}
	var ok bool
	err := tx.GetContext(ctx, &ok, q, string(tid), clientID, id)
	return ok, err
}

func (s *Store) SaveReport(ctx context.Context, clientID string, items []cloudstorage.Status) (map[string]cloudstorage.Totals, error) {
	prev := map[string]cloudstorage.Totals{}
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		clear(prev)
		for _, it := range items {
			ok, err := itemExists(ctx, tx, tid, clientID, it.Kind, it.ID)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			var old string
			err = tx.GetContext(ctx, &old, `SELECT info FROM storage_status WHERE tenant_id = $1 AND client_id = $2 AND kind = $3
				AND id = $4 FOR UPDATE`, string(tid), clientID, it.Kind, it.ID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			prev[cloudstorage.StatusKey(it.Kind, it.ID)] = cloudstorage.TotalsOf(it.Kind, json.RawMessage(old))
			if _, err := tx.ExecContext(ctx, `INSERT INTO storage_status (tenant_id, client_id, kind, id, info, seen_at)
				VALUES ($1, $2, $3, $4, $5, now()) ON CONFLICT (tenant_id, client_id, kind, id) DO UPDATE SET info = EXCLUDED.info,
				seen_at = EXCLUDED.seen_at`, string(tid), clientID, it.Kind, it.ID, string(it.Info)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, wrap(err)
	}
	return prev, nil
}

func (s *Store) SaveAccepts(ctx context.Context, clientID string, items []cloudstorage.Status) error {
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		for _, it := range items {
			ok, err := itemExists(ctx, tx, tid, clientID, it.Kind, it.ID)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO storage_status (tenant_id, client_id, kind, id, accept, accepted_at)
				VALUES ($1, $2, $3, $4, $5, now()) ON CONFLICT (tenant_id, client_id, kind, id) DO UPDATE SET accept = EXCLUDED.accept,
				accepted_at = EXCLUDED.accepted_at`, string(tid), clientID, it.Kind, it.ID, string(it.Accept)); err != nil {
				return err
			}
		}
		return nil
	})
	return wrap(err)
}

func (s *Store) DeleteStatus(ctx context.Context, clientID, kind, id string) error {
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM storage_status WHERE tenant_id = $1 AND client_id = $2 AND kind = $3 AND id = $4",
			string(tid), clientID, kind, id)
		return err
	})
	return wrap(err)
}

func (s *Store) PruneStatus(ctx context.Context, before time.Time) (int64, error) {
	var n int64
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM storage_status WHERE tenant_id = $1
			AND (seen_at IS NULL OR seen_at < $2) AND (accepted_at IS NULL OR accepted_at < $2)`, string(tid), before.UTC())
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	if err != nil {
		return 0, wrap(err)
	}
	return n, nil
}

// ---- push requests

// ClaimPushes takes the push request of clientID: deleted in the tenant's transaction and returned, so that of
// processes claiming at once one gets it and the others none.
func (s *Store) ClaimPushes(ctx context.Context, clientID string) ([]string, error) {
	out := []string{}
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		out = out[:0]
		return tx.SelectContext(ctx, &out, "DELETE FROM storage_pushes WHERE tenant_id = $1 AND client_id = $2 RETURNING reason",
			string(tid), clientID)
	})
	if err != nil {
		return nil, wrap(err)
	}
	return out, nil
}

// PendingPushes lists the clients of the tenant of ctx with a push request.
func (s *Store) PendingPushes(ctx context.Context) ([]string, error) {
	out := []string{}
	err := s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		out = out[:0]
		return tx.SelectContext(ctx, &out, `SELECT client_id FROM storage_pushes WHERE tenant_id = $1 ORDER BY requested_at, client_id COLLATE "C"`,
			string(tid))
	})
	if err != nil {
		return nil, wrap(err)
	}
	return out, nil
}

// Backups is the cloudstorage.BackupStore on the tables of migration 2680.
func (s *Store) Backups() *cloudstorage.BackupSQL {
	return &cloudstorage.BackupSQL{
		InTx: func(ctx context.Context, _ string, fn func(tx *sqlx.Tx, tid tenant.ID) error) error {
			return wrap(s.inTenant(ctx, fn))
		},
		CheckRefs: func(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, clientID, locationID string, p cloudstorage.Placement) error {
			return checkRefs(ctx, tx, tid, clientID, locationID, p, true)
		},
	}
}
