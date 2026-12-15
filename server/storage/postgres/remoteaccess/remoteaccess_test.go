package remoteaccess

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/knownhosts"
	"github.com/pohcee/procy-server/server/preferences"
	"github.com/pohcee/procy-server/server/repotest"

	"github.com/pohcee/procy-server/server/storage/postgres"
	pgclients "github.com/pohcee/procy-server/server/storage/postgres/clients"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

var tables = []string{"client_credentials", "client_known_hosts", "user_preferences"}

// newDB returns a database with the users alice and bob in both tenants.
func newDB(t *testing.T) *pgtest.DB {
	t.Helper()
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	for _, tid := range []string{"a", "b"} {
		for _, user := range []string{"alice", "bob"} {
			tx := d.Owner.MustBegin()
			if tid == "b" { // a member of a second organization
				tx.MustExec("SELECT set_config('rport.join_account', $1, true)", user)
			}
			tx.MustExec("INSERT INTO users (tenant_id, username) VALUES ($1, $2)", tid, user)
			require.NoError(t, tx.Commit())
		}
	}
	return d
}

func TestCredentialsContract(t *testing.T) {
	repotest.Credentials(t, func(t *testing.T, keep *time.Duration) repotest.CredentialRepos {
		d := newDB(t)
		return repotest.CredentialRepos{Clients: pgclients.New(d.App, keep), Credentials: NewCredentials(d.App)}
	})
}

func TestKnownHostsContract(t *testing.T) {
	repotest.KnownHosts(t, func(t *testing.T, keep *time.Duration) repotest.KnownHostRepos {
		d := newDB(t)
		return repotest.KnownHostRepos{Clients: pgclients.New(d.App, keep), KnownHosts: NewKnownHosts(d.App)}
	})
}

func TestPreferencesContract(t *testing.T) {
	repotest.Preferences(t, func(t *testing.T) preferences.Store { return NewPreferences(newDB(t).App) })
}

var t0 = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

func record(clientID string) *credentials.Record {
	return &credentials.Record{Credential: credentials.Credential{ClientID: clientID, Type: credentials.TypeSSH, Username: "u",
		SecretKind: credentials.SecretNone, CreatedAt: t0, UpdatedAt: t0}}
}

// seed stores a row of every table in both tenants.
func seed(t *testing.T, d *pgtest.DB) {
	t.Helper()
	for _, ctx := range []context.Context{repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)} {
		require.NoError(t, pgclients.New(d.App, nil).Save(ctx, repotest.StoreClient("c1", nil)))
		require.NoError(t, NewCredentials(d.App).Insert(ctx, record("c1")))
		require.NoError(t, NewKnownHosts(d.App).Put(ctx, "c1", "127.0.0.1", 22, knownhosts.Key{PublicKey: []byte{1}, AddedAt: t0}, ""))
		_, err := NewPreferences(d.App).Merge(ctx, "alice", json.RawMessage(`{"theme":"dark"}`))
		require.NoError(t, err)
	}
}

func TestRLSBackstop(t *testing.T) {
	d := newDB(t)
	seed(t, d)
	for _, table := range tables {
		var tenants []string
		require.NoError(t, postgres.InTenant(repotest.Ctx(repotest.TenantA), d.App, func(tx *sqlx.Tx) error {
			return tx.Select(&tenants, "SELECT tenant_id FROM "+table)
		}))
		assert.Equal(t, []string{"a"}, tenants, table)
		var n int
		require.NoError(t, d.App.Get(&n, "SELECT count(*) FROM "+table))
		assert.Zero(t, n, table)
	}
}

func TestTenantDeleteCascades(t *testing.T) {
	d := newDB(t)
	seed(t, d)
	_, err := d.Owner.Exec("DELETE FROM tenants WHERE id = 'a'")
	require.NoError(t, err)
	for _, table := range tables {
		var tenants []string
		require.NoError(t, d.Owner.Select(&tenants, "SELECT tenant_id FROM "+table))
		assert.Equal(t, []string{"b"}, tenants, table)
	}
}

// Preferences follow their user: renamed and deleted with it, and refused for one who doesn't exist.
func TestPreferencesFollowTheUser(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	d.Owner.MustExec("INSERT INTO users (tenant_id, username) VALUES ('a', 'alice')")
	ctx, s := repotest.Ctx(repotest.TenantA), NewPreferences(d.App)
	_, err := s.Merge(ctx, "nobody", json.RawMessage(`{"theme":"dark"}`))
	require.ErrorIs(t, err, preferences.ErrUserNotFound)
	_, err = s.Merge(ctx, "alice", json.RawMessage(`{"theme":"dark"}`))
	require.NoError(t, err)

	inA := func(q string) {
		t.Helper()
		require.NoError(t, postgres.InTenant(ctx, d.App, func(tx *sqlx.Tx) error { _, err := tx.Exec(q); return err }))
	}
	inA("UPDATE users SET username = 'alicia' WHERE username = 'alice'")
	doc, err := s.Get(ctx, "alicia")
	require.NoError(t, err)
	assert.JSONEq(t, `{"theme":"dark"}`, string(doc))
	inA("DELETE FROM users WHERE username = 'alicia'")
	var n int
	require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM user_preferences"))
	assert.Zero(t, n)
}

// A device connected to a device process may have no clients row, only what it reported (client_state): credentials
// and known hosts can be stored for it, and the device reads as before.
func TestDeviceKnownFromItsReportOnly(t *testing.T) {
	d := newDB(t)
	ctx := repotest.Ctx(repotest.TenantA)
	for _, id := range []string{"c1", "c2"} {
		d.Owner.MustExec(`INSERT INTO client_state (tenant_id, client_id, client_auth_id, details, reported_at)
			VALUES ('a', $1, 'x', '{"name":"reported"}', now())`, id)
	}
	cl := pgclients.New(d.App, nil)
	before, err := cl.Get(ctx, "c1", nil)
	require.NoError(t, err)

	creds, hosts := NewCredentials(d.App), NewKnownHosts(d.App)
	require.NoError(t, creds.Insert(ctx, record("c1")))
	require.NoError(t, hosts.Put(ctx, "c2", "127.0.0.1", 22, knownhosts.Key{PublicKey: []byte{1}, AddedAt: t0}, ""))

	after, err := cl.Get(ctx, "c1", nil)
	require.NoError(t, err)
	repotest.AssertSameClient(t, before, after)
	all, err := cl.GetAll(ctx, nil)
	require.NoError(t, err)
	assert.Len(t, all, 2)

	for _, id := range []string{"c1", "c2"} {
		require.NoError(t, cl.Delete(ctx, id, nil))
	}
	for _, table := range []string{"client_credentials", "client_known_hosts", "clients", "client_state"} {
		var n int
		require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM "+table))
		assert.Zero(t, n, table)
	}
}
