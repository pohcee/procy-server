package migration

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/migration/recordings"
	"github.com/pohcee/procy-server/db/migration/tunnel_activity"
	"github.com/pohcee/procy-server/db/sqlite"
)

// TestStepMigrationsInOrder checks that public ports (clients 008, tunnel_activity 004), tunnels between devices (clients 009,
// tunnel_activity 005, 006), access requests (clients 010-012), recorded terminal approvals (clients 013), door members (clients 014),
// agent access (clients 015), recorded desktop approvals (clients 016), SSH keys for the command line (clients 017), cloud storage (clients 018), operator-enabled features (clients 019), shared storage (clients 020), Procy storage (clients 021) and the approval of a recording (recordings 002) apply in that order, on a new file and on one a released server left (clients 007,
// tunnel_activity 001), and that each leaves its tables.
func TestStepMigrationsInOrder(t *testing.T) {
	cases := []struct {
		name     string
		released uint
		latest   uint
	}{
		{name: "clients", released: 7, latest: 27},
		{name: "tunnel_activity", released: 1, latest: 6},
		{name: "recordings", released: 1, latest: 3},
	}
	for _, c := range cases {
		fsys := clients.FS
		want := []string{"public_ports", "doors", "clients_delete_doors", "access_request_policies", "access_requests",
			"access_request_members", "door_members", "agent_settings", "agents", "agent_tokens", "agent_tools", "agent_calls",
			"agent_requests", "agent_request_counts", "shared_storage", "shared_storage_rules", "shared_storage_sessions",
			"organization_features", "feature_requests", "procy_storage_orgs", "procy_storage_logs", "device_profiles",
			"device_profile_targets", "device_settings", "device_settings_status", "clients_delete_device_settings", "doors_profile",
			"storage_copies_profile", "storage_drives_profile", "storage_folders", "storage_backups", "storage_backup_runs",
			"storage_backup_sets", "storage_backup_objects", "storage_backup_alerts", "clients_delete_backups", "direct_connections"}
		check := "SELECT name FROM sqlite_master WHERE type IN ('table','trigger','index') AND name = ?"
		switch c.name {
		case "tunnel_activity":
			fsys = tunnel_activity.FS
			want = []string{"public_port_openers", "tunnel_connections_tunnel"}
			check = "SELECT name FROM sqlite_master WHERE type IN ('table','index') AND name = ?"
		case "recordings":
			fsys = recordings.FS
			want = []string{"session_recordings", "session_recordings_access_request", "desktop_recording_parts"}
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

// TestRecordedTerminalMigration: clients 013 keeps the requests of release 1 as device requests, and going down keeps
// them while dropping the requests of other kinds, which the older table can't hold.
func TestRecordedTerminalMigration(t *testing.T) {
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "x.db"), sqlite.DataSourceOptions{})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, sqlite.MigrateTo(db, clients.FS, 12))
	_, err = db.Exec(`INSERT INTO access_requests (id, client_id, requested_by, service_host, service_port, reason, minutes,
		asked_minutes, state, created_at) VALUES ('old', 'c1', 'sam', '127.0.0.1', 22, 'x', 30, 45, 'approved', '2026-12-23T00:00:00Z')`)
	require.NoError(t, err)
	require.NoError(t, sqlite.Migrate(db, clients.FS))
	var kind string
	var port, asked int
	require.NoError(t, db.QueryRow(`SELECT kind, service_port, asked_minutes FROM access_requests WHERE id = 'old'`).Scan(&kind, &port, &asked))
	assert.Equal(t, "device", kind)
	assert.Equal(t, 22, port)
	assert.Equal(t, 45, asked, "what was asked is kept")
	_, err = db.Exec(`INSERT INTO access_requests (id, client_id, requested_by, service_host, service_port, kind,
		kind_service_port, reason, minutes, state, created_at) VALUES ('new', 'c1', 'sam', '', -1, 'recorded_terminal', 22,
		'x', 30, 'approved', '2026-12-23T00:00:00Z')`)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE access_request_policies SET recorded_terminal_only = 1`)
	require.NoError(t, err)

	require.NoError(t, sqlite.MigrateTo(db, clients.FS, 12))
	var ids []string
	require.NoError(t, db.Select(&ids, `SELECT id FROM access_requests`))
	assert.Equal(t, []string{"old"}, ids)
	require.NoError(t, db.QueryRow(`SELECT service_port, asked_minutes FROM access_requests WHERE id = 'old'`).Scan(&port, &asked))
	assert.Equal(t, 22, port)
	assert.Equal(t, 45, asked)
}
