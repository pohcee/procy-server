package pgserver

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
)

// clientDoc is a device document as the device process reports it, with the tunnels marshaled by their own type.
func clientDoc(t *testing.T, name string, tunnels ...*clienttunnel.Tunnel) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"name": name, "os": "linux", "tunnels": tunnels})
	require.NoError(t, err)
	return string(b)
}

func tunnel(id, lport, rhost, rport, scheme string, acl *string) *clienttunnel.Tunnel {
	return &clienttunnel.Tunnel{ID: id, Remote: models.Remote{Protocol: models.ProtocolTCP, LocalHost: "0.0.0.0", LocalPort: lport,
		RemoteHost: rhost, RemotePort: rport, Scheme: &scheme, ACL: acl}, CreatedAt: time.Now()}
}

func strp(s string) *string { return &s }

// setupTunnels: organizations acme and beta on node n1 (live) with tunnel connections, API sessions and devices.
//   - 203.0.113.7 signed in to acme and uses acme's tunnels: familiar, no signal;
//   - 198.51.100.9 signed in to beta only and uses acme's tunnel: a signal for acme (other: beta);
//   - 192.0.2.1 signed in as an operator only and uses beta's tunnel: a signal for beta (other: Operators);
//   - 198.51.100.20 signed in nowhere: no signal; 2001:db8::5 signed in to beta 40 days ago only: no signal.
func setupTunnels(t *testing.T) (*Operator, *pgtest.DB) {
	t.Helper()
	o, d := newOperator(t)
	ctx := context.Background()
	for _, id := range []string{"acme", "beta"} {
		_, err := o.Create(ctx, ops, operator.NewOrganization{ID: id, Name: map[string]string{"acme": "Acme", "beta": "Beta"}[id]})
		require.NoError(t, err)
	}
	exec := func(q string, args ...any) { t.Helper(); mustExec(t, d.Owner, q, args...) }
	exec(`INSERT INTO nodes (node_id, heartbeat_at, started_at) VALUES ('n1', now(), now() - interval '1 day'), ('n2', now(), now() - interval '1 day')`)
	exec(`INSERT INTO api_sessions (tenant_id, expires_at, username, last_access_at, ip_address) VALUES
		('acme', now() + interval '1 day', 'alice', now() - interval '1 hour', '203.0.113.7'),
		('beta', now() + interval '1 day', 'bob', now() - interval '2 hours', '198.51.100.9:5000'),
		('_system', now() + interval '1 day', 'op', now(), '[::ffff:192.0.2.1]:443'),
		('beta', now() + interval '1 day', 'bob', now() - interval '40 days', '2001:db8::5')`)
	exec(`INSERT INTO tunnel_connections (tenant_id, conn_key, node_id, client_id, tunnel_id, protocol, scheme, local_port,
			remote, source_ip, source_port, status, attempts, started_at, ended_at) VALUES
		('acme', 'a1', 'n1', 'web', '1', 'tcp', 'ssh', 20005, '127.0.0.1:22', '203.0.113.7', 50001, 'allowed', 1, now() - interval '3 hours', now() - interval '2 hours'),
		('acme', 'a2', 'n1', 'web', '1', 'tcp', 'ssh', 20005, '127.0.0.1:22', '198.51.100.9', 50002, 'allowed', 1, now() - interval '2 hours', NULL),
		('acme', 'a3', 'n2', 'web', '2', 'tcp', 'rdp', 20006, '127.0.0.1:3389', '198.51.100.9', 50003, 'allowed', 1, now() - interval '1 hour', now()),
		('acme', 'a4', 'n1', 'web', '1', 'tcp', 'ssh', 20005, '127.0.0.1:22', '198.51.100.20', 0, 'denied', 9, now() - interval '50 minutes', NULL),
		('acme', 'a5', 'n1', 'web', '1', 'tcp', 'ssh', 20005, '127.0.0.1:22', '198.51.100.20', 50005, 'allowed', 1, now() - interval '40 minutes', NULL),
		('acme', 'a6', 'n1', 'web', '1', 'tcp', 'ssh', 20005, '127.0.0.1:22', '2001:db8::5', 50006, 'allowed', 1, now() - interval '30 minutes', now()),
		('acme', 'old', 'n1', 'web', '1', 'tcp', 'ssh', 20005, '127.0.0.1:22', '198.51.100.9', 50007, 'allowed', 1, now() - interval '20 days', now() - interval '20 days'),
		('beta', 'b1', 'n2', 'b1', '1', 'udp', '', 20100, '127.0.0.1:53', '192.0.2.1', 50008, 'allowed', 1, now() - interval '10 minutes', NULL),
		('beta', 'b2', 'n2', 'b1', '1', 'udp', '', 20100, '127.0.0.1:53', '198.51.100.30', 50009, 'failed', 1, now() - interval '5 minutes', now())`)
	exec(`INSERT INTO client_state (tenant_id, client_id, client_auth_id, disconnected_at, details, reported_at) VALUES
		('acme', 'web', 'auth', NULL, $1, now()), ('beta', 'b1', 'auth', NULL, $2, now()), ('beta', 'b2', 'auth', NULL, $3, now())`,
		clientDoc(t, "Web",
			tunnel("1", "20005", "127.0.0.1", "22", "ssh", nil),
			tunnel("2", "20006", "127.0.0.1", "3389", "rdp", strp("203.0.113.0/24")),
			tunnel("3", "20007", "::1", "8080", "http", strp(" "))),
		clientDoc(t, "Beta one", tunnel("1", "20100", "127.0.0.1", "53", "", strp("192.0.2.0/24"))),
		clientDoc(t, "Beta lapsed", tunnel("1", "20101", "127.0.0.1", "22", "ssh", nil)))
	exec(`INSERT INTO client_sessions (tenant_id, client_id, node_id, session_id, connected_at, lease_until) VALUES
		('acme', 'web', 'n1', 's1', now(), now() + interval '1 minute'),
		('beta', 'b1', 'n2', 's2', now(), now() + interval '1 minute'),
		('beta', 'b2', 'n2', 's3', now() - interval '1 hour', now() - interval '1 minute')`)
	return o, d
}

