package doors

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// keepFor is the most time a DeviceStore answers from what it read before.
const keepFor = 5 * time.Second

// DeviceStore reads the doors in a device process (storage role "device") through device_entry_doors_path and
// device_door_path (migration 2690; those of 2110 without their grant), and keeps what it read for at most 5 s, so that each connection through a door doesn't ask the
// database. A door that isn't there isn't kept. While its role may not execute the functions (granted by
// migrate.GrantDevice), there are no doors; it logs once what to grant.
type DeviceStore struct {
	db  *sqlx.DB
	log *logger.Logger

	now    func() time.Time
	loaded func() // tests: runs between reading from the database and keeping it

	warned        atomic.Bool
	membersWarned atomic.Bool
	pathsWarned   atomic.Bool

	mu      sync.Mutex
	doors   map[key]kept
	entries map[key]kept // the doors of each entry client
	forgot  uint64       // counts Forget: what was read across one isn't kept
	swept   time.Time
}

// key is a door, or an entry client, of a tenant.
type key struct {
	tid tenant.ID
	id  string
}

// kept is what was read, and when the read began.
type kept struct {
	doors []doors.Door
	at    time.Time
}

var (
	_ doors.DeviceStore = (*DeviceStore)(nil)
	_ doors.Forgetter   = (*DeviceStore)(nil)
)

// NewDeviceStore returns a store on db, connected as the device role.
func NewDeviceStore(db *sqlx.DB, log *logger.Logger) *DeviceStore {
	return &DeviceStore{db: db, log: log, now: time.Now, doors: map[key]kept{}, entries: map[key]kept{}}
}

// CheckGrant logs what to grant when the role may not read the doors: once, at the start, instead of when the first
// client with doors connects. A role that gets the grant later serves doors without a restart.
func (s *DeviceStore) CheckGrant(ctx context.Context) {
	may, err := postgres.DeviceMayServeDoors(ctx, s.db)
	if err != nil {
		s.log.Infof("warning: checking whether this device role may read the tunnels between devices: %v", err)
		return
	}
	if !may {
		s.warnNotGranted()
	}
}

func (s *DeviceStore) warnNotGranted() {
	if s.warned.CompareAndSwap(false, true) {
		s.log.Infof("warning: this node serves no tunnels between devices: its database role may not read them yet. " +
			"Everything else works. Run \"rportd migrate --grant-device-to ROLE\", or set [doors] enabled = false")
	}
}

// EntryDoors returns the doors whose entry is entryClientID.
func (s *DeviceStore) EntryDoors(ctx context.Context, entryClientID string) ([]doors.Door, error) {
	return s.read(ctx, s.entries, entryClientID, "device_entry_doors", true)
}

