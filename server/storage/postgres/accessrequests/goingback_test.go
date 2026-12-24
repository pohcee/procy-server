package accessrequests

import (
	"context"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/server/storage/postgres/migrate"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// goingBackSQL is the SQL of docs/content/self-hosting/postgres.md "Going back from 0.36 to 0.35", as written there.
func goingBackSQL(t *testing.T) string { return goingBackSQLFrom(t, "0.36", "0.35") }

// goingBackSQLFrom is the SQL of docs/content/self-hosting/postgres.md "Going back from <from> to <to>".
func goingBackSQLFrom(t *testing.T, from, to string) string {
	t.Helper()
	doc, err := os.ReadFile("../../../../docs/content/self-hosting/postgres.md")
	require.NoError(t, err)
	m := regexp.MustCompile("(?s)```sql\n(\\s*-- Going back from " + regexp.QuoteMeta(from) + " to " + regexp.QuoteMeta(to) +
		".*?)```").FindSubmatch(doc)
	require.NotNil(t, m, "the docs have the block")
	var lines []string
	for _, l := range strings.Split(string(m[1]), "\n") {
		lines = append(lines, strings.TrimPrefix(l, "   "))
	}
	return strings.Join(lines, "\n")
}

// The SQL of the docs for going back to 0.35 does, for every organization at once and as the schema owner (to whom
// row-level security applies), what the SQLite migrations clients 013 and 015 do going back (L4).
func TestGoingBackTo035AsTheDocsSay(t *testing.T) {
	ctx := context.Background()
	d := pgtest.NewEmpty(t)
	suffix := strings.TrimPrefix(d.Name, "t_")
	owner, app := "own_"+suffix, "app_"+suffix
	for _, q := range []string{
		"CREATE ROLE " + owner + " LOGIN PASSWORD 'pw' NOSUPERUSER NOBYPASSRLS",
		"CREATE ROLE " + app + " LOGIN PASSWORD 'pw' NOSUPERUSER NOBYPASSRLS",
		"ALTER DATABASE " + d.Name + " OWNER TO " + owner,
		"ALTER SCHEMA public OWNER TO " + owner,
	} {
		_, err := d.Owner.Exec(q)
		require.NoError(t, err, q)
	}
	t.Cleanup(func() {
		_, _ = d.Owner.Exec("ALTER DATABASE " + d.Name + " OWNER TO CURRENT_USER")
		_, _ = d.Owner.Exec("REASSIGN OWNED BY " + owner + " TO CURRENT_USER")
		_, _ = d.Owner.Exec("DROP OWNED BY " + owner + ", " + app + " CASCADE")
		_, _ = d.Owner.Exec("DROP ROLE IF EXISTS " + app)
		_, _ = d.Owner.Exec("DROP ROLE IF EXISTS " + owner)
	})
	u, err := url.Parse(d.OwnerURL)
	require.NoError(t, err)
	u.User = url.UserPassword(owner, "pw")
	ownerDB, err := postgres.Open(ctx, u.String())
	require.NoError(t, err)
	t.Cleanup(func() { ownerDB.Close() })
	_, err = migrate.Up(ctx, ownerDB)
	require.NoError(t, err)

	// set up as a superuser: two organizations, acme requiring recorded terminals in a group, beta not
	for _, q := range []string{
		`INSERT INTO tenants (id, name) VALUES ('acme', 'Acme'), ('beta', 'Beta')`,
		`INSERT INTO access_request_policies (tenant_id, group_id, max_minutes, updated_by, recorded_terminal_only)
			VALUES ('acme', 'site', 60, 'admin', true), ('beta', 'site', 60, 'admin', false)`,
		`INSERT INTO agents (tenant_id, id, name, rate_per_minute, max_concurrent, created_by, updated_by)
			VALUES ('acme', 'a1', 'ops', 30, 2, 'admin', 'admin'), ('beta', 'b1', 'ops', 30, 2, 'admin', 'admin')`,
		`INSERT INTO agent_settings (tenant_id, enabled, updated_by) VALUES ('acme', true, 'admin'), ('beta', true, 'admin')`,
		`INSERT INTO agent_requests (tenant_id, request_id, agent_id, purpose, client_id)
			VALUES ('beta', 'filed-running', 'b1', 'window', 'c1'), ('beta', 'filed-pending', 'b1', 'call', 'c1')`,
	} {
		_, err := d.Owner.Exec(q)
		require.NoError(t, err, q)
	}
	add := func(org, id, by, kind, state string) {
		q := `INSERT INTO access_requests (tenant_id, id, client_id, requested_by, kind, service_port, reason, minutes, state,
			decided_by, starts_at, ends_at) VALUES ($1, $2, 'c1', $3, $4, $5, 'x', 60, $6, 'admin',
			CASE WHEN $6 = 'approved' THEN now() END, CASE WHEN $6 = 'approved' THEN now() + interval '1 hour' END)`
		port := 0
		if kind != "device" {
			port = -1
		}
		_, err := d.Owner.Exec(q, org, id, by, kind, port, state)
		require.NoError(t, err, id)
	}
	add("acme", "strict-running", "sam", "device", "approved")
	add("acme", "strict-pending", "sam", "device", "pending")
	add("acme", "terminal-running", "sam", "recorded_terminal", "approved")
	add("acme", "agent-running", "agent:ops/a1", "device", "approved")
	add("acme", "agent-pending", "agent:ops/a1", "device", "pending")
	add("beta", "other-running", "sam", "device", "approved")
	add("beta", "filed-running", "agent:ops/b1", "device", "approved")
	add("beta", "filed-pending", "agent:ops/b1", "device", "pending")

	_, err = ownerDB.Exec(goingBackSQL(t))
	require.NoError(t, err)

	got := map[string]string{}
	rows, err := d.Owner.Queryx(`SELECT id, CASE WHEN ended_at IS NOT NULL THEN 'ended' ELSE state END FROM access_requests`)
	require.NoError(t, err)
	for rows.Next() {
		var id, st string
		require.NoError(t, rows.Scan(&id, &st))
		got[id] = st
	}
	require.NoError(t, rows.Close())
	assert.Equal(t, map[string]string{
		"strict-running":   "ended",     // its organization required recorded terminals
		"strict-pending":   "pending",   // decided again
		"terminal-running": "approved",  // lets nothing through in 0.35
		"agent-running":    "ended",     // agents are gone
		"agent-pending":    "cancelled", //nolint:misspell // the state's name
		"other-running":    "approved",  // no such group in its organization
		"filed-running":    "ended",
		"filed-pending":    "cancelled", //nolint:misspell // the state's name
	}, got)
	var on int
	require.NoError(t, d.Owner.Get(&on, `SELECT count(*) FROM access_request_policies WHERE recorded_terminal_only`))
	assert.Zero(t, on, "the setting is off")
	require.NoError(t, d.Owner.Get(&on, `SELECT count(*) FROM agent_settings WHERE enabled`))
	assert.Zero(t, on, "agent access is off")
	var forced int
	require.NoError(t, d.Owner.Get(&forced, `SELECT count(*) FROM pg_class WHERE relname IN ('access_requests',
		'access_request_policies', 'agent_requests', 'agent_settings') AND relforcerowsecurity`))
	assert.Equal(t, 4, forced, "row-level security is forced again")
}

// ownedDatabase is a migrated database whose schema has an owner without superuser rights, to whom row-level
// security applies, as on a real server; it returns the database (as a superuser) and a connection as that owner.
func ownedDatabase(t *testing.T) (*pgtest.DB, *sqlx.DB) {
	t.Helper()
	ctx := context.Background()
	d := pgtest.NewEmpty(t)
	suffix := strings.TrimPrefix(d.Name, "t_")
	owner, app := "own_"+suffix, "app_"+suffix
	for _, q := range []string{
		"CREATE ROLE " + owner + " LOGIN PASSWORD 'pw' NOSUPERUSER NOBYPASSRLS",
		"CREATE ROLE " + app + " LOGIN PASSWORD 'pw' NOSUPERUSER NOBYPASSRLS",
		"ALTER DATABASE " + d.Name + " OWNER TO " + owner,
		"ALTER SCHEMA public OWNER TO " + owner,
	} {
		_, err := d.Owner.Exec(q)
		require.NoError(t, err, q)
	}
	t.Cleanup(func() {
		_, _ = d.Owner.Exec("ALTER DATABASE " + d.Name + " OWNER TO CURRENT_USER")
		_, _ = d.Owner.Exec("REASSIGN OWNED BY " + owner + " TO CURRENT_USER")
		_, _ = d.Owner.Exec("DROP OWNED BY " + owner + ", " + app + " CASCADE")
		_, _ = d.Owner.Exec("DROP ROLE IF EXISTS " + app)
		_, _ = d.Owner.Exec("DROP ROLE IF EXISTS " + owner)
	})
	u, err := url.Parse(d.OwnerURL)
	require.NoError(t, err)
	u.User = url.UserPassword(owner, "pw")
	ownerDB, err := postgres.Open(ctx, u.String())
	require.NoError(t, err)
	t.Cleanup(func() { ownerDB.Close() })
	_, err = migrate.Up(ctx, ownerDB)
	require.NoError(t, err)
	return d, ownerDB
}

// The SQL of the docs for going back to 0.37 does, for every organization at once and as the schema owner, what the
// SQLite migration clients 016 does going back: what 0.37 doesn't know ends, and nothing that runs or waits allows more
// there.
func TestGoingBackTo037AsTheDocsSay(t *testing.T) {
	d, ownerDB := ownedDatabase(t)
	for _, q := range []string{
		`INSERT INTO tenants (id, name) VALUES ('desk', 'Desk'), ('both', 'Both'), ('plain', 'Plain'), ('mix', 'Mix')`,
		`INSERT INTO access_request_policies (tenant_id, group_id, max_minutes, updated_by, recorded_terminal_only, recorded_kind)
			VALUES ('desk', 'site', 60, 'admin', true, 'recorded_desktop'), ('both', 'site', 60, 'admin', true, 'recorded_session'),
			('plain', 'site', 60, 'admin', false, ''), ('mix', 'a', 60, 'admin', true, 'recorded_desktop'),
			('mix', 'b', 60, 'admin', true, '')`,
	} {
		_, err := d.Owner.Exec(q)
		require.NoError(t, err, q)
	}
	want := map[string]string{}
	for _, org := range []string{"desk", "both", "plain", "mix"} {
		for _, kind := range []string{"device", "recorded_terminal", "recorded_desktop", "recorded_session"} {
			for _, state := range []string{"approved", "pending"} {
				id := org + "/" + kind + "/" + state
				port := 0
				if kind != "device" {
					port = -1
				}
				_, err := d.Owner.Exec(`INSERT INTO access_requests (tenant_id, id, client_id, requested_by, kind, service_port,
					reason, minutes, state, decided_by, starts_at, ends_at) VALUES ($1, $2, 'c1', 'sam', $3, $4, 'x', 60, $5, 'admin',
					CASE WHEN $5 = 'approved' THEN now() END, CASE WHEN $5 = 'approved' THEN now() + interval '1 hour' END)`,
					org, id, kind, port, state)
				require.NoError(t, err, id)
				want[id] = state
				switch {
				case kind == "recorded_desktop" || kind == "recorded_session",
					org == "desk" || org == "mix": // 0.37 would read it as of a terminal
					want[id] = map[string]string{"approved": "ended", "pending": "cancelled"}[state] //nolint:misspell // the state's name
				}
			}
		}
	}

	_, err := ownerDB.Exec(goingBackSQLFrom(t, "0.38", "0.37"))
	require.NoError(t, err)

	got := map[string]string{}
	rows, err := d.Owner.Queryx(`SELECT id, CASE WHEN state = 'approved' AND ended_at IS NOT NULL THEN 'ended' ELSE state END
		FROM access_requests`)
	require.NoError(t, err)
	for rows.Next() {
		var id, st string
		require.NoError(t, rows.Scan(&id, &st))
		got[id] = st
	}
	require.NoError(t, rows.Close())
	assert.Equal(t, want, got)
	var n int
	require.NoError(t, d.Owner.Get(&n, `SELECT count(*) FROM access_request_policies WHERE recorded_kind <> ''`))
	assert.Zero(t, n, "groups read as 0.37 reads them")
	require.NoError(t, d.Owner.Get(&n, `SELECT count(*) FROM access_request_policies WHERE recorded_terminal_only`))
	assert.Equal(t, 4, n, "recorded terminals only, the narrowest 0.37 knows")
	require.NoError(t, d.Owner.Get(&n, `SELECT count(*) FROM pg_class WHERE relname IN ('access_requests',
		'access_request_policies') AND relforcerowsecurity`))
	assert.Equal(t, 2, n, "row-level security is forced again")
}
