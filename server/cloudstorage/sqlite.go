package cloudstorage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore is the Store in the clients database (migration clients/018_storage), whose trigger deletes the cloud
// storage of a deleted device.
type SQLiteStore struct {
	db  *sqlx.DB
	log *logger.Logger
	now func() time.Time
}

var _ Store = (*SQLiteStore)(nil)

// NewSQLiteStore returns a store on an opened, migrated clients database.
func NewSQLiteStore(db *sqlx.DB, l *logger.Logger) *SQLiteStore {
	return &SQLiteStore{db: db, log: l, now: func() time.Time { return time.Now().UTC() }}
}

func tenantOf(ctx context.Context) (tenant.ID, error) {
	id, err := tenant.FromContext(ctx)
	if err != nil {
		return "", fmt.Errorf("cloud storage: %w", err)
	}
	return id, nil
}

// Columns, the same in SQLite and Postgres.
const (
	LocationColumns = `id, name, kind, bucket, prefix, access, secret, key_email, created_at, created_by, updated_at, updated_by,
		add_only, keyless`
	CopyColumns = `id, client_id, location_id, source_kind, source_path, credential_id, prefix, direction, deletions,
		conflicts, interval_s, window_from, window_to, rate_kbps, skip, max_delete_pct, paused, run_requested_at,
		continue_requested_at, created_at, created_by, updated_at, updated_by, profile_id, profile_item_id, profile_folder`
	DriveColumns = `id, client_id, location_id, prefix, mount, read_only, cache_max_mb, cache_min_free_mb, cache_age_h,
		save_after_s, fresh_s, all_users, created_at, created_by, updated_at, updated_by, profile_id, profile_item_id,
		profile_folder`
	StatusColumns = `client_id, kind, id, info, seen_at, accept, accepted_at`
)

// CopyRow is a Copy as stored: Skip as JSON text.
type CopyRow struct {
	Copy
	SkipJSON string `db:"skip"`
}

// ToCopyRow returns c as stored.
func ToCopyRow(c *Copy) (CopyRow, error) {
	skip := c.Skip
	if skip == nil {
		skip = []string{}
	}
	b, err := json.Marshal(skip)
	if err != nil {
		return CopyRow{}, err
	}
	return CopyRow{Copy: *c, SkipJSON: string(b)}, nil
}

// ToCopy returns the copy r stores, its times in UTC.
func (r CopyRow) ToCopy() (Copy, error) {
	c := r.Copy
	c.Skip = []string{}
	if r.SkipJSON != "" {
		if err := json.Unmarshal([]byte(r.SkipJSON), &c.Skip); err != nil {
			return Copy{}, fmt.Errorf("cloud storage: skip of copy %s: %w", c.ID, err)
		}
	}
	c.CreatedAt, c.UpdatedAt = c.CreatedAt.UTC(), c.UpdatedAt.UTC()
	c.RunRequestedAt, c.ContinueRequestedAt = utcPtr(c.RunRequestedAt), utcPtr(c.ContinueRequestedAt)
	return c, nil
}

// StatusRow is a Status as stored: Info and Accept as text, "" for none.
type StatusRow struct {
	Status
	InfoText   string `db:"info"`
	AcceptText string `db:"accept"`
}

// ToStatusRow returns s as stored.
func ToStatusRow(s Status) StatusRow {
	return StatusRow{Status: s, InfoText: string(s.Info), AcceptText: string(s.Accept)}
}

