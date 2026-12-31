package tunnelactivity_test

import (
	"context"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	pgta "github.com/pohcee/procy-server/server/storage/postgres/tunnelactivity"
	ta "github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/tenant"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

func mustExec(t *testing.T, db *sqlx.DB, q string, args ...any) {
	t.Helper()
	_, err := db.Exec(q, args...)
	require.NoError(t, err, q)
}

// conn inserts a connection as the owner (the writers belong to the recording side).
type conn struct {
	tenant, key, node, client, tunnel, source, status string
	started                                           time.Time
	ended                                             *time.Time
	attempts                                          int
}

func insert(t *testing.T, d *pgtest.DB, cs ...conn) {
	t.Helper()
	for _, c := range cs {
		if c.attempts == 0 {
			c.attempts = 1
		}
		mustExec(t, d.Owner, `INSERT INTO tunnel_connections (tenant_id, conn_key, node_id, client_id, tunnel_id, protocol,
			scheme, local_port, remote, source_ip, source_port, status, reason, attempts, started_at, ended_at, bytes_to_device, bytes_to_user)
			VALUES ($1, $2, $3, $4, $5, 'tcp', 'ssh', 20005, '127.0.0.1:22', $6, 51234, $7, '', $8, $9, $10, 10, 20)`,
			c.tenant, c.key, c.node, c.client, c.tunnel, c.source, c.status, c.attempts, c.started, c.ended)
	}
}

var base = time.Now().UTC().Truncate(time.Second)

func ago(d time.Duration) time.Time { return base.Add(-d) }
func agop(d time.Duration) *time.Time {
	x := ago(d)
	return &x
}

// setup: tenants a and b; node n1 live since 2 hours, n2 restarted 10 minutes ago, "stale" a stale node; device c1 of a
// named "Web"; an API session of a from 203.0.113.7 (stored with a port, as older rows may be) and of b from
// 2001:db8::7.
func setup(t *testing.T) *pgtest.DB {
	t.Helper()
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	mustExec(t, d.Owner, `INSERT INTO nodes (node_id, heartbeat_at, started_at) VALUES
		('n1', now(), now() - interval '2 hours'), ('n2', now(), now() - interval '10 minutes'),
		('stale', now() - interval '10 minutes', now() - interval '3 hours')`)
	mustExec(t, d.Owner, `INSERT INTO clients (tenant_id, id, client_auth_id, details) VALUES ('a', 'c1', 'auth', '{"name":"Web"}')`)
	mustExec(t, d.Owner, `INSERT INTO api_sessions (tenant_id, expires_at, username, last_access_at, ip_address) VALUES
		('a', now() + interval '1 day', 'alice', now() - interval '1 day', '203.0.113.7:4321'),
		('a', now() + interval '1 day', 'alice', now() - interval '40 days', '203.0.113.99'),
		('b', now() + interval '1 day', 'bob', now(), '[2001:db8::7]:443')`)
	insert(t, d,
		conn{tenant: "a", key: "k1", node: "n1", client: "c1", tunnel: "1", source: "203.0.113.7", status: "allowed", started: ago(time.Hour)},
		conn{tenant: "a", key: "k2", node: "n2", client: "c1", tunnel: "1", source: "198.51.100.9", status: "allowed", started: ago(30 * time.Minute)},
		conn{tenant: "a", key: "k3", node: "n1", client: "c2", tunnel: "2", source: "198.51.100.9", status: "denied", started: ago(20 * time.Minute), attempts: 7},
		conn{tenant: "a", key: "k4", node: "n1", client: "c1", tunnel: "1", source: "2001:db8::7", status: "allowed", started: ago(10 * time.Minute), ended: agop(5 * time.Minute)},
		conn{tenant: "a", key: "k5", node: "stale", client: "c1", tunnel: "1", source: "203.0.113.99", status: "failed", started: ago(5 * time.Minute)},
		conn{tenant: "a", key: "old", node: "n1", client: "c1", tunnel: "1", source: "203.0.113.7", status: "allowed", started: ago(48 * time.Hour), ended: agop(47 * time.Hour)},
		conn{tenant: "b", key: "kb", node: "n1", client: "cb", tunnel: "1", source: "2001:db8::7", status: "allowed", started: ago(time.Minute)},
	)
	return d
}

func ctxA() context.Context { return repotest.Ctx(repotest.TenantA) }

func keys(es []ta.Entry) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, e.Key)
	}
	return out
}