// Door returns the door id, nil when unknown.
func (s *DeviceStore) Door(ctx context.Context, id string) (*doors.Door, error) {
	list, err := s.read(ctx, s.doors, id, "device_door", false)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// read returns what is kept in from of id, in the tenant of ctx, or what the function finds, and keeps that (nothing
// found only with keepEmpty: ids of doors come from the entry clients). The function is that of
// DoorPathsDeviceFunctions, which has the doors of all entries, or without its grant the one of before.
func (s *DeviceStore) read(ctx context.Context, from map[key]kept, id, function string, keepEmpty bool) ([]doors.Door, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	k, began := key{tid, id}, s.now()
	s.mu.Lock()
	v, ok := from[k]
	forgot := s.forgot
	s.mu.Unlock()
	if ok && !v.expired(began) {
		return clone(v.doors), nil
	}
	entries := keepEmpty
	list, err := selectDoors(ctx, s.db, tid, "SELECT "+columns+", path FROM "+function+"_path($1, $2)", string(tid), id)
	if notGranted(err) {
		list, err = selectDoors(ctx, s.db, tid, "SELECT "+columns+" FROM "+function+"($1, $2)", string(tid), id)
		if err == nil {
			s.warnPathsNotGranted()
		}
	} else {
		entries = false // it has them all
	}
	if notGranted(err) {
		s.warnNotGranted()
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if list, err = s.withMembers(ctx, tid, list, id, entries); err != nil {
		return nil, err
	}
	if s.loaded != nil {
		s.loaded()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep(began)
	if len(list) == 0 && !keepEmpty {
		delete(from, k)
	} else if s.forgot == forgot {
		from[k] = kept{doors: clone(list), at: began}
	}
	return list, nil
}

// withMembers adds the members of list's doors, and for an entry client's list (entries) the doors of which entryID
// is an entry after the first. Without the grant of DoorMembersDeviceFunctions, each door has its first entry and
// exit only, and that is logged once.
func (s *DeviceStore) withMembers(ctx context.Context, tid tenant.ID, list []doors.Door, entryID string, entries bool) ([]doors.Door, error) {
	if entries {
		more, err := selectDoors(ctx, s.db, tid, "SELECT "+columns+" FROM device_member_entry_doors($1, $2)", string(tid), entryID)
		if notGranted(err) {
			s.warnMembersNotGranted()
			doors.WithMembers(list, nil)
			return list, nil
		}
		if err != nil {
			return nil, err
		}
		for _, d := range more {
			if !slices.ContainsFunc(list, func(x doors.Door) bool { return x.ID == d.ID }) {
				list = append(list, d)
			}
		}
	}
	if len(list) == 0 {
		return list, nil
	}
	var ms []doors.Member
	err := s.db.SelectContext(ctx, &ms, `SELECT door_id, client_id, role, position FROM device_door_members($1, $2)`,
		string(tid), doorIDs(list))
	if notGranted(err) {
		s.warnMembersNotGranted()
		ms = nil
	} else if err != nil {
		return nil, fmt.Errorf("doors: %w", err)
	}
	doors.WithMembers(list, ms)
	return list, nil
}

func (s *DeviceStore) warnMembersNotGranted() {
	if s.membersWarned.CompareAndSwap(false, true) {
		s.log.Infof("warning: this node serves each tunnel between devices with its first entry and exit device only: its " +
			"database role may not read the others yet. Grant them with \"rportd migrate --grant-device-to ROLE\" of this " +
			"release, then update every node (the upgrade notes of the Postgres docs)")
	}
}

func (s *DeviceStore) warnPathsNotGranted() {
	if s.pathsWarned.CompareAndSwap(false, true) {
		s.log.Infof("warning: this node sends the connections of tunnels between devices through the server, and serves no " +
			"tunnel that may only be direct: its database role may not read how they go yet. Run \"rportd migrate " +
			"--grant-device-to ROLE\" of this release")
	}
}

// Forget implements doors.Forgetter. It drops the lists of all entry clients of tid: the door may have moved to one
// whose list doesn't have it.
func (s *DeviceStore) Forget(tid tenant.ID, doorID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgot++
	delete(s.doors, key{tid, doorID})
	for k := range s.entries {
		if k.tid == tid {
			delete(s.entries, k)
		}
	}
}

// sweep drops what expired, at most every keepFor; with s.mu held.
func (s *DeviceStore) sweep(now time.Time) {
	if now.Sub(s.swept) < keepFor {
		return
	}
	s.swept = now
	for _, m := range []map[key]kept{s.doors, s.entries} {
		for k, v := range m {
			if v.expired(now) {
				delete(m, k)
			}
		}
	}
}

func (v kept) expired(now time.Time) bool { return now.Sub(v.at) >= keepFor }

// clone copies the doors, their sources and their devices: callers may change what they get.
func clone(list []doors.Door) []doors.Door {
	out := slices.Clone(list)
	for i := range out {
		out[i].Sources = slices.Clone(out[i].Sources)
		out[i].EntryClientIDs = slices.Clone(out[i].EntryClientIDs)
		out[i].ExitClientIDs = slices.Clone(out[i].ExitClientIDs)
	}
	return out
}

// notGranted: the role may not execute the function, or the database doesn't have it yet.
func notGranted(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "42501" || pe.Code == "42883")
}
