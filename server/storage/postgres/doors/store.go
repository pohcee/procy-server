// Package doors is the Postgres storage of the tunnels between devices (table doors, migration 2100): the application role's
// Store, and the read-only DeviceStore of device processes.
package doors

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/tenant"
)

// store is a doors.Store on the doors table, in transactions of the tenant of its context (row-level security).
type store struct {
	db           *sqlx.DB
	maxPerClient int
}

// NewStore returns a doors.Store on db (the application role, migrated) that keeps at most maxPerClient doors per
// entry client.
func NewStore(db *sqlx.DB, maxPerClient int) doors.Store {
	return &store{db: db, maxPerClient: maxPerClient}
}

// columns are what both the table and the device functions return.
const columns = `id, name, entry_client_id, listen, sources, exit_client_id, target, enabled, created_at, created_by,
	updated_at, updated_by`

// tableColumns are those of the table.
const tableColumns = columns + ", path, profile_id, profile_tunnel_id, profile_client_id"

// row is a Door as stored: Sources as JSON.
type row struct {
	doors.Door
	SourcesJSON string `db:"sources"`
}

func toRow(d *doors.Door) (row, error) {
	b, err := json.Marshal(d.Sources)
	if err != nil {
		return row{}, err
	}
	return row{Door: *d, SourcesJSON: string(b)}, nil
}

func (r row) door(tid tenant.ID) (doors.Door, error) {
	d := r.Door
	d.TenantID = tid
	d.Sources = []string{}
	if err := json.Unmarshal([]byte(r.SourcesJSON), &d.Sources); err != nil {
		return doors.Door{}, fmt.Errorf("doors: sources of %s: %w", d.ID, err)
	}
	d.CreatedAt, d.UpdatedAt = d.CreatedAt.In(time.UTC), d.UpdatedAt.In(time.UTC)
	return d, nil
}

// selectDoors returns the doors of tid that query finds.
func selectDoors(ctx context.Context, q sqlx.QueryerContext, tid tenant.ID, query string, args ...any) ([]doors.Door, error) {
	var rows []row
	if err := sqlx.SelectContext(ctx, q, &rows, query, args...); err != nil {
		return nil, fmt.Errorf("doors: %w", err)
	}
	out := make([]doors.Door, 0, len(rows))
	for _, r := range rows {
		d, err := r.door(tid)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// list returns the doors of the tenant of ctx for which where holds, with their members; $1 is the tenant.
func (s *store) list(ctx context.Context, where string, args ...any) (out []doors.Door, err error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		out, err = selectDoors(ctx, tx, tid, "SELECT "+tableColumns+" FROM doors WHERE tenant_id = $1"+where+` ORDER BY name COLLATE "C", id`,
			append([]any{string(tid)}, args...)...)
		if err != nil || len(out) == 0 {
			return err
		}
		var ms []doors.Member
		if err := tx.SelectContext(ctx, &ms, `SELECT door_id, client_id, role, position FROM door_members
			WHERE tenant_id = $1 AND door_id = ANY ($2)`, string(tid), doorIDs(out)); err != nil {
			return fmt.Errorf("doors: %w", err)
		}
		doors.WithMembers(out, ms)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *store) List(ctx context.Context) ([]doors.Door, error) { return s.list(ctx, "") }

func (s *store) ListByClient(ctx context.Context, clientID string) ([]doors.Door, error) {
	return s.list(ctx, ` AND (entry_client_id = $2 OR exit_client_id = $2 OR EXISTS (SELECT 1 FROM door_members m
		WHERE m.tenant_id = doors.tenant_id AND m.door_id = doors.id AND m.client_id = $2))`, clientID)
}

// doorIDs are the IDs of list.
func doorIDs(list []doors.Door) []string {
	out := make([]string, 0, len(list))
	for _, d := range list {
		out = append(out, d.ID)
	}
	return out
}

// entryOf is where a door has the client $2 as an entry.
const entryOf = `(entry_client_id = $2 OR EXISTS (SELECT 1 FROM door_members m
	WHERE m.tenant_id = doors.tenant_id AND m.door_id = doors.id AND m.client_id = $2 AND m.role = 'entry'))`

// writeMembers stores d's extras in place of what d's members were.
func writeMembers(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, d *doors.Door) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM door_members WHERE tenant_id = $1 AND door_id = $2", string(tid), d.ID); err != nil {
		return fmt.Errorf("doors: %w", err)
	}
	for _, m := range d.Extras() {
		if _, err := tx.ExecContext(ctx, `INSERT INTO door_members (tenant_id, door_id, client_id, role, position)
			VALUES ($1, $2, $3, $4, $5)`, string(tid), d.ID, m.ClientID, m.Role, m.Position); err != nil {
			return fmt.Errorf("doors: %w", err)
		}
	}
	return nil
}