func TestValues(t *testing.T) {
	d := setup(t)
	mustExec(t, d.Owner, "UPDATE tunnel_connections SET username = CASE conn_key WHEN 'k1' THEN 'alice' WHEN 'k2' THEN 'bob' WHEN 'kb' THEN 'eve' ELSE '' END")
	v, err := pgta.New(d.App).Values(ctxA())
	require.NoError(t, err)
	assert.Equal(t, ta.Values{Usernames: []string{"bob", "alice"}, SourceIPs: []string{"203.0.113.99", "2001:db8::7", "198.51.100.9", "203.0.113.7"},
		NodeIDs: []string{"stale", "n1", "n2"}}, v, "tenant a's, latest first")
	_, err = pgta.New(d.App).Values(context.Background())
	assert.Error(t, err)
}

func TestListNewestFirstWithStateNameAndFamiliarity(t *testing.T) {
	d := setup(t)
	es, n, err := pgta.New(d.App).List(ctxA(), ta.Filter{})
	require.NoError(t, err)
	assert.EqualValues(t, 6, n)
	assert.Equal(t, []string{"k5", "k4", "k3", "k2", "k1", "old"}, keys(es), "only tenant a's rows, newest first")
	byKey := map[string]ta.Entry{}
	for _, e := range es {
		byKey[e.Key] = e
		assert.Equal(t, repotest.TenantA, e.TenantID)
	}
	k1 := byKey["k1"]
	assert.Equal(t, ta.StateActive, k1.State, "open on a live node that started before it")
	assert.Equal(t, "Web", k1.ClientName)
	require.NotNil(t, k1.SourceFamiliar)
	assert.True(t, *k1.SourceFamiliar, "a's session from the address, stored with a port")
	assert.Equal(t, "203.0.113.7", k1.SourceIP)
	assert.Equal(t, 51234, k1.SourcePort)
	assert.Equal(t, ta.ProtocolTCP, k1.Protocol)
	assert.Equal(t, "ssh", k1.Scheme)
	assert.Equal(t, 20005, k1.LocalPort)
	assert.Equal(t, "127.0.0.1:22", k1.Remote)
	assert.EqualValues(t, 10, k1.BytesToDevice)
	assert.EqualValues(t, 20, k1.BytesToUser)
	assert.Nil(t, k1.EndedAt)
	assert.Equal(t, time.UTC, k1.StartedAt.Location())
	assert.True(t, k1.StartedAt.Equal(ago(time.Hour)))

	assert.Equal(t, ta.StateLost, byKey["k2"].State, "its node restarted after the connection started")
	assert.False(t, *byKey["k2"].SourceFamiliar)
	assert.Equal(t, ta.StateClosed, byKey["k4"].State)
	assert.NotNil(t, byKey["k4"].EndedAt)
	assert.False(t, *byKey["k4"].SourceFamiliar, "b's session from the address doesn't count for a")
	assert.Equal(t, ta.StateClosed, byKey["k5"].State, "a failed attempt holds nothing open")
	assert.Equal(t, ta.StateClosed, byKey["k3"].State, "nor do denied ones")
	assert.False(t, *byKey["k5"].SourceFamiliar, "a's session from the address is older than 30 days")
	assert.Equal(t, "", byKey["k3"].ClientName, "unknown device")
	assert.Equal(t, 7, byKey["k3"].Attempts)
}

