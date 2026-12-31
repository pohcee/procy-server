package doors

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/doors/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/server/storage/postgres/migrate"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

var quiet = logger.NewLogger("doors", logger.LogOutput{}, logger.LogLevelError)

// deviceStore is a DeviceStore on d's device role whose clock the test moves.
func deviceStore(d *pgtest.DB) (*DeviceStore, *time.Time) {
	s := NewDeviceStore(d.Device, quiet)
	now := time.Now()
	s.now = func() time.Time { return now }
	return s, &now
}

func names(list []doors.Door) []string {
	out := []string{}
	for _, d := range list {
		out = append(out, d.Name)
	}
	return out
}

func TestDeviceStoreReads(t *testing.T) {
	d, app := newDB(t)
	s, _ := deviceStore(d)
	one := insert(t, app, repotest.TenantA, "one", "c1", "c2", 104)
	insert(t, app, repotest.TenantA, "another entry", "c2", "c1", 104)
	insert(t, app, repotest.TenantB, "of b", "c1", "c2", 104)

	got, err := s.Door(ctxA, one.ID)
	require.NoError(t, err)
	want, err := app.Get(ctxA, one.ID)
	require.NoError(t, err)
	assert.Equal(t, want, got, "the same door as the application reads")
	list, err := s.EntryDoors(ctxA, "c1")
	require.NoError(t, err)
	assert.Equal(t, []doors.Door{*want}, list, "only those it is the entry of, only its organization's")
	list, err = s.EntryDoors(ctxA, "c3")
	require.NoError(t, err)
	assert.Empty(t, list)

	got, err = s.Door(ctxB, one.ID)
	require.NoError(t, err)
	assert.Nil(t, got, "another organization's door, also when A's is cached")
	got, err = s.Door(ctxA, "unknown")
	require.NoError(t, err)
	assert.Nil(t, got)

	_, err = s.Door(context.Background(), one.ID)
	assert.ErrorIs(t, err, tenant.ErrMissing)
	_, err = s.EntryDoors(context.Background(), "c1")
	assert.ErrorIs(t, err, tenant.ErrMissing)

	// what a caller does with an answer doesn't change the next one
	got, err = s.Door(ctxA, one.ID)
	require.NoError(t, err)
	got.Enabled, got.Sources[0] = false, "198.51.100.0/24"
	list, err = s.EntryDoors(ctxA, "c1")
	require.NoError(t, err)
	list[0].Sources[0] = "198.51.100.0/24"
	got, err = s.Door(ctxA, one.ID)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	list, err = s.EntryDoors(ctxA, "c1")
	require.NoError(t, err)
	assert.Equal(t, []doors.Door{*want}, list)
}

// A change that this process isn't told of is seen within 5 s: a door turned off, or deleted.
func TestDeviceStoreCachesAtMostFiveSeconds(t *testing.T) {
	d, app := newDB(t)
	s, now := deviceStore(d)
	off := insert(t, app, repotest.TenantA, "off", "c1", "c2", 104)
	gone := insert(t, app, repotest.TenantA, "gone", "c1", "c2", 105)
	read := func() (a, b *doors.Door, list []doors.Door) {
		t.Helper()
		var err error
		a, err = s.Door(ctxA, off.ID)
		require.NoError(t, err)
		b, err = s.Door(ctxA, gone.ID)
		require.NoError(t, err)
		list, err = s.EntryDoors(ctxA, "c1")
		require.NoError(t, err)
		return a, b, list
	}
	read()
	off.Enabled = false
	_, err := app.Update(ctxA, off)
	require.NoError(t, err)
	_, err = app.Delete(ctxA, gone.ID)
	require.NoError(t, err)

	*now = now.Add(5*time.Second - time.Millisecond)
	a, b, list := read()
	assert.True(t, a.Enabled, "cached")
	assert.NotNil(t, b)
	assert.Len(t, list, 2)

	*now = now.Add(time.Millisecond)
	a, b, list = read()
	assert.False(t, a.Enabled, "5 s after it was read")
	assert.Nil(t, b)
	require.Len(t, list, 1)
	assert.False(t, list[0].Enabled)

	// nothing expired is kept
	*now = now.Add(time.Minute)
	_, err = s.Door(ctxA, off.ID)
	require.NoError(t, err)
	assert.Len(t, s.doors, 1)
	assert.Empty(t, s.entries)
}