func sysCtx() context.Context { return context.Background() }

func connKeys(cs []operator.TunnelConnection) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.ID)
	}
	return out
}

func TestOperatorTunnelConnections(t *testing.T) {
	o, _ := setupTunnels(t)
	cs, n, err := o.TunnelConnections(sysCtx(), operator.TunnelQuery{Limit: 50})
	require.NoError(t, err)
	assert.EqualValues(t, 9, n)
	assert.Equal(t, []string{"b2", "b1", "a6", "a5", "a4", "a3", "a2", "a1", "old"}, connKeys(cs))
	by := map[string]operator.TunnelConnection{}
	for _, c := range cs {
		by[c.ID] = c
	}
	a2 := by["a2"]
	assert.Equal(t, "acme", a2.Org)
	assert.Equal(t, "Acme", a2.OrgName)
	assert.Equal(t, "Web", a2.ClientName)
	assert.Equal(t, "active", string(a2.State))
	assert.Equal(t, "198.51.100.9", a2.SourceIP)
	assert.False(t, *a2.SourceFamiliar, "beta's session doesn't make it familiar to acme")
	assert.True(t, *by["a1"].SourceFamiliar)
	assert.Equal(t, "closed", string(by["a1"].State))
	assert.Equal(t, "closed", string(by["a4"].State), "denials hold nothing open")
	assert.Equal(t, 9, by["a4"].Attempts)
	assert.Equal(t, "udp", string(by["b1"].Protocol))
	assert.Equal(t, "Beta one", by["b2"].ClientName)

	for name, tc := range map[string]struct {
		q    operator.TunnelQuery
		want []string
		n    int64
	}{
		"org":        {operator.TunnelQuery{Org: "beta"}, []string{"b2", "b1"}, 2},
		"node":       {operator.TunnelQuery{Node: "n2"}, []string{"b2", "b1", "a3"}, 3},
		"client":     {operator.TunnelQuery{ClientID: "b1"}, []string{"b2", "b1"}, 2},
		"status":     {operator.TunnelQuery{Status: []string{"denied", "failed"}}, []string{"b2", "a4"}, 2},
		"state":      {operator.TunnelQuery{State: "active"}, []string{"b1", "a5", "a2"}, 3},
		"source":     {operator.TunnelQuery{SourceIP: "198.51.100.9"}, []string{"a3", "a2", "old"}, 3},
		"source v6":  {operator.TunnelQuery{SourceIP: "2001:db8::5"}, []string{"a6"}, 1},
		"page":       {operator.TunnelQuery{Limit: 2, Offset: 2}, []string{"a6", "a5"}, 9},
		"past end":   {operator.TunnelQuery{Limit: 2, Offset: 100}, []string{}, 9},
		"no matches": {operator.TunnelQuery{Org: "nope", Offset: 5}, []string{}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			cs, n, err := o.TunnelConnections(sysCtx(), tc.q)
			require.NoError(t, err)
			assert.Equal(t, tc.want, connKeys(cs))
			assert.Equal(t, tc.n, n)
		})
	}
}