func TestListLostAfterRestart(t *testing.T) {
	d := setup(t)
	s := pgta.New(d.App)
	es, _, err := s.List(ctxA(), ta.Filter{State: ta.StateLost})
	require.NoError(t, err)
	assert.Equal(t, []string{"k2"}, keys(es), "its node restarted after it started")
	// a node whose heartbeat is stale
	mustExec(t, d.Owner, "UPDATE nodes SET heartbeat_at = now() - interval '2 minutes' WHERE node_id = 'n1'")
	es, _, err = s.List(ctxA(), ta.Filter{State: ta.StateLost})
	require.NoError(t, err)
	assert.Equal(t, []string{"k2", "k1"}, keys(es))
	// a node gone from the registry
	mustExec(t, d.Owner, "DELETE FROM nodes WHERE node_id = 'n1'")
	es, _, err = s.List(ctxA(), ta.Filter{State: ta.StateLost})
	require.NoError(t, err)
	assert.Equal(t, []string{"k2", "k1"}, keys(es))
	// a node reporting no process start (a release before 1800)
	mustExec(t, d.Owner, "INSERT INTO nodes (node_id, heartbeat_at) VALUES ('n1', now())")
	es, _, err = s.List(ctxA(), ta.Filter{State: ta.StateActive})
	require.NoError(t, err)
	assert.Empty(t, keys(es))
}

func TestListFilters(t *testing.T) {
	d := setup(t)
	s := pgta.New(d.App)
	for name, tc := range map[string]struct {
		f    ta.Filter
		want []string
	}{
		"client":      {ta.Filter{ClientID: "c2"}, []string{"k3"}},
		"tunnel":      {ta.Filter{TunnelID: "1", NodeID: "n1"}, []string{"k4", "k1", "old"}},
		"node":        {ta.Filter{NodeID: "n2"}, []string{"k2"}},
		"source v4":   {ta.Filter{SourceIP: "198.51.100.9"}, []string{"k3", "k2"}},
		"source v6":   {ta.Filter{SourceIP: "2001:db8:0::7"}, []string{"k4"}},
		"source map":  {ta.Filter{SourceIP: "::ffff:203.0.113.7"}, []string{"k1", "old"}},
		"status":      {ta.Filter{Status: []ta.Status{ta.StatusDenied, ta.StatusFailed}}, []string{"k5", "k3"}},
		"active":      {ta.Filter{State: ta.StateActive}, []string{"k1"}},
		"closed":      {ta.Filter{State: ta.StateClosed}, []string{"k5", "k4", "k3", "old"}},
		"since until": {ta.Filter{Since: ago(time.Hour), Until: ago(10 * time.Minute)}, []string{"k3", "k2", "k1"}},
		"page":        {ta.Filter{Limit: 2, Offset: 1}, []string{"k4", "k3"}},
	} {
		t.Run(name, func(t *testing.T) {
			es, n, err := s.List(ctxA(), tc.f)
			require.NoError(t, err)
			assert.Equal(t, tc.want, keys(es))
			if tc.f.Limit == 0 {
				assert.EqualValues(t, len(tc.want), n)
			} else {
				assert.EqualValues(t, 6, n, "the count ignores the page")
			}
		})
	}
	_, _, err := s.List(ctxA(), ta.Filter{SourceIP: "not-an-ip"})
	assert.ErrorIs(t, err, ta.ErrInvalid)
}

func TestListLimitBounds(t *testing.T) {
	d := setup(t)
	s := pgta.New(d.App)
	es, _, err := s.List(ctxA(), ta.Filter{Limit: 10000})
	require.NoError(t, err)
	assert.Len(t, es, 6)
	es, n, err := s.List(ctxA(), ta.Filter{Offset: 100})
	require.NoError(t, err)
	assert.Empty(t, es)
	assert.NotNil(t, es)
	assert.EqualValues(t, 6, n)
}

