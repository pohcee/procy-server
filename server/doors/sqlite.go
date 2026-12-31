package doors

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore is the Store in the clients database (migration clients/009_doors), whose trigger deletes the doors
// of a deleted device. It is also the DeviceStore of a standalone server.
type SQLiteStore struct {
	db           *sqlx.DB
	maxPerClient int
	log          *logger.Logger
}

var (
	_ Store       = (*SQLiteStore)(nil)
	_ DeviceStore = (*SQLiteStore)(nil)
)

// NewSQLiteStore returns a store on an opened, migrated clients database that keeps at most maxPerClient doors per
// entry client.
func NewSQLiteStore(db *sqlx.DB, maxPerClient int, l *logger.Logger) *SQLiteStore {
	return &SQLiteStore{db: db, maxPerClient: maxPerClient, log: l}
}

const sqliteColumns = `tenant_id, id, name, entry_client_id, listen, sources, exit_client_id, target, enabled,
	created_at, created_by, updated_at, updated_by, profile_id, profile_tunnel_id, profile_client_id, path`

// row is a Door as stored: Sources as JSON text.
type row struct {
	Door
	SourcesJSON string `db:"sources"`
}

func toRow(d *Door) (row, error) {
	b, err := json.Marshal(d.Sources)
	if err != nil {
		return row{}, err
	}
	return row{Door: *d, SourcesJSON: string(b)}, nil
}

func (r row) door() (Door, error) {
	d := r.Door
	if err := json.Unmarshal([]byte(r.SourcesJSON), &d.Sources); err != nil {
		return Door{}, fmt.Errorf("doors: sources of %s: %w", d.ID, err)
	}
	if d.Sources == nil {
		d.Sources = []string{}
	}
	return d, nil
}

func tenantOf(ctx context.Context) (tenant.ID, error) {
	id, err := tenant.FromContext(ctx)
	if err != nil {
		return "", fmt.Errorf("doors: %w", err)
	}
	return id, nil
}

func (s *SQLiteStore) selectDoors(ctx context.Context, where string, args ...any) ([]Door, error) {
	var rows []row
	if err := s.db.SelectContext(ctx, &rows, "SELECT "+sqliteColumns+" FROM doors WHERE "+where+" ORDER BY name, id", args...); err != nil {
		return nil, err
	}
	out := make([]Door, 0, len(rows))
	for _, r := range rows {
		d, err := r.door()
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if len(out) == 0 {
		return out, nil
	}
	ids := make([]any, 0, len(out)+1)
	ids = append(ids, out[0].TenantID)
	marks := make([]string, 0, len(out))
	for _, d := range out {
		ids = append(ids, d.ID)
		marks = append(marks, "?")
	}
	var ms []Member
	if err := s.db.SelectContext(ctx, &ms, `SELECT door_id, client_id, role, position FROM door_members
		WHERE tenant_id = ? AND door_id IN (`+strings.Join(marks, ", ")+`)`, ids...); err != nil {
		return nil, err
	}
	WithMembers(out, ms)
	return out, nil
}

// sqliteOfClient is where a door has the client $2 (a numbered parameter) as a device; sqliteEntryOf as an entry.
const (
	sqliteOfClient = `(entry_client_id = ?2 OR exit_client_id = ?2 OR EXISTS (SELECT 1 FROM door_members m
		WHERE m.tenant_id = doors.tenant_id AND m.door_id = doors.id AND m.client_id = ?2))`
	sqliteEntryOf = `(entry_client_id = ?2 OR EXISTS (SELECT 1 FROM door_members m
		WHERE m.tenant_id = doors.tenant_id AND m.door_id = doors.id AND m.client_id = ?2 AND m.role = 'entry'))`
)

// writeMembers stores d's extras in place of what d's members were.
func writeMembers(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, d *Door) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM door_members WHERE tenant_id = ? AND door_id = ?", tid, d.ID); err != nil {
		return err
	}
	for _, m := range d.Extras() {
		if _, err := tx.ExecContext(ctx, `INSERT INTO door_members (tenant_id, door_id, client_id, role, position)
			VALUES (?, ?, ?, ?, ?)`, tid, d.ID, m.ClientID, m.Role, m.Position); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) List(ctx context.Context) ([]Door, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	return s.selectDoors(ctx, "tenant_id = ?", tid)
}

func (s *SQLiteStore) ListByClient(ctx context.Context, clientID string) ([]Door, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	return s.selectDoors(ctx, "tenant_id = ?1 AND "+sqliteOfClient, tid, clientID)
}

// EntryDoors is the doors whose entry is entryClientID.
func (s *SQLiteStore) EntryDoors(ctx context.Context, entryClientID string) ([]Door, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	return s.selectDoors(ctx, "tenant_id = ?1 AND "+sqliteEntryOf, tid, entryClientID)
}