// ToStatus returns the status r stores.
func (r StatusRow) ToStatus() Status {
	s := r.Status
	s.Info, s.Accept = nil, nil
	if r.InfoText != "" {
		s.Info = json.RawMessage(r.InfoText)
	}
	if r.AcceptText != "" {
		s.Accept = json.RawMessage(r.AcceptText)
	}
	s.SeenAt, s.AcceptedAt = utcPtr(s.SeenAt), utcPtr(s.AcceptedAt)
	return s
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// UTCLocation returns l as read from a store: its times in UTC, a Keyless one as AccessProcy.
func UTCLocation(l Location) Location {
	l.CreatedAt, l.UpdatedAt = l.CreatedAt.UTC(), l.UpdatedAt.UTC()
	if l.Keyless {
		l.Access, l.Keyless = AccessProcy, false
	}
	return l
}

// UTCDrive returns d with its times in UTC.
func UTCDrive(d Drive) Drive {
	d.CreatedAt, d.UpdatedAt = d.CreatedAt.UTC(), d.UpdatedAt.UTC()
	return d
}

func (s *SQLiteStore) inTx(ctx context.Context, label string, fn func(tx *sqlx.Tx) error) error {
	return sqlite.InTx(ctx, s.db, label, s.log, fn)
}

// ---- locations

func (s *SQLiteStore) ListLocations(ctx context.Context) ([]Location, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var out []Location
	if err := s.db.SelectContext(ctx, &out, "SELECT tenant_id, "+LocationColumns+" FROM storage_locations WHERE tenant_id = ? AND id <> ? ORDER BY name, id", tid, SharedID); err != nil {
		return nil, err
	}
	for i := range out {
		out[i] = UTCLocation(out[i])
	}
	if out == nil {
		out = []Location{}
	}
	return out, nil
}

func (s *SQLiteStore) GetLocation(ctx context.Context, id string) (*Location, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	if id == SharedID {
		return nil, nil
	}
	var l Location
	err = s.db.GetContext(ctx, &l, "SELECT tenant_id, "+LocationColumns+" FROM storage_locations WHERE tenant_id = ? AND id = ?", tid, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	l = UTCLocation(l)
	return &l, nil
}

func (s *SQLiteStore) InsertLocation(ctx context.Context, l *Location) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	in := *l
	if err := in.Validate(); err != nil {
		return err
	}
	if in.ID == "" {
		in.ID = uuid.NewString()
	}
	in.TenantID = tid
	// the insert takes the write lock first: the check of the other locations and the write are one at a time
	err = s.inTx(ctx, "insert storage location", func(tx *sqlx.Tx) error {
		if _, err := tx.NamedExecContext(ctx, `INSERT INTO storage_locations (tenant_id, `+LocationColumns+`) VALUES (:tenant_id,
			:id, :name, :kind, :bucket, :prefix, :access, :secret, :key_email, :created_at, :created_by, :updated_at, :updated_by,
			:add_only, :keyless)`, in.Stored()); err != nil {
			return err
		}
		return checkLocationOverlap(ctx, tx, tid, &in)
	})
	if err != nil {
		return err
	}
	*l = UTCLocation(in.Stored())
	return nil
}

func (s *SQLiteStore) UpdateLocation(ctx context.Context, l *Location) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	in := *l
	if err := in.Validate(); err != nil {
		return false, err
	}
	in.TenantID = tid
	var stored *Location
	err = s.inTx(ctx, "update storage location", func(tx *sqlx.Tx) error {
		stored = nil
		ok, err := lockLocation(ctx, tx, tid, in.ID)
		if err != nil || !ok {
			return err
		}
		var old Location
		if err := tx.GetContext(ctx, &old, "SELECT tenant_id, "+LocationColumns+" FROM storage_locations WHERE tenant_id = ? AND id = ?", tid, in.ID); err != nil {
			return err
		}
		old = UTCLocation(old)
		if old.Bucket != in.Bucket || old.Prefix != in.Prefix {
			used, err := locationUsed(ctx, tx, tid, in.ID)
			if err != nil {
				return err
			}
			if used {
				return ErrLocationInUse
			}
		}
		if old.AddOnly != in.AddOnly {
			var uses []Usage
			if err := tx.SelectContext(ctx, &uses, sqliteUsages, tid, in.ID); err != nil {
				return err
			}
			if err := CheckAddOnlyChange(&old, &in, uses); err != nil {
				return err
			}
		}
		if LocationMoves(&old, &in) {
			if err := checkLocationOverlap(ctx, tx, tid, &in); err != nil {
				return err
			}
		}
		if _, err := tx.NamedExecContext(ctx, `UPDATE storage_locations SET name = :name, kind = :kind, bucket = :bucket,
			prefix = :prefix, access = :access, secret = :secret, key_email = :key_email, updated_at = :updated_at,
			updated_by = :updated_by, add_only = :add_only, keyless = :keyless WHERE tenant_id = :tenant_id AND id = :id`, in.Stored()); err != nil {
			return err
		}
		var after Location
		if err := tx.GetContext(ctx, &after, "SELECT tenant_id, "+LocationColumns+" FROM storage_locations WHERE tenant_id = ? AND id = ?", tid, in.ID); err != nil {
			return err
		}
		stored = &after
		return nil
	})
	if err != nil || stored == nil {
		return false, err
	}
	*l = UTCLocation(*stored)
	return true, nil
}