func TestOperatorTunnelsLeaveOutReservedTenants(t *testing.T) {
	o, d := setupTunnels(t)
	mustExec(t, d.Owner, `INSERT INTO tunnel_connections (tenant_id, conn_key, client_id, protocol, source_ip, status, started_at)
		VALUES ('_system', 'sys', 'x', 'tcp', '203.0.113.7', 'allowed', now())`)
	cs, n, err := o.TunnelConnections(sysCtx(), operator.TunnelQuery{Org: "_system"})
	require.NoError(t, err)
	assert.Empty(t, cs)
	assert.Zero(t, n)
	s, err := o.TunnelSummary(sysCtx(), time.Now().Add(-time.Hour), time.Now().Add(time.Minute))
	require.NoError(t, err)
	for _, org := range s.Organizations {
		assert.NotEqual(t, "_system", org.Org)
	}
}

func TestOperatorOpenTunnels(t *testing.T) {
	o, _ := setupTunnels(t)
	ts, err := o.OpenTunnels(sysCtx())
	require.NoError(t, err)
	assert.Equal(t, []operator.OpenTunnel{
		{Org: "acme", OrgName: "Acme", ClientID: "web", ClientName: "Web", TunnelID: "1", NodeID: "n1", LocalPort: 20005,
			Remote: "127.0.0.1:22", Scheme: "ssh", Protocol: "tcp"},
		{Org: "acme", OrgName: "Acme", ClientID: "web", ClientName: "Web", TunnelID: "3", NodeID: "n1", LocalPort: 20007,
			Remote: "[::1]:8080", Scheme: "http", Protocol: "tcp"},
	}, ts, "tunnels with an ACL and devices without a live session are left out; a blank ACL is none")
}

func TestOperatorTunnelCrossOrg(t *testing.T) {
	o, _ := setupTunnels(t)
	cs, err := o.TunnelCrossOrg(sysCtx(), time.Now().Add(-30*24*time.Hour))
	require.NoError(t, err)
	require.Len(t, cs, 2)
	b, a := cs[0], cs[1]
	assert.Equal(t, "beta", b.Org)
	assert.Equal(t, "192.0.2.1", b.SourceIP)
	assert.Equal(t, []operator.TunnelOrgRef{{Org: "_system", OrgName: "Operators"}}, b.OtherOrgs)
	assert.Equal(t, "acme", a.Org)
	assert.Equal(t, "Acme", a.OrgName)
	assert.Equal(t, "198.51.100.9", a.SourceIP)
	assert.EqualValues(t, 3, a.Connections, "a2, a3 and the 20-day-old one")
	assert.Equal(t, []string{"1", "2"}, a.TunnelIDs)
	assert.Equal(t, []string{"web"}, a.ClientIDs)
	assert.Equal(t, []operator.TunnelOrgRef{{Org: "beta", OrgName: "Beta"}}, a.OtherOrgs)
	assert.True(t, a.FirstAt.Before(a.LastAt))

	// a shorter window: the sessions (beta's 2 hours ago) still count, the old connection doesn't
	cs, err = o.TunnelCrossOrg(sysCtx(), time.Now().Add(-3*time.Hour))
	require.NoError(t, err)
	require.Len(t, cs, 2)
	assert.EqualValues(t, 2, cs[1].Connections)
	// shorter than beta's session: no signal for acme
	cs, err = o.TunnelCrossOrg(sysCtx(), time.Now().Add(-time.Hour))
	require.NoError(t, err)
	require.Len(t, cs, 1)
	assert.Equal(t, "beta", cs[0].Org)
}