func (s *store) Get(ctx context.Context, id string) (*doors.Door, error) {
	list, err := s.list(ctx, " AND id = $2", id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// lockDevices locks the clients rows of d's devices until tx ends: the doors of an entry client are written one at a
// time, so that its limit holds. The rows are locked in the order of their ids, so that two doors crossing each other
// don't wait for one another.
func lockDevices(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, d *doors.Door) error {
	var devices [][2]string
	for _, id := range d.Entries() {
		devices = append(devices, [2]string{"entry_client_ids", id})
	}
	for _, id := range d.Exits() {
		devices = append(devices, [2]string{"exit_client_ids", id})
	}
	devices[0][0], devices[len(d.Entries())][0] = "entry_client_id", "exit_client_id"
	slices.SortFunc(devices, func(a, b [2]string) int { return strings.Compare(a[1], b[1]) })
	for _, v := range devices {
		ok, err := postgres.LockClient(ctx, tx, tid, v[1])
		if err != nil {
			return fmt.Errorf("doors: client %q: %w", v[1], err)
		}
		if !ok {
			return errors2.APIError{Message: v[0] + ": no device " + v[1] + " in this organization",
				HTTPStatus: http.StatusBadRequest, ErrCode: "invalid_door"}
		}
	}
	return nil
}

// checkEntry refuses a door one of whose entry clients already has a door on d's listen address, or the most doors;
// d's own row doesn't count. The entry clients' rows are locked.
func (s *store) checkEntry(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, d *doors.Door) error {
	for _, entry := range d.Entries() {
		var has struct {
			Taken bool `db:"taken"`
			Doors int  `db:"doors"`
		}
		if err := tx.GetContext(ctx, &has, `SELECT coalesce(bool_or(listen = $3), false) AS taken, count(*) AS doors FROM doors
			WHERE tenant_id = $1 AND `+entryOf+` AND id <> $4`, string(tid), entry, d.Listen, d.ID); err != nil {
			return fmt.Errorf("doors: %w", err)
		}
		if has.Taken {
			return doors.ErrListenTaken
		}
		if has.Doors >= s.maxPerClient {
			return doors.ErrTooMany
		}
	}
	return nil
}

func writeError(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "doors_listen" {
		return doors.ErrListenTaken
	}
	if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "doors_profile" {
		return doors.ErrProfileHas
	}
	if err != nil {
		return fmt.Errorf("doors: %w", err)
	}
	return nil
}

// Insert validates d, gives it an ID when it has none, and stores it.
func (s *store) Insert(ctx context.Context, d *doors.Door) error {
	tid, err := postgres.TenantOf(ctx)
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
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		if err := lockDevices(ctx, tx, tid, &in); err != nil {
			return err
		}
		if in.ProfileID != "" { // before its own address counts as taken
			var has bool
			if err := tx.GetContext(ctx, &has, `SELECT EXISTS (SELECT 1 FROM doors WHERE tenant_id = $1 AND profile_id = $2
				AND profile_tunnel_id = $3 AND profile_client_id = $4)`, string(tid), in.ProfileID, in.ProfileTunnelID, in.ProfileClientID); err != nil {
				return fmt.Errorf("doors: %w", err)
			}
			if has {
				return doors.ErrProfileHas
			}
		}
		if err := s.checkEntry(ctx, tx, tid, &in); err != nil {
			return err
		}
		_, err := tx.NamedExecContext(ctx, `INSERT INTO doors (tenant_id, `+tableColumns+`) VALUES (:tenant_id, :id, :name,
			:entry_client_id, :listen, :sources, :exit_client_id, :target, :enabled, :created_at, :created_by,
			:updated_at, :updated_by, :path, :profile_id, :profile_tunnel_id, :profile_client_id)`, r)
		if err != nil {
			return writeError(err)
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
func (s *store) Update(ctx context.Context, d *doors.Door) (bool, error) {
	return s.update(ctx, d, nil)
}

func (s *store) UpdateFrom(ctx context.Context, d *doors.Door, was time.Time) (bool, error) {
	return s.update(ctx, d, &was)
}

func (s *store) update(ctx context.Context, d *doors.Door, was *time.Time) (found bool, err error) {
	tid, err := postgres.TenantOf(ctx)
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
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		var exists bool
		if err := tx.GetContext(ctx, &exists, "SELECT EXISTS (SELECT 1 FROM doors WHERE tenant_id = $1 AND id = $2)", string(tid), in.ID); err != nil {
			return fmt.Errorf("doors: %w", err)
		}
		if !exists {
			return nil
		}
		if err := lockDevices(ctx, tx, tid, &in); err != nil {
			return err
		}
		if was != nil {
			var same bool
			err := tx.GetContext(ctx, &same, "SELECT updated_at = $3 FROM doors WHERE tenant_id = $1 AND id = $2 FOR UPDATE",
				string(tid), in.ID, *was)
			if errors.Is(err, sql.ErrNoRows) || err == nil && !same {
				return nil
			}
			if err != nil {
				return fmt.Errorf("doors: %w", err)
			}
		}
		if err := s.checkEntry(ctx, tx, tid, &in); err != nil {
			return err
		}
		res, err := tx.NamedExecContext(ctx, `UPDATE doors SET name = :name, entry_client_id = :entry_client_id,
			listen = :listen, sources = :sources, exit_client_id = :exit_client_id, target = :target, enabled = :enabled, path = :path,
			updated_at = :updated_at, updated_by = :updated_by WHERE tenant_id = :tenant_id AND id = :id`, r)
		if err != nil {
			return writeError(err)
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

func (s *store) Delete(ctx context.Context, id string) (found bool, err error) {
	err = postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM doors WHERE tenant_id = current_setting('rport.tenant_id') AND id = $1", id)
		if err != nil {
			return fmt.Errorf("doors: %w", err)
		}
		n, err := res.RowsAffected()
		found = n > 0
		return err
	})
	return found && err == nil, err
}