// lockLocation takes the database's write lock first in tx, so that the checks of the copies and drives of a
// location and the write after them are one at a time, and reports whether the tenant has the location.
func lockLocation(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) (bool, error) {
	res, err := tx.ExecContext(ctx, "UPDATE storage_locations SET updated_at = updated_at WHERE tenant_id = ? AND id = ?", tid, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// locationUsed reports whether a copy, drive or backup uses the location.
func locationUsed(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) (bool, error) {
	var used bool
	err := tx.GetContext(ctx, &used, `SELECT EXISTS (SELECT 1 FROM storage_copies WHERE tenant_id = ?1 AND location_id = ?2)
		OR EXISTS (SELECT 1 FROM storage_drives WHERE tenant_id = ?1 AND location_id = ?2)
		OR EXISTS (SELECT 1 FROM storage_backups WHERE tenant_id = ?1 AND location_id = ?2)`, tid, id)
	return used, err
}

// checkLocationOverlap returns a *LocationOverlapError when l and another location of the tenant in its bucket
// overlap and one is add-only (CheckLocationOverlap).
func checkLocationOverlap(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, l *Location) error {
	var others []Location
	if err := tx.SelectContext(ctx, &others, "SELECT tenant_id, "+LocationColumns+` FROM storage_locations
		WHERE tenant_id = ? AND bucket = ? AND id <> ? ORDER BY name, id`, tid, l.Bucket, l.ID); err != nil {
		return err
	}
	return CheckLocationOverlap(l, others)
}

// sqliteUsages lists the items of location ?2 with what decides whether an add-only location allows them (Usage).
const sqliteUsages = `SELECT 'copy' AS kind, id, client_id, direction, deletions, 0 AS read_only FROM storage_copies
		WHERE tenant_id = ?1 AND location_id = ?2
	UNION ALL SELECT 'drive' AS kind, id, client_id, '' AS direction, '' AS deletions, read_only FROM storage_drives
		WHERE tenant_id = ?1 AND location_id = ?2
	UNION ALL SELECT 'backup' AS kind, id, client_id, '' AS direction, '' AS deletions, 0 AS read_only FROM storage_backups
		WHERE tenant_id = ?1 AND location_id = ?2
	ORDER BY client_id, kind, id`

// checkPlacement returns a *PrefixOverlapError when p overlaps another copy, drive or backup of the location.
func checkPlacement(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, locationID string, p Placement) error {
	var others []Placement
	if err := tx.SelectContext(ctx, &others, `SELECT 'copy' AS kind, id, client_id, prefix, direction <> ?3 AS writes
		FROM storage_copies WHERE tenant_id = ?1 AND location_id = ?2
		UNION ALL SELECT 'drive' AS kind, id, client_id, prefix, NOT read_only AS writes
		FROM storage_drives WHERE tenant_id = ?1 AND location_id = ?2
		UNION ALL SELECT 'backup' AS kind, id, client_id, prefix, 1 AS writes
		FROM storage_backups WHERE tenant_id = ?1 AND location_id = ?2 ORDER BY client_id, kind, id`, tid, locationID, storage.Download); err != nil {
		return err
	}
	return CheckOverlap(p, others)
}

// checkAddOnly returns ErrAddOnly when location id is add-only and allowed is false, ErrBackupNeedsAddOnly when it
// isn't and needs is true.
func checkAddOnly(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string, allowed, needs bool) error {
	var addOnly bool
	err := tx.GetContext(ctx, &addOnly, "SELECT add_only FROM storage_locations WHERE tenant_id = ? AND id = ?", tid, id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	case addOnly && !allowed:
		return ErrAddOnly
	case !addOnly && needs:
		return ErrBackupNeedsAddOnly
	}
	return nil
}

func (s *SQLiteStore) DeleteLocation(ctx context.Context, id string) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	found := false
	err = s.inTx(ctx, "delete storage location", func(tx *sqlx.Tx) error {
		found = false
		used, err := locationUsed(ctx, tx, tid, id)
		if err != nil {
			return err
		}
		if used {
			return ErrLocationInUse
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM storage_folders WHERE tenant_id = ? AND location_id = ?", tid, id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM storage_locations WHERE tenant_id = ? AND id = ?", tid, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		found = n > 0
		return err
	})
	return found && err == nil, err
}

func (s *SQLiteStore) LocationUses(ctx context.Context, id string) ([]Use, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	out := []Use{}
	err = s.db.SelectContext(ctx, &out, `SELECT 'copy' AS kind, id, client_id FROM storage_copies WHERE tenant_id = ?1 AND location_id = ?2
		UNION ALL SELECT 'drive' AS kind, id, client_id FROM storage_drives WHERE tenant_id = ?1 AND location_id = ?2
		UNION ALL SELECT 'backup' AS kind, id, client_id FROM storage_backups WHERE tenant_id = ?1 AND location_id = ?2
		ORDER BY client_id, kind, id`, tid, id)
	return out, err
}

// checkRefs locks the location (lockLocation) and returns ErrNoDevice or ErrNoLocation when the tenant has no client
// clientID or no location locationID; ErrAddOnly when the location is add-only and the item may not use it
// (AllowedInAddOnly), ErrBackupNeedsAddOnly for a backup in another; then a *PrefixOverlapError when p overlaps another
// item of the location.
func checkRefs(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, clientID, locationID string, p Placement, allowed bool) error {
	if locationID == SharedID {
		if err := ensureShared(ctx, tx, tid); err != nil {
			return err
		}
	}
	hasLocation, err := lockLocation(ctx, tx, tid, locationID)
	if err != nil {
		return err
	}
	var hasClient bool
	if err := tx.GetContext(ctx, &hasClient, "SELECT EXISTS (SELECT 1 FROM clients WHERE tenant_id = ? AND id = ?)", tid, clientID); err != nil {
		return err
	}
	switch {
	case !hasClient:
		return ErrNoDevice
	case !hasLocation:
		return ErrNoLocation
	}
	if err := checkAddOnly(ctx, tx, tid, locationID, allowed, p.Kind == KindBackup); err != nil {
		return err
	}
	return checkPlacement(ctx, tx, tid, locationID, p)
}

// ensureShared makes the location row of SharedID of the tenant, if it has none.
func ensureShared(ctx context.Context, tx *sqlx.Tx, tid tenant.ID) error {
	now := time.Now().UTC()
	_, err := tx.ExecContext(ctx, `INSERT INTO storage_locations (tenant_id, `+LocationColumns+`)
		VALUES (?, ?, ?, ?, '', '', ?, '', '', ?, '', ?, '', 0, 0) ON CONFLICT (tenant_id, id) DO NOTHING`,
		tid, SharedID, "Shared storage", KindGCS, storage.AccessKey, now, now)
	return err
}

// profileHas returns ErrProfileHas when clientID has the copy or drive (table) of mark already, else err, what
// checkRefs said: the one it has would count as in the way.
func profileHas(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, table, clientID string, mark ProfileMark, err error) error {
	var overlap *PrefixOverlapError
	if mark.ProfileID == "" || err != nil && !errors.As(err, &overlap) {
		return err
	}
	var has bool
	if err := tx.GetContext(ctx, &has, "SELECT EXISTS (SELECT 1 FROM "+table+" WHERE tenant_id = ? AND profile_id = ? AND profile_item_id = ? AND client_id = ?)",
		tid, mark.ProfileID, mark.ProfileItemID, clientID); err != nil {
		return err
	}
	if has {
		return ErrProfileHas
	}
	return err
}

// unchanged reports whether the copy or drive id (table) was last updated at was (nil: whatever is); if so, it returns
// err, what checkRefs said.
func unchanged(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, table, id string, was *time.Time, err error) (bool, error) {
	var overlap *PrefixOverlapError
	if was == nil || err != nil && !errors.As(err, &overlap) {
		return err == nil, err
	}
	var same bool
	switch e := tx.GetContext(ctx, &same, "SELECT updated_at = ? FROM "+table+" WHERE tenant_id = ? AND id = ?", was.UTC(), tid, id); {
	case errors.Is(e, sql.ErrNoRows) || e == nil && !same:
		return false, nil
	case e != nil:
		return false, e
	}
	return err == nil, err
}

// ---- copies

func (s *SQLiteStore) selectCopies(ctx context.Context, where string, args ...any) ([]Copy, error) {
	var rows []CopyRow
	if err := s.db.SelectContext(ctx, &rows, "SELECT tenant_id, "+CopyColumns+" FROM storage_copies WHERE "+where+" ORDER BY client_id, created_at, id", args...); err != nil {
		return nil, err
	}
	out := make([]Copy, 0, len(rows))
	for _, r := range rows {
		c, err := r.ToCopy()
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *SQLiteStore) ListCopies(ctx context.Context, clientID string) ([]Copy, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	if clientID == "" {
		return s.selectCopies(ctx, "tenant_id = ?", tid)
	}
	return s.selectCopies(ctx, "tenant_id = ? AND client_id = ?", tid, clientID)
}

func (s *SQLiteStore) GetCopy(ctx context.Context, clientID, id string) (*Copy, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.selectCopies(ctx, "tenant_id = ? AND client_id = ? AND id = ?", tid, clientID, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func (s *SQLiteStore) InsertCopy(ctx context.Context, c *Copy) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	in := *c
	if err := in.Validate(); err != nil {
		return err
	}
	if in.ID == "" {
		in.ID = uuid.NewString()
	}
	in.TenantID = tid
	r, err := ToCopyRow(&in)
	if err != nil {
		return err
	}
	err = s.inTx(ctx, "insert storage copy", func(tx *sqlx.Tx) error {
		err := checkRefs(ctx, tx, tid, in.ClientID, in.LocationID, PlacementOfCopy(&in), AllowedInAddOnly(KindCopy, &in, nil))
		if err := profileHas(ctx, tx, tid, "storage_copies", in.ClientID, in.ProfileMark, err); err != nil {
			return err
		}
		_, err = tx.NamedExecContext(ctx, `INSERT INTO storage_copies (tenant_id, `+CopyColumns+`) VALUES (:tenant_id, :id,
			:client_id, :location_id, :source_kind, :source_path, :credential_id, :prefix, :direction, :deletions,
			:conflicts, :interval_s, :window_from, :window_to, :rate_kbps, :skip, :max_delete_pct, :paused,
			:run_requested_at, :continue_requested_at, :created_at, :created_by, :updated_at, :updated_by,
			:profile_id, :profile_item_id, :profile_folder)`, r)
		return err
	})
	if err != nil {
		return err
	}
	*c = in
	return nil
}

func (s *SQLiteStore) ListFolders(ctx context.Context) ([]Folder, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var list []Folder
	err = s.db.SelectContext(ctx, &list, "SELECT location_id, parent, name, client_id, created_at FROM storage_folders WHERE tenant_id = ? "+
		"ORDER BY created_at, location_id, parent, name", tid)
	return list, err
}

func (s *SQLiteStore) ClaimFolder(ctx context.Context, f *Folder) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	var owner string
	err = s.inTx(ctx, "give a device its storage folder", func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO storage_folders (tenant_id, location_id, parent, name, client_id, created_at) "+
			"VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING", tid, f.LocationID, f.Parent, f.Name, f.ClientID, f.CreatedAt.UTC()); err != nil {
			return err
		}
		return tx.GetContext(ctx, &owner, "SELECT client_id FROM storage_folders WHERE tenant_id = ? AND location_id = ? AND parent = ? AND name = ?",
			tid, f.LocationID, f.Parent, f.Name)
	})
	return err == nil && owner == f.ClientID, err
}

func (s *SQLiteStore) UpdateCopy(ctx context.Context, c *Copy) (bool, error) {
	return s.updateCopy(ctx, c, nil)
}

func (s *SQLiteStore) UpdateCopyFrom(ctx context.Context, c *Copy, was time.Time) (bool, error) {
	return s.updateCopy(ctx, c, &was)
}

func (s *SQLiteStore) updateCopy(ctx context.Context, c *Copy, was *time.Time) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	in := *c
	if err := in.Validate(); err != nil {
		return false, err
	}
	in.TenantID = tid
	r, err := ToCopyRow(&in)
	if err != nil {
		return false, err
	}
	found := false
	err = s.inTx(ctx, "update storage copy", func(tx *sqlx.Tx) error {
		found = false
		err := checkRefs(ctx, tx, tid, in.ClientID, in.LocationID, PlacementOfCopy(&in), AllowedInAddOnly(KindCopy, &in, nil))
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
		return false, err
	}
	*c = in
	return true, nil
}

func (s *SQLiteStore) DeleteCopy(ctx context.Context, clientID, id string) (bool, error) {
	return s.deleteItem(ctx, "storage_copies", KindCopy, clientID, id)
}

func (s *SQLiteStore) deleteItem(ctx context.Context, table, kind, clientID, id string) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	found := false
	err = s.inTx(ctx, "delete "+table, func(tx *sqlx.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE tenant_id = ? AND client_id = ? AND id = ?", tid, clientID, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if found = n > 0; err != nil || !found {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM storage_status WHERE tenant_id = ? AND client_id = ? AND kind = ? AND id = ?", tid, clientID, kind, id)
		return err
	})
	return found && err == nil, err
}