func (s *SQLiteStore) Get(ctx context.Context, id string) (*Door, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.selectDoors(ctx, "tenant_id = ? AND id = ?", tid, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// Door is Get, for the device side.
func (s *SQLiteStore) Door(ctx context.Context, id string) (*Door, error) {
	return s.Get(ctx, id)
}

// checkEntry refuses a door one of whose entry clients already has the most doors, or a door on d's listen address;
// d's own row doesn't count.
func (s *SQLiteStore) checkEntry(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, d *Door) error {
	for _, entry := range d.Entries() {
		var has struct {
			Taken bool `db:"taken"`
			Doors int  `db:"doors"`
		}
		if err := tx.GetContext(ctx, &has, `SELECT coalesce(max(listen = ?3), 0) AS taken, count(*) AS doors FROM doors
			WHERE tenant_id = ?1 AND `+sqliteEntryOf+` AND id <> ?4`, tid, entry, d.Listen, d.ID); err != nil {
			return err
		}
		if has.Taken {
			return ErrListenTaken
		}
		if has.Doors >= s.maxPerClient {
			return ErrTooMany
		}
	}
	return nil
}

func uniqueViolation(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		if strings.Contains(err.Error(), "profile_id") {
			return ErrProfileHas
		}
		return ErrListenTaken
	}
	return err
}

// Insert validates d, gives it an ID when it has none, and stores it.
func (s *SQLiteStore) Insert(ctx context.Context, d *Door) error {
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
	r, err := toRow(&in)
	if err != nil {
		return err
	}
	err = sqlite.InTx(ctx, s.db, "insert door", s.log, func(tx *sqlx.Tx) error {
		if in.ProfileID != "" { // before its own address counts as taken
			var has bool
			if err := tx.GetContext(ctx, &has, `SELECT EXISTS (SELECT 1 FROM doors WHERE tenant_id = ? AND profile_id = ?
				AND profile_tunnel_id = ? AND profile_client_id = ?)`, tid, in.ProfileID, in.ProfileTunnelID, in.ProfileClientID); err != nil {
				return err
			}
			if has {
				return ErrProfileHas
			}
		}
		if err := s.checkEntry(ctx, tx, tid, &in); err != nil {
			return err
		}
		_, err := tx.NamedExecContext(ctx, `INSERT INTO doors (`+sqliteColumns+`) VALUES (:tenant_id, :id, :name,
			:entry_client_id, :listen, :sources, :exit_client_id, :target, :enabled, :created_at, :created_by,
			:updated_at, :updated_by, :profile_id, :profile_tunnel_id, :profile_client_id, :path)`, r)
		if err != nil {
			return uniqueViolation(err)
		}
		return writeMembers(ctx, tx, tid, &in)
	})
	if err != nil {
		return err
	}
	*d = in
	return nil
}

// Update validates d and stores it over the door of its ID; CreatedAt and CreatedBy stay.
func (s *SQLiteStore) Update(ctx context.Context, d *Door) (bool, error) {
	return s.update(ctx, d, nil)
}

func (s *SQLiteStore) UpdateFrom(ctx context.Context, d *Door, was time.Time) (bool, error) {
	return s.update(ctx, d, &was)
}

func (s *SQLiteStore) update(ctx context.Context, d *Door, was *time.Time) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	in := *d
	if err := in.Validate(); err != nil {
		return false, err
	}
	in.TenantID = tid
	r, err := toRow(&in)
	if err != nil {
		return false, err
	}
	found := false
	err = sqlite.InTx(ctx, s.db, "update door", s.log, func(tx *sqlx.Tx) error {
		found = false
		var at []time.Time
		if err := tx.SelectContext(ctx, &at, "SELECT updated_at FROM doors WHERE tenant_id = ? AND id = ?", tid, in.ID); err != nil {
			return err
		}
		if len(at) == 0 || was != nil && !at[0].Equal(*was) {
			return nil
		}
		if err := s.checkEntry(ctx, tx, tid, &in); err != nil {
			return err
		}
		res, err := tx.NamedExecContext(ctx, `UPDATE doors SET name = :name, entry_client_id = :entry_client_id,
			listen = :listen, sources = :sources, exit_client_id = :exit_client_id, target = :target, enabled = :enabled, path = :path,
			updated_at = :updated_at, updated_by = :updated_by WHERE tenant_id = :tenant_id AND id = :id`, r)
		if err != nil {
			return uniqueViolation(err)
		}
		n, err := res.RowsAffected()
		if found = n > 0; err != nil || !found {
			return err
		}
		return writeMembers(ctx, tx, tid, &in)
	})
	if err != nil {
		return false, err
	}
	if found {
		*d = in
	}
	return found, nil
}

func (s *SQLiteStore) Delete(ctx context.Context, id string) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, "DELETE FROM doors WHERE tenant_id = ? AND id = ?", tid, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