// After Forget nothing of the door is read from the cache, also not in the list of the entry it moved to.
func TestDeviceStoreForget(t *testing.T) {
	d, app := newDB(t)
	s, _ := deviceStore(d)
	door := insert(t, app, repotest.TenantA, "moves", "c1", "c2", 104)
	other := insert(t, app, repotest.TenantB, "of b", "c1", "c2", 104)
	for _, id := range []string{"c1", "c3"} {
		_, err := s.EntryDoors(ctxA, id)
		require.NoError(t, err)
	}
	_, err := s.Door(ctxA, door.ID)
	require.NoError(t, err)
	_, err = s.Door(ctxB, other.ID)
	require.NoError(t, err)

	door.EntryClientID, door.Enabled = "c3", false
	_, err = app.Update(ctxA, door)
	require.NoError(t, err)
	s.Forget(repotest.TenantA, door.ID)

	got, err := s.Door(ctxA, door.ID)
	require.NoError(t, err)
	assert.False(t, got.Enabled)
	list, err := s.EntryDoors(ctxA, "c1")
	require.NoError(t, err)
	assert.Empty(t, list)
	list, err = s.EntryDoors(ctxA, "c3")
	require.NoError(t, err)
	assert.Equal(t, []string{"moves"}, names(list))
	assert.Contains(t, s.doors, key{repotest.TenantB, other.ID}, "another organization's stays")
}

// What was being read while the door changed is not kept.
func TestDeviceStoreForgetDuringARead(t *testing.T) {
	d, app := newDB(t)
	s, _ := deviceStore(d)
	door := insert(t, app, repotest.TenantA, "changes", "c1", "c2", 104)
	s.loaded = func() { // between the read and keeping it
		s.loaded = nil
		door.Enabled = false
		_, err := app.Update(ctxA, door)
		require.NoError(t, err)
		s.Forget(repotest.TenantA, door.ID)
	}
	_, err := s.Door(ctxA, door.ID)
	require.NoError(t, err)
	got, err := s.Door(ctxA, door.ID)
	require.NoError(t, err)
	assert.False(t, got.Enabled)
}

// Until the functions are granted, a device process has no doors, and says once what to grant; after it, it has
// them without a restart.
func TestDeviceStoreWithoutTheGrant(t *testing.T) {
	d, app := newDB(t)
	door := insert(t, app, repotest.TenantA, "one", "c1", "c2", 104)
	for _, f := range slices.Concat(postgres.DoorsDeviceFunctions, postgres.DoorPathsDeviceFunctions) {
		_, err := d.Owner.Exec("REVOKE EXECUTE ON FUNCTION " + f + " FROM " + pgtest.DeviceRole)
		require.NoError(t, err)
	}
	logFile, err := os.Create(filepath.Join(t.TempDir(), "doors.log"))
	require.NoError(t, err)
	defer logFile.Close()
	s := NewDeviceStore(d.Device, logger.NewLogger("doors", logger.LogOutput{File: logFile}, logger.LogLevelInfo))
	for range 3 {
		got, err := s.Door(ctxA, door.ID)
		require.NoError(t, err)
		assert.Nil(t, got)
		list, err := s.EntryDoors(ctxA, "c1")
		require.NoError(t, err)
		assert.Empty(t, list)
	}
	out, err := os.ReadFile(logFile.Name())
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(out), "rportd migrate --grant-device-to"), string(out))

	require.NoError(t, migrate.GrantDevice(context.Background(), d.Owner, pgtest.DeviceRole))
	got, err := s.Door(ctxA, door.ID)
	require.NoError(t, err)
	assert.NotNil(t, got)
	list, err := s.EntryDoors(ctxA, "c1")
	require.NoError(t, err)
	assert.Len(t, list, 1)
}