// ---- drives

func (s *SQLiteStore) selectDrives(ctx context.Context, where string, args ...any) ([]Drive, error) {
	var out []Drive
	if err := s.db.SelectContext(ctx, &out, "SELECT tenant_id, "+DriveColumns+" FROM storage_drives WHERE "+where+" ORDER BY client_id, mount, id", args...); err != nil {
		return nil, err
	}
	for i := range out {
		out[i] = UTCDrive(out[i])
	}
	if out == nil {
		out = []Drive{}
	}
	return out, nil
}

func (s *SQLiteStore) ListDrives(ctx context.Context, clientID string) ([]Drive, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	if clientID == "" {
		return s.selectDrives(ctx, "tenant_id = ?", tid)
	}
	return s.selectDrives(ctx, "tenant_id = ? AND client_id = ?", tid, clientID)
}

func (s *SQLiteStore) GetDrive(ctx context.Context, clientID, id string) (*Drive, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.selectDrives(ctx, "tenant_id = ? AND client_id = ? AND id = ?", tid, clientID, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func mountTaken(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrMountTaken
	}
	return err
}

func (s *SQLiteStore) InsertDrive(ctx context.Context, d *Drive) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	in := *d
	if err := in.Validate(); err != nil {
		return err
	}
	if in.ID == "" {
		in.ID = uuid.NewString()
	}
	in.TenantID = tid
	err = s.inTx(ctx, "insert storage drive", func(tx *sqlx.Tx) error {
		err := checkRefs(ctx, tx, tid, in.ClientID, in.LocationID, PlacementOfDrive(&in), AllowedInAddOnly(KindDrive, nil, &in))
		if err := profileHas(ctx, tx, tid, "storage_drives", in.ClientID, in.ProfileMark, err); err != nil {
			return err
		}
		_, err = tx.NamedExecContext(ctx, `INSERT INTO storage_drives (tenant_id, `+DriveColumns+`) VALUES (:tenant_id, :id,
			:client_id, :location_id, :prefix, :mount, :read_only, :cache_max_mb, :cache_min_free_mb, :cache_age_h,
			:save_after_s, :fresh_s, :all_users, :created_at, :created_by, :updated_at, :updated_by,
			:profile_id, :profile_item_id, :profile_folder)`, in)
		return mountTaken(err)
	})
	if err != nil {
		return err
	}
	*d = in
	return nil
}