func TestOperatorTunnelCrossOrgAuditedSignIns(t *testing.T) {
	o, d := setupTunnels(t)
	// acme signed in from its source (the session is gone): no longer a signal for acme
	mustExec(t, d.Owner, `INSERT INTO auditlog (tenant_id, timestamp, application, action, username, remote_ip) VALUES
		('acme', now() - interval '2 days', 'auth.oidc', 'success', 'alice', '198.51.100.9')`)
	cs, err := o.TunnelCrossOrg(sysCtx(), time.Now().Add(-30*24*time.Hour))
	require.NoError(t, err)
	require.Len(t, cs, 1)
	assert.Equal(t, "beta", cs[0].Org)
	// a sign-in of beta's (audit log only) from an address that used acme's tunnel makes one
	mustExec(t, d.Owner, `DELETE FROM auditlog`)
	mustExec(t, d.Owner, `DELETE FROM api_sessions WHERE tenant_id = 'beta'`)
	mustExec(t, d.Owner, `INSERT INTO auditlog (tenant_id, timestamp, application, action, username, remote_ip) VALUES
		('beta', now() - interval '2 days', 'auth.login', 'success', 'bob', '198.51.100.9:4000')`)
	cs, err = o.TunnelCrossOrg(sysCtx(), time.Now().Add(-30*24*time.Hour))
	require.NoError(t, err)
	var orgs []string
	for _, c := range cs {
		orgs = append(orgs, c.Org+"/"+c.SourceIP)
	}
	assert.Contains(t, orgs, "acme/198.51.100.9")
}

func TestOperatorTunnelSummary(t *testing.T) {
	o, _ := setupTunnels(t)
	s, err := o.TunnelSummary(sysCtx(), time.Now().Add(-7*24*time.Hour), time.Now().Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, operator.TunnelTotals{Allowed: 6, Denied: 1, DeniedAttempts: 9, Failed: 1, Active: 3, DistinctSources: 6}, s.Totals)
	assert.EqualValues(t, 2, s.OpenTunnels)
	assert.EqualValues(t, 2, s.CrossOrgSignals)
	require.Len(t, s.Organizations, 2)
	assert.Equal(t, "acme", s.Organizations[0].Org)
	assert.Equal(t, "Acme", s.Organizations[0].OrgName)
	assert.EqualValues(t, 5, s.Organizations[0].Allowed)
	assert.EqualValues(t, 1, s.Organizations[0].Denied)
	assert.EqualValues(t, 9, s.Organizations[0].DeniedAttempts)
	assert.EqualValues(t, 4, s.Organizations[0].DistinctSources)
	assert.EqualValues(t, 2, s.Organizations[0].OpenTunnels)
	assert.NotNil(t, s.Organizations[0].LastAt)
	assert.Equal(t, operator.TunnelOrganization{Org: "beta", OrgName: "Beta", Allowed: 1, Failed: 1, DistinctSources: 2,
		LastAt: s.Organizations[1].LastAt}, s.Organizations[1])
	assert.Equal(t, []operator.TunnelNode{
		{NodeID: "n1", Allowed: 4, Denied: 1, DeniedAttempts: 9},
		{NodeID: "n2", Allowed: 2, Failed: 1},
	}, s.Nodes)

	// an organization with open tunnels and no activity in the period is listed
	s, err = o.TunnelSummary(sysCtx(), time.Now().Add(time.Hour), time.Now().Add(2*time.Hour))
	require.NoError(t, err)
	require.Len(t, s.Organizations, 2, "acme (open tunnels), beta (an active connection)")
	assert.EqualValues(t, 2, s.Organizations[0].OpenTunnels)
	assert.Nil(t, s.Organizations[0].LastAt)
	assert.Empty(t, s.Nodes)
	assert.EqualValues(t, 3, s.Totals.Active, "active now, whenever they started")
}

func TestOperatorTunnelReadsOnlyInSystemTenant(t *testing.T) {
	_, d := setupTunnels(t)
	for _, q := range []string{
		"SELECT count(*) FROM rport_operator_tunnel_connections(NULL, NULL, NULL, NULL, NULL, NULL, NULL, 50, 0)",
		"SELECT count(*) FROM rport_operator_open_tunnels()",
		"SELECT count(*) FROM rport_operator_tunnel_cross_org(now() - interval '30 days')",
		"SELECT count(*) FROM rport_operator_tunnel_summary(now() - interval '7 days', now())",
	} {
		err := postgres.InTenantID(sysCtx(), d.App, "acme", func(tx *sqlx.Tx) error {
			_, err := tx.Exec(q)
			return err
		})
		assert.ErrorContains(t, err, "only by platform operators", q)
		_, err = d.App.Exec(q)
		assert.ErrorContains(t, err, "only by platform operators", q)
		// roles not granted the operator functions can't call them at all
		_, err = d.Device.Exec(q)
		assert.ErrorContains(t, err, "permission denied", q)
	}
}