// The device role reads doors only through its functions, and the functions leave the caller's tenant as it was.
func TestDeviceRoleReadsOnlyTheFunctions(t *testing.T) {
	d, app := newDB(t)
	door := insert(t, app, repotest.TenantA, "one", "c1", "c2", 104)
	denied := func(q string) {
		t.Helper()
		_, err := d.Device.Exec(q)
		var pe *pgconn.PgError
		assert.True(t, errors.As(err, &pe) && pe.Code == "42501", "%s: %v", q, err)
	}
	denied("SELECT 1 FROM doors")
	denied("INSERT INTO doors (tenant_id) VALUES ('a')")
	denied("UPDATE doors SET enabled = false")
	denied("DELETE FROM doors")
	denied("SELECT 1 FROM client_sessions")

	// of the functions that name doors or find a node, it may call exactly these
	var may []string
	require.NoError(t, d.Device.Select(&may, `SELECT p.oid::regprocedure::text FROM pg_proc p
		WHERE p.pronamespace = 'public'::regnamespace AND p.prosecdef AND has_function_privilege(p.oid, 'EXECUTE')
			AND (p.prosrc ~ '\m(doors|door_members)\M' OR p.proname = 'device_client_node') ORDER BY p.oid::regprocedure::text COLLATE "C"`))
	assert.Equal(t, []string{"device_client_node(text,text)", "device_door(text,text)", "device_door_members(text,text[])",
		"device_door_path(text,text)", "device_entry_doors(text,text)", "device_entry_doors_path(text,text)", "device_member_entry_doors(text,text)"}, may)

	tx := d.Device.MustBegin()
	defer func() { _ = tx.Rollback() }()
	tx.MustExec("SELECT set_config('rport.tenant_id', 'b', true)")
	for _, q := range []string{"SELECT count(*) FROM device_door('a', $1)", "SELECT count(*) FROM device_entry_doors('a', 'c1') WHERE id = $1",
		"SELECT count(*) + 1 FROM device_client_node('a', $1)",
		"SELECT count(*) FROM device_door_path('a', $1)", "SELECT count(*) FROM device_entry_doors_path('a', 'c1') WHERE id = $1"} {
		var n int
		require.NoError(t, tx.Get(&n, q, door.ID), q)
		assert.Equal(t, 1, n, q)
		var tid string
		require.NoError(t, tx.Get(&tid, "SELECT current_setting('rport.tenant_id')"))
		assert.Equal(t, "b", tid, q)
	}
	for _, q := range []string{"SELECT count(*) FROM device_door(NULL, $1)", "SELECT count(*) FROM device_entry_doors('b', 'c1') WHERE id = $1",
		"SELECT count(*) FROM device_door_path(NULL, $1)", "SELECT count(*) FROM device_entry_doors_path('b', 'c1') WHERE id = $1"} {
		var n int
		require.NoError(t, tx.Get(&n, q, door.ID), q)
		assert.Zero(t, n, q)
	}
}

// The doors service with this store: a door turned off is refused at once after Changed.
func TestServiceChangedForgets(t *testing.T) {
	d, app := newDB(t)
	s, _ := deviceStore(d)
	svc, err := doors.NewService(doors.ServiceOptions{Devices: s, Clients: noClients{}, Log: quiet})
	require.NoError(t, err)
	door := insert(t, app, repotest.TenantA, "one", "c1", "c2", 104)
	got, err := s.Door(ctxA, door.ID)
	require.NoError(t, err)
	require.True(t, got.Enabled)
	door.Enabled = false
	_, err = app.Update(ctxA, door)
	require.NoError(t, err)
	svc.Changed(ctxA, door.ID)
	got, err = s.Door(ctxA, door.ID)
	require.NoError(t, err)
	assert.False(t, got.Enabled)
}

// noClients is a node without live clients.
type noClients struct{}

func (noClients) GetActiveByID(context.Context, string) (*clientdata.Client, error) { return nil, nil }
func (noClients) GetByID(context.Context, string) (*clientdata.Client, error)       { return nil, nil }

// A device process reads how a door's connections go. Until it may, those of a door that may only be direct never go
// through the server: it doesn't have that door.
func TestDeviceStorePath(t *testing.T) {
	d, app := newDB(t)
	for i, path := range []string{"", session.PathDirectFirst, session.PathDirect} {
		door := storetest.NewDoor("door"+strconv.Itoa(i), "c1", "c2", 104+i)
		door.EntryClientIDs, door.Path = []string{"c1", "c3"}, path
		require.NoError(t, app.Insert(ctxA, door))
	}
	read := func(entry string) map[string]string {
		t.Helper()
		s, _ := deviceStore(d)
		list, err := s.EntryDoors(ctxA, entry)
		require.NoError(t, err)
		out := map[string]string{}
		for _, x := range list {
			assert.Equal(t, []string{"c1", "c3"}, x.Entries())
			one, err := s.Door(ctxA, x.ID)
			require.NoError(t, err)
			assert.Equal(t, x.Path, one.Path)
			out[x.Name] = x.Path
		}
		return out
	}
	for _, entry := range []string{"c1", "c3"} {
		assert.Equal(t, map[string]string{"door0": session.PathRelay, "door1": session.PathDirectFirst, "door2": session.PathDirect}, read(entry))
	}
	for _, f := range postgres.DoorPathsDeviceFunctions {
		_, err := d.Owner.Exec("REVOKE EXECUTE ON FUNCTION " + f + " FROM " + pgtest.DeviceRole)
		require.NoError(t, err)
	}
	for _, entry := range []string{"c1", "c3"} {
		assert.Equal(t, map[string]string{"door0": "", "door1": ""}, read(entry))
	}
}