func (s *SQLiteStore) UpdateDrive(ctx context.Context, d *Drive) (bool, error) {
	return s.updateDrive(ctx, d, nil)
}

func (s *SQLiteStore) UpdateDriveFrom(ctx context.Context, d *Drive, was time.Time) (bool, error) {
	return s.updateDrive(ctx, d, &was)
}

func (s *SQLiteStore) updateDrive(ctx context.Context, d *Drive, was *time.Time) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	in := *d
	if err := in.Validate(); err != nil {
		return false, err
	}
	in.TenantID = tid
	found := false
	err = s.inTx(ctx, "update storage drive", func(tx *sqlx.Tx) error {
		found = false
		err := checkRefs(ctx, tx, tid, in.ClientID, in.LocationID, PlacementOfDrive(&in), AllowedInAddOnly(KindDrive, nil, &in))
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
		return false, err
	}
	*d = in
	return true, nil
}

func (s *SQLiteStore) DeleteDrive(ctx context.Context, clientID, id string) (bool, error) {
	return s.deleteItem(ctx, "storage_drives", KindDrive, clientID, id)
}

func (s *SQLiteStore) ClientsWithItems(ctx context.Context) ([]string, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	err = s.db.SelectContext(ctx, &out, `SELECT client_id FROM storage_copies WHERE tenant_id = ?1
		UNION SELECT client_id FROM storage_drives WHERE tenant_id = ?1
		UNION SELECT client_id FROM storage_backups WHERE tenant_id = ?1 ORDER BY 1`, tid)
	return out, err
}