func TestSummary(t *testing.T) {
	d := setup(t)
	s, err := pgta.New(d.App).Summary(ctxA(), ago(24*time.Hour))
	require.NoError(t, err)
	assert.True(t, s.Since.Equal(ago(24*time.Hour)))
	assert.EqualValues(t, 3, s.Allowed)
	assert.EqualValues(t, 1, s.Denied)
	assert.EqualValues(t, 7, s.DeniedAttempts)
	assert.EqualValues(t, 1, s.Failed)
	assert.EqualValues(t, 1, s.Active)
	assert.EqualValues(t, 4, s.DistinctSources)
	require.NotNil(t, s.UnfamiliarSources)
	assert.EqualValues(t, 2, *s.UnfamiliarSources, "198.51.100.9 and 2001:db8::7 (allowed, no session with a)")
	assert.Equal(t, []ta.NodeCount{
		{NodeID: "n1", Allowed: 2, Denied: 1, DeniedAttempts: 7},
		{NodeID: "n2", Allowed: 1},
		{NodeID: "stale", Failed: 1},
	}, s.ByNode)

	s, err = pgta.New(d.App).Summary(repotest.Ctx(repotest.TenantB), ago(24*time.Hour))
	require.NoError(t, err)
	assert.EqualValues(t, 1, s.Allowed)
	assert.EqualValues(t, 0, *s.UnfamiliarSources, "b signed in from 2001:db8::7")

	empty := pgtest.New(t, repotest.TenantA)
	s, err = pgta.New(empty.App).Summary(ctxA(), ago(time.Hour))
	require.NoError(t, err)
	assert.NotNil(t, s.ByNode)
	assert.Empty(t, s.ByNode)
}