// The cross-tenant read policies serve only the functions' owner: an organization's transaction that turns the
// setting on still sees only its own rows.
func TestCrossTenantReadSettingDoesNothingForTheApplication(t *testing.T) {
	_, d := setupTunnels(t)
	for _, tbl := range []string{"tunnel_connections", "api_sessions"} {
		var tenants []string
		require.NoError(t, postgres.InTenantID(sysCtx(), d.App, tenant.ID("acme"), func(tx *sqlx.Tx) error {
			if _, err := tx.Exec("SET LOCAL rport.cross_tenant_read = 'on'"); err != nil {
				return err
			}
			return tx.Select(&tenants, "SELECT DISTINCT tenant_id FROM "+tbl)
		}))
		assert.Equal(t, []string{"acme"}, tenants, tbl)
	}
}

// Connections count as active on the operator console's rule for a live node.
func TestNodeLiveForMatchesTheConsole(t *testing.T) {
	d := pgtest.New(t)
	var secs float64
	require.NoError(t, d.App.Get(&secs, "SELECT extract(epoch FROM rport_node_live_for())"))
	live := time.Duration(secs * float64(time.Second))
	assert.Equal(t, operator.NodeLive, operator.NodeStatus(live))
	assert.Equal(t, operator.NodeStale, operator.NodeStatus(live+time.Second))
}

func TestOperatorTunnelConnectionsPersonAndEncryption(t *testing.T) {
	o, d := setupTunnels(t)
	mustExec(t, d.Owner, `UPDATE tunnel_connections SET protocol = 'connect', tunnel_id = '', local_port = 0,
		username = 'jason', encryption = 'device' WHERE conn_key = 'a2'`)
	cs, _, err := o.TunnelConnections(sysCtx(), operator.TunnelQuery{Limit: 50})
	require.NoError(t, err)
	by := map[string]operator.TunnelConnection{}
	for _, c := range cs {
		by[c.ID] = c
	}
	assert.Equal(t, "connect", string(by["a2"].Protocol))
	assert.Equal(t, "jason", by["a2"].Username)
	assert.Equal(t, "device", by["a2"].Encryption)
	assert.Equal(t, "", by["a1"].Username, "a public port's row")
	assert.Equal(t, "", by["a1"].Encryption)

	cs, n, err := o.TunnelConnections(sysCtx(), operator.TunnelQuery{Username: "jason", Limit: 50})
	require.NoError(t, err)
	assert.Equal(t, []string{"a2"}, connKeys(cs))
	assert.EqualValues(t, 1, n)
}

// The sources of tunnels between devices are addresses in the organizations' own networks: no signal, and not counted as sources.
func TestOperatorTunnelsLeaveOutDoorSources(t *testing.T) {
	o, d := setupTunnels(t)
	from, to := time.Now().Add(-7*24*time.Hour), time.Now().Add(time.Minute)
	before, err := o.TunnelSummary(sysCtx(), from, to)
	require.NoError(t, err)
	mustExec(t, d.Owner, "UPDATE tunnel_connections SET protocol = 'door' WHERE conn_key = 'b1'")
	after, err := o.TunnelSummary(sysCtx(), from, to)
	require.NoError(t, err)
	assert.Equal(t, before.CrossOrgSignals-1, after.CrossOrgSignals)
	assert.Equal(t, before.Totals.DistinctSources-1, after.Totals.DistinctSources)
	assert.Equal(t, before.Totals.Allowed, after.Totals.Allowed)
	assert.Equal(t, before.Organizations[1].DistinctSources-1, after.Organizations[1].DistinctSources)
	cs, err := o.TunnelCrossOrg(sysCtx(), time.Now().Add(-30*24*time.Hour))
	require.NoError(t, err)
	require.Len(t, cs, 1)
	assert.Equal(t, "acme", cs[0].Org)
}