// ---- statuses

func (s *SQLiteStore) ListStatus(ctx context.Context, clientID string) ([]Status, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var rows []StatusRow
	q := "SELECT " + StatusColumns + " FROM storage_status WHERE tenant_id = ?"
	args := []any{tid}
	if clientID != "" {
		q += " AND client_id = ?"
		args = append(args, clientID)
	}
	if err := s.db.SelectContext(ctx, &rows, q+" ORDER BY client_id, kind, id", args...); err != nil {
		return nil, err
	}
	out := make([]Status, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ToStatus())
	}
	return out, nil
}

// itemExists is whether the tenant has the item of a status: a copy or drive of the client, or the client itself.
const sqliteItemExists = `CASE ?3
		WHEN 'copy' THEN EXISTS (SELECT 1 FROM storage_copies WHERE tenant_id = ?1 AND client_id = ?2 AND id = ?4)
			OR EXISTS (SELECT 1 FROM storage_backups WHERE tenant_id = ?1 AND client_id = ?2 AND id = ?4)
		WHEN 'drive' THEN EXISTS (SELECT 1 FROM storage_drives WHERE tenant_id = ?1 AND client_id = ?2 AND id = ?4)
		WHEN 'device' THEN ?4 = ?2 AND EXISTS (SELECT 1 FROM clients WHERE tenant_id = ?1 AND id = ?2)
		ELSE 0 END`

