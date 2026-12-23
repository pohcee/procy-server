package migration

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/migration/tunnel_activity"
	"github.com/pohcee/procy-server/db/sqlite"
)

// TestStepMigrationsInOrder checks that public ports (clients 008, tunnel_activity 004), tunnels between devices (clients 009,
// tunnel_activity 005), access requests (clients 010, 011, 012) and door members (clients 014) apply in that order, on a new file and on one a released server left (clients 007,
// tunnel_activity 001), and that each leaves its tables.
func TestStepMigrationsInOrder(t *testing.T) {
	cases := []struct {
		name     string
		released uint
		latest   uint
	}{
		{name: "clients", released: 7, latest: 14},
		{name: "tunnel_activity", released: 1, latest: 5},
	}
	for _, c := range cases {
		fsys := clients.FS
		want := []string{"public_ports", "doors", "clients_delete_doors", "access_request_policies", "access_requests",
			"access_request_members", "door_members"}
		check := "SELECT name FROM sqlite_master WHERE type IN ('table','trigger') AND name = ?"
		if c.name == "tunnel_activity" {
			fsys = tunnel_activity.FS
			want = []string{"public_port_openers", "tunnel_connections_tunnel"}
			check = "SELECT name FROM sqlite_master WHERE type IN ('table','index') AND name = ?"
		}
		for _, from := range []uint{0, c.released} {
			t.Run(fmt.Sprintf("%s from %d", c.name, from), func(t *testing.T) {
				db, err := sqlite.Open(filepath.Join(t.TempDir(), "x.db"), sqlite.DataSourceOptions{})
				require.NoError(t, err)
				defer db.Close()
				if from > 0 {
					require.NoError(t, sqlite.MigrateTo(db, fsys, from))
					var v uint
					require.NoError(t, db.Get(&v, "SELECT version FROM schema_migrations"))
					require.Equal(t, from, v)
				}
				// what the server runs at start
				require.NoError(t, sqlite.Migrate(db, fsys))
				var v uint
				require.NoError(t, db.Get(&v, "SELECT version FROM schema_migrations"))
				assert.Equal(t, c.latest, v)
				for _, name := range want {
					var got string
					assert.NoError(t, db.Get(&got, check, name), name)
				}
				// and down again, one at a time, newest first: doors go before public ports
				for v := c.latest - 1; v >= c.released; v-- {
					// a number kept for a migration that isn't here yet (clients 013, recorded terminal) is skipped
					if m, _ := fs.Glob(fsys, fmt.Sprintf("%03d_*.up.sql", v)); len(m) == 0 {
						continue
					}
					require.NoError(t, sqlite.MigrateTo(db, fsys, v), "down to %d", v)
				}
			})
		}
	}
}
