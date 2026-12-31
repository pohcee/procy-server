package doors

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/doors/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/server/storage/postgres/migrate"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// insertGroup stores a door of tid with the entries c1 and c3 and the exit c2.
func insertGroup(t *testing.T, s doors.Store, tid tenant.ID) *doors.Door {
	t.Helper()
	d := storetest.NewDoor("group", "c1", "c2", 104)
	d.EntryClientIDs = []string{"c1", "c3"}
	require.NoError(t, s.Insert(repotest.Ctx(tid), d))
	return d
}

// Row-level security keeps the members of a tenant's doors apart too.
func TestMembersRowSecurity(t *testing.T) {
	d, s := newDB(t)
	ctx := context.Background()
	insertGroup(t, s, repotest.TenantA)

	var n int
	require.NoError(t, d.App.Get(&n, "SELECT count(*) FROM door_members"))
	assert.Zero(t, n, "without a tenant")
	require.NoError(t, postgres.InTenantID(ctx, d.App, repotest.TenantA, func(tx *sqlx.Tx) error {
		return tx.Get(&n, "SELECT count(*) FROM door_members")
	}))
	assert.Equal(t, 1, n, "A sees its member")
	require.NoError(t, postgres.InTenantID(ctx, d.App, repotest.TenantB, func(tx *sqlx.Tx) error {
		if err := tx.Get(&n, "SELECT count(*) FROM door_members"); err != nil {
			return err
		}
		assert.Zero(t, n, "B sees nothing of A")
		res, err := tx.Exec("DELETE FROM door_members WHERE tenant_id = 'a'")
		if err != nil {
			return err
		}
		rows, err := res.RowsAffected()
		assert.Zero(t, rows)
		return err
	}))
	err := postgres.InTenantID(ctx, d.App, repotest.TenantB, func(tx *sqlx.Tx) error {
		_, err := tx.Exec(`INSERT INTO door_members (tenant_id, door_id, client_id, role, position) VALUES ('a', 'x', 'c2', 'exit', 1)`)
		return err
	})
	assert.ErrorContains(t, err, "row-level security")
}

// A device process reads a door's members through its functions; without them it serves the first entry and exit
// only, and says so once.
func TestDeviceStoreMembers(t *testing.T) {
	d, app := newDB(t)
	door := insertGroup(t, app, repotest.TenantA)
	insertGroup(t, app, repotest.TenantB)
	s, _ := deviceStore(d)

	got, err := s.Door(ctxA, door.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, []string{"c1", "c3"}, got.Entries())
	list, err := s.EntryDoors(ctxA, "c3")
	require.NoError(t, err)
	require.Len(t, list, 1, "a further entry gets the door, only its organization's")
	assert.Equal(t, door.ID, list[0].ID)
	assert.True(t, list[0].IsEntry("c3"))

	for _, f := range slices.Concat(postgres.DoorMembersDeviceFunctions, postgres.DoorPathsDeviceFunctions) {
		_, err := d.Owner.Exec("REVOKE EXECUTE ON FUNCTION " + f + " FROM " + pgtest.DeviceRole)
		require.NoError(t, err)
	}
	logFile, err := os.Create(filepath.Join(t.TempDir(), "doors.log"))
	require.NoError(t, err)
	defer logFile.Close()
	s = NewDeviceStore(d.Device, logger.NewLogger("doors", logger.LogOutput{File: logFile}, logger.LogLevelInfo))
	for range 3 {
		got, err := s.Door(ctxA, door.ID)
		require.NoError(t, err)
		require.NotNil(t, got, "the door still works")
		assert.Equal(t, []string{"c1"}, got.Entries(), "with its first entry")
		s.Forget(repotest.TenantA, door.ID)
		after, err := s.EntryDoors(ctxA, "c3")
		require.NoError(t, err)
		assert.Empty(t, after)
	}
	out, err := os.ReadFile(logFile.Name())
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(out), "first entry and exit device only"), string(out))

	require.NoError(t, migrate.GrantDevice(context.Background(), d.Owner, pgtest.DeviceRole))
	s.Forget(repotest.TenantA, door.ID)
	list, err = s.EntryDoors(ctxA, "c3")
	require.NoError(t, err)
	assert.Len(t, list, 1)
}