func (s *SQLiteStore) SaveReport(ctx context.Context, clientID string, items []Status) (map[string]Totals, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	prev := map[string]Totals{}
	err = s.inTx(ctx, "save storage report", func(tx *sqlx.Tx) error {
		clear(prev)
		for _, it := range items {
			var ok bool
			if err := tx.GetContext(ctx, &ok, "SELECT "+sqliteItemExists, tid, clientID, it.Kind, it.ID); err != nil {
				return err
			}
			if !ok {
				continue
			}
			var old string
			err := tx.GetContext(ctx, &old, "SELECT info FROM storage_status WHERE tenant_id = ? AND client_id = ? AND kind = ? AND id = ?",
				tid, clientID, it.Kind, it.ID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			prev[StatusKey(it.Kind, it.ID)] = TotalsOf(it.Kind, json.RawMessage(old))
			if _, err := tx.ExecContext(ctx, `INSERT INTO storage_status (tenant_id, client_id, kind, id, info, seen_at)
				VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (tenant_id, client_id, kind, id) DO UPDATE SET info = excluded.info,
				seen_at = excluded.seen_at`, tid, clientID, it.Kind, it.ID, string(it.Info), now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return prev, nil
}

func (s *SQLiteStore) SaveAccepts(ctx context.Context, clientID string, items []Status) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	now := s.now()
	return s.inTx(ctx, "save storage accepts", func(tx *sqlx.Tx) error {
		for _, it := range items {
			var ok bool
			if err := tx.GetContext(ctx, &ok, "SELECT "+sqliteItemExists, tid, clientID, it.Kind, it.ID); err != nil {
				return err
			}
			if !ok {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO storage_status (tenant_id, client_id, kind, id, accept, accepted_at)
				VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (tenant_id, client_id, kind, id) DO UPDATE SET accept = excluded.accept,
				accepted_at = excluded.accepted_at`, tid, clientID, it.Kind, it.ID, string(it.Accept), now); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *SQLiteStore) DeleteStatus(ctx context.Context, clientID, kind, id string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM storage_status WHERE tenant_id = ? AND client_id = ? AND kind = ? AND id = ?", tid, clientID, kind, id)
	return err
}

func (s *SQLiteStore) PruneStatus(ctx context.Context, before time.Time) (int64, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM storage_status WHERE tenant_id = ?
		AND (seen_at IS NULL OR seen_at < ?) AND (accepted_at IS NULL OR accepted_at < ?)`, tid, before.UTC(), before.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Backups is the BackupStore in the same database.
func (s *SQLiteStore) Backups() *BackupSQL {
	return &BackupSQL{
		InTx: func(ctx context.Context, label string, fn func(tx *sqlx.Tx, tid tenant.ID) error) error {
			tid, err := tenantOf(ctx)
			if err != nil {
				return err
			}
			return s.inTx(ctx, label, func(tx *sqlx.Tx) error { return fn(tx, tid) })
		},
		CheckRefs: func(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, clientID, locationID string, p Placement) error {
			return checkRefs(ctx, tx, tid, clientID, locationID, p, true)
		},
	}
}
