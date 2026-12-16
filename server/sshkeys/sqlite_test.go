package sshkeys_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/sshkeys"
	"github.com/pohcee/procy-server/share/logger"
)

var quiet = logger.NewLogger("sshkeys", logger.LogOutput{}, logger.LogLevelError)

func newRepos(t *testing.T, keep *time.Duration) repotest.SSHKeyRepos {
	db, err := sqlite.New(filepath.Join(t.TempDir(), "clients.db"), migration.FS, sqlite.DataSourceOptions{WALEnabled: true, MaxOpenConnections: 10})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return repotest.SSHKeyRepos{Clients: clients.NewSQLiteStore(db, keep), SSHKeys: sshkeys.NewSQLiteStore(db, quiet)}
}

func TestSQLiteContract(t *testing.T) { repotest.SSHKeys(t, newRepos) }

// The SQLite storage doesn't know the users, so the store moves the rows itself, over what another user of the name left.
func TestSQLiteRename(t *testing.T) {
	r := newRepos(t, nil)
	s, ctx := r.SSHKeys, repotest.Ctx(repotest.TenantA)
	require.NoError(t, r.Clients.Save(ctx, repotest.StoreClient("c1", nil)))
	target := sshkeys.Target{ClientID: "c1", Host: "127.0.0.1", Port: 22}
	for _, user := range []string{"alice", "bob"} {
		require.NoError(t, s.Insert(ctx, user, repotest.SSHKeyRecord(user, false)))
		require.NoError(t, s.SetLastLogin(ctx, user, target, "login-"+user))
		require.NoError(t, s.SetForeignPassword(ctx, user, "mark-"+user))
	}
	require.NoError(t, s.Rename(ctx, "alice", "alice")) // nothing to do
	require.NoError(t, s.Rename(ctx, "alice", "bob"))
	check := func(ctx context.Context, user string, names []string, login, mark string) {
		t.Helper()
		keys, err := s.List(ctx, user)
		require.NoError(t, err)
		got := []string{}
		for _, k := range keys {
			got = append(got, k.Name)
		}
		assert.Equal(t, names, got)
		l, err := s.LastLogin(ctx, user, target)
		require.NoError(t, err)
		assert.Equal(t, login, l)
		m, err := s.ForeignPassword(ctx, user)
		require.NoError(t, err)
		assert.Equal(t, mark, m)
	}
	check(ctx, "bob", []string{"alice"}, "login-alice", "mark-alice")
	check(ctx, "alice", []string{}, "", "")
}