func TestTunnelCounts(t *testing.T) {
	d := setup(t)
	s := pgta.New(d.App)
	got, err := s.TunnelCounts(ctxA(), "1", ago(24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, ta.Counts{Connections: 3, Failed: 1, Bytes: 120}, got, "neither older ones nor another tenant's tunnel 1")
	got, err = s.TunnelCounts(ctxA(), "2", ago(24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, ta.Counts{Denied: 7, Bytes: 30}, got)
	got, err = s.TunnelCounts(ctxA(), "none", ago(24*time.Hour))
	require.NoError(t, err)
	assert.Zero(t, got)
	_, err = s.TunnelCounts(context.Background(), "1", ago(24*time.Hour))
	assert.Error(t, err)
}

func TestNoTenant(t *testing.T) {
	d := setup(t)
	_, _, err := pgta.New(d.App).List(context.Background(), ta.Filter{})
	assert.ErrorIs(t, err, tenant.ErrMissing)
	_, err = pgta.New(d.App).Summary(context.Background(), time.Now())
	assert.ErrorIs(t, err, tenant.ErrMissing)
}

// Row-level security holds even for a query that names no tenant.
func TestRLSBackstop(t *testing.T) {
	d := setup(t)
	var n int
	require.NoError(t, d.App.Get(&n, "SELECT count(*) FROM tunnel_connections"))
	assert.Zero(t, n)
}

func TestRportIP(t *testing.T) {
	d := pgtest.New(t)
	for in, want := range map[string]*string{
		"203.0.113.7":            sp("203.0.113.7"),
		" 203.0.113.7 ":          sp("203.0.113.7"),
		"203.0.113.7:4321":       sp("203.0.113.7"),
		"2001:db8::7":            sp("2001:db8::7"),
		"2001:DB8:0:0::7":        sp("2001:db8::7"),
		"[2001:db8::7]":          sp("2001:db8::7"),
		"[2001:db8::7]:443":      sp("2001:db8::7"),
		"fe80::1%eth0":           sp("fe80::1"),
		"::ffff:203.0.113.7":     sp("203.0.113.7"),
		"[::ffff:203.0.113.7]:1": sp("203.0.113.7"),
		"::1":                    sp("::1"),
		"203.0.113.0/24":         nil,
		"":                       nil,
		"localhost":              nil,
		"203.0.113.300":          nil,
	} {
		var got *string
		require.NoError(t, d.Owner.Get(&got, "SELECT host(rport_ip($1))", in), in)
		assert.Equal(t, want, got, in)
	}
}

func sp(s string) *string { return &s }

func TestFamiliarFromAuditedSignIns(t *testing.T) {
	d := setup(t)
	// k2's source: a's OIDC sign-in (its session gone) counts; a failed one, b's, and an old one don't
	mustExec(t, d.Owner, `INSERT INTO auditlog (tenant_id, timestamp, application, action, username, remote_ip) VALUES
		('a', now() - interval '45 days', 'auth.oidc', 'success', 'alice', '2001:db8::7'),
		('a', now() - interval '3 days', 'auth.login', 'failed', 'mallory', '2001:db8::7'),
		('b', now() - interval '3 days', 'auth.login', 'success', 'bob', '2001:db8::7'),
		('a', now() - interval '3 days', 'auth.oidc', 'success', 'alice', '198.51.100.9')`)
	es, _, err := pgta.New(d.App).List(ctxA(), ta.Filter{})
	require.NoError(t, err)
	byKey := map[string]ta.Entry{}
	for _, e := range es {
		byKey[e.Key] = e
	}
	assert.True(t, *byKey["k2"].SourceFamiliar, "a's OIDC sign-in from the address")
	assert.False(t, *byKey["k4"].SourceFamiliar, "only a failed, an old and another organization's sign-in")
}

func TestABadClientDocumentDoesntFailTheList(t *testing.T) {
	d := setup(t)
	mustExec(t, d.Owner, `UPDATE clients SET details = '{not json' WHERE tenant_id = 'a' AND id = 'c1'`)
	es, _, err := pgta.New(d.App).List(ctxA(), ta.Filter{})
	require.NoError(t, err)
	require.NotEmpty(t, es)
	for _, e := range es {
		assert.Equal(t, "", e.ClientName)
	}
}

func TestListPersonAndEncryption(t *testing.T) {
	d := setup(t)
	mustExec(t, d.Owner, `UPDATE tunnel_connections SET protocol = 'connect', username = 'jason', encryption = 'device', path = 'direct'
		WHERE conn_key = 'k1'`)
	mustExec(t, d.Owner, `UPDATE tunnel_connections SET protocol = 'proxy', username = 'ann', encryption = 'server'
		WHERE conn_key = 'k2'`)
	s := pgta.New(d.App)
	es, _, err := s.List(ctxA(), ta.Filter{})
	require.NoError(t, err)
	by := map[string]ta.Entry{}
	for _, e := range es {
		by[e.Key] = e
	}
	assert.Equal(t, ta.ProtocolConnect, by["k1"].Protocol)
	assert.Equal(t, "jason", by["k1"].Username)
	assert.Equal(t, ta.EncryptionDevice, by["k1"].Encryption)
	assert.Equal(t, "ann", by["k2"].Username)
	assert.Equal(t, ta.EncryptionServer, by["k2"].Encryption)
	assert.Equal(t, "", by["k4"].Username, "rows from before: empty")
	assert.Equal(t, "", by["k4"].Encryption)
	assert.Equal(t, ta.PathDirect, by["k1"].Path)
	assert.Equal(t, "", by["k4"].Path)

	es, n, err := s.List(ctxA(), ta.Filter{Username: "jason"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	assert.Equal(t, []string{"k1"}, keys(es))
}

// The source of a connection through a tunnel between devices is an address in the organization's own network: it is neither familiar
// nor unfamiliar.
func TestDoorSourcesArentUnfamiliar(t *testing.T) {
	d := setup(t)
	store := pgta.New(d.App)
	before, err := store.Summary(ctxA(), ago(24*time.Hour))
	require.NoError(t, err)
	insert(t, d, conn{tenant: "a", key: "door-1", node: "n1", client: "c1", tunnel: "d", source: "192.0.2.31", status: "allowed", started: ago(time.Minute)})
	after, err := store.Summary(ctxA(), ago(24*time.Hour))
	require.NoError(t, err)
	require.Equal(t, *before.UnfamiliarSources+1, *after.UnfamiliarSources, "as a tunnel's it counts")
	mustExec(t, d.Owner, "UPDATE tunnel_connections SET protocol = 'door' WHERE conn_key = 'door-1'")
	after, err = store.Summary(ctxA(), ago(24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, *before.UnfamiliarSources, *after.UnfamiliarSources)
	assert.Equal(t, before.Allowed+1, after.Allowed)
	list, _, err := store.List(ctxA(), ta.Filter{})
	require.NoError(t, err)
	for _, e := range list {
		assert.Equal(t, e.Key != "door-1", e.SourceFamiliar != nil, e.Key)
	}
}
