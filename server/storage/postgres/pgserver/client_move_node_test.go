package pgserver

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chserver "github.com/pohcee/procy-server/server"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/knownhosts"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/storage/postgres"
	pgclientauth "github.com/pohcee/procy-server/server/storage/postgres/clientauth"
	pgclients "github.com/pohcee/procy-server/server/storage/postgres/clients"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/server/storage/postgres/remoteaccess"
	pgusers "github.com/pohcee/procy-server/server/storage/postgres/users"
	"github.com/pohcee/procy-server/share/tenant"
)

const moverPassword = "mover-client-password-0"

// addMovableClient stores, in tenant tid, a client with a credential of its own (id + "-auth", moverPassword);
// groups is its ACL.
func addMovableClient(t *testing.T, d *pgtest.DB, tid tenant.ID, id string, groups []string) {
	t.Helper()
	ctx := tenant.WithID(context.Background(), tid)
	added, err := pgclientauth.New(d.App).Add(ctx, &clientsauth.ClientAuth{ID: id + "-auth", Password: moverPassword})
	require.NoError(t, err)
	require.True(t, added)
	addClientWithAuth(t, d, tid, id, id+"-auth", groups)
}

func addClientWithAuth(t *testing.T, d *pgtest.DB, tid tenant.ID, id, authID string, groups []string) {
	t.Helper()
	now := time.Now()
	cl := &clientdata.Client{ID: id, ClientAuthID: authID, Name: "name-" + id, DisconnectedAt: &now, AllowedUserGroups: groups}
	require.NoError(t, pgclients.New(d.App, nil).Save(tenant.WithID(context.Background(), tid), cl))
}

// join makes the existing account username a member of tenant tid in group (an invitation it accepts).
func join(t *testing.T, d *pgtest.DB, tid tenant.ID, username, group string) {
	t.Helper()
	ctx := tenant.WithID(context.Background(), tid)
	store := pgusers.New(d.App)
	require.NoError(t, store.Invite(ctx, username, []string{group}, "test"))
	require.NoError(t, store.AcceptInvitation(ctx, username))
}

// inTenant runs fn in a transaction of tenant tid on the application role.
func inTenant(t *testing.T, d *pgtest.DB, tid tenant.ID, fn func(tx *sqlx.Tx) error) {
	t.Helper()
	require.NoError(t, postgres.InTenantID(context.Background(), d.App, tid, fn))
}

// clientRows counts the rows of client id in tenant tid: clients, client_state, stored_tunnels, and its credential
// authID (id + "-auth" when empty).
func clientRows(t *testing.T, d *pgtest.DB, tid tenant.ID, id, authID string) (clients, states, tunnels, creds int) {
	t.Helper()
	if authID == "" {
		authID = id + "-auth"
	}
	inTenant(t, d, tid, func(tx *sqlx.Tx) error {
		for _, q := range []struct {
			sql string
			arg string
			n   *int
		}{
			{"SELECT count(*) FROM clients WHERE tenant_id = $1 AND id = $2", id, &clients},
			{"SELECT count(*) FROM client_state WHERE tenant_id = $1 AND client_id = $2", id, &states},
			{"SELECT count(*) FROM stored_tunnels WHERE tenant_id = $1 AND client_id = $2", id, &tunnels},
			{"SELECT count(*) FROM clients_auth WHERE tenant_id = $1 AND id = $2", authID, &creds},
		} {
			if err := tx.Get(q.n, q.sql, string(tid), q.arg); err != nil {
				return err
			}
		}
		return nil
	})
	return
}

type moveAuditRow struct {
	Username string `db:"username"`
	Affected string `db:"affected_id"`
	ClientID string `db:"client_id"`
	Request  string `db:"request"`
}

func moveAudits(t *testing.T, d *pgtest.DB, tid tenant.ID) []moveAuditRow {
	t.Helper()
	var rows []moveAuditRow
	inTenant(t, d, tid, func(tx *sqlx.Tx) error {
		return tx.Select(&rows, `SELECT coalesce(username, '') AS username, coalesce(affected_id, '') AS affected_id,
			coalesce(client_id, '') AS client_id, coalesce(request, '') AS request
			FROM auditlog WHERE tenant_id = $1 AND application = 'client' AND action = 'move' ORDER BY id`, string(tid))
	})
	return rows
}

// errorTitle is the title of the first error of an error response.
func errorTitle(out map[string]any) string {
	errs, _ := out["errors"].([]any)
	if len(errs) == 0 {
		return ""
	}
	e, _ := errs[0].(map[string]any)
	s, _ := e["title"].(string)
	return s
}

// loginTo logs user in to the organization org and returns the session token.
func (h *nodeFixture) loginTo(t *testing.T, user, org string) string {
	t.Helper()
	code, out := h.do(t, http.MethodPost, "/login?organization="+org, "", map[string]string{"username": user, "password": testPassword})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	tok, _ := out["data"].(map[string]any)["token"].(string)
	require.NotEmpty(t, tok, out["_raw"])
	return tok
}

// moveFixture: tenants a (alice admin), b (bob admin, alice admin too), c (carol admin, alice a viewer), s (alice
// admin, suspended), x (dave admin; alice not a member), and a node.
func moveFixture(t *testing.T) (*pgtest.DB, *nodeFixture) {
	t.Helper()
	d := pgtest.New(t)
	seedTenants(t, d)
	ctx := context.Background()
	for _, id := range []tenant.ID{"c", "s", "x"} {
		require.NoError(t, AddTenant(ctx, d.Owner, id, ""))
	}
	require.NoError(t, AddUser(ctx, d.App, "c", "carol", testPassword, []string{"Administrators"}))
	require.NoError(t, AddUser(ctx, d.App, "x", "dave", testPassword, []string{"Administrators"}))
	join(t, d, "b", "alice", "Administrators")
	join(t, d, "c", "alice", "Viewers")
	join(t, d, "s", "alice", "Administrators")
	_, err := d.Owner.Exec("UPDATE tenants SET status = 'suspended' WHERE id = 's'")
	require.NoError(t, err)
	return d, startNodeOn(t, d, nodeSettings{})
}

// A device moves from a to b with its record, state, stored tunnels and credential: it is gone from a, b lists it
// (without a's ACL), its credential names b and verifies there, and both audit logs record the move.
func TestNodeMoveClient(t *testing.T) {
	d, h := moveFixture(t)
	ctx := context.Background()
	addMovableClient(t, d, "a", "mv01", []string{"Ops"})
	// what a device process reported about it, and a stored tunnel
	inTenant(t, d, "a", func(tx *sqlx.Tx) error {
		if _, err := tx.Exec(`INSERT INTO client_state (tenant_id, client_id, client_auth_id, disconnected_at, details, reported_at)
			VALUES ('a', 'mv01', 'mv01-auth', now(), '{"name": "reported-mv01", "hostname": "mv01.example.test"}', now())`); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO stored_tunnels (tenant_id, id, client_id, created_at, name, scheme, remote_ip, remote_port, acl)
			VALUES ('a', 'st-1', 'mv01', now(), 'ssh', 'ssh', '127.0.0.1', 22, '10.0.0.0/8')`)
		return err
	})
	// credentials and a known host, which don't move
	ctxA := tenant.WithID(ctx, "a")
	require.NoError(t, remoteaccess.NewCredentials(d.App).Insert(ctxA, &credentials.Record{Credential: credentials.Credential{
		ClientID: "mv01", Type: credentials.TypeSSH, Username: "deploy", SecretKind: credentials.SecretPassword}, Secret: "encrypted"}))
	require.NoError(t, remoteaccess.NewKnownHosts(d.App).Put(ctxA, "mv01", "127.0.0.1", 22, knownhosts.Key{PublicKey: []byte{1}}, ""))
	tokA, tokB := h.loginTo(t, "alice", "a"), h.loginTo(t, "alice", "b")

	code, out := h.do(t, http.MethodPost, "/clients/mv01/move", tokA, map[string]string{"organization": "b"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	for _, table := range []string{"client_credentials", "client_known_hosts"} {
		var n int
		require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM "+table))
		assert.Zero(t, n, "%s: gone from a, and not in b", table)
	}
	assert.Equal(t, map[string]any{"client_id": "mv01", "client_auth_id": "mv01-auth", "from": "a", "to": "b", "stored_tunnels": float64(1)}, out["data"])

	// gone from a
	code, out = h.do(t, http.MethodGet, "/clients", tokA, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, []string{"a-web"}, clientNames(t, out))
	code, _ = h.do(t, http.MethodGet, "/clients/mv01", tokA, nil)
	assert.Equal(t, http.StatusNotFound, code)
	c, s, st, cr := clientRows(t, d, "a", "mv01", "")
	assert.Equal(t, [4]int{0, 0, 0, 0}, [4]int{c, s, st, cr}, "nothing of the client is left in a")

	// in b, without a's ACL, with its stored tunnel
	code, out = h.do(t, http.MethodGet, "/clients/mv01", tokB, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	cl := out["data"].(map[string]any)
	assert.Equal(t, "reported-mv01", cl["name"])
	assert.Empty(t, cl["allowed_user_groups"])
	c, s, st, cr = clientRows(t, d, "b", "mv01", "")
	assert.Equal(t, [4]int{1, 1, 1, 1}, [4]int{c, s, st, cr})
	code, out = h.do(t, http.MethodGet, "/clients/mv01/stored-tunnels", tokB, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Len(t, out["data"], 1)
	code, out = h.do(t, http.MethodGet, "/clients", h.login(t, "bob"), nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.ElementsMatch(t, []string{"b-web", "reported-mv01"}, clientNames(t, out))

	// the credential: the device logs in to b with what it has, and a doesn't know it any more
	dt := NewDeviceTenants(d.App, nil)
	tid, found, err := dt.TenantOfClientAuth(ctx, "mv01-auth")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, tenant.ID("b"), tid)
	store := pgclientauth.New(d.App)
	ok, err := store.Verify(tenant.WithID(ctx, "b"), "mv01-auth", []byte(moverPassword))
	require.NoError(t, err)
	assert.True(t, ok, "the moved credential verifies in b")
	ok, err = store.Verify(tenant.WithID(ctx, "a"), "mv01-auth", []byte(moverPassword))
	require.NoError(t, err)
	assert.False(t, ok, "and not in a")
	a, err := dt.AdmitClient(ctx, "b", "mv01")
	require.NoError(t, err)
	assert.Empty(t, a.Refused)
	// the device-role path finds it in b too
	var tenants []string
	require.NoError(t, d.Owner.Select(&tenants, "SELECT tenant_id FROM device_client_auth('mv01-auth')"))
	assert.Equal(t, []string{"b"}, tenants)

	// a node that held its connection saving it once more in a doesn't bring it back there
	now := time.Now()
	err = pgclients.New(d.App, nil).Save(tenant.WithID(ctx, "a"), &clientdata.Client{ID: "mv01", ClientAuthID: "mv01-auth", DisconnectedAt: &now})
	assert.ErrorIs(t, err, clients.ErrClientMoved)
	c, s, _, _ = clientRows(t, d, "a", "mv01", "")
	assert.Equal(t, [2]int{0, 0}, [2]int{c, s})
	// its session in a is over
	var live int
	inTenant(t, d, "a", func(tx *sqlx.Tx) error {
		return tx.Get(&live, "SELECT count(*) FROM client_sessions WHERE tenant_id = 'a' AND client_id = 'mv01' AND lease_until > now()")
	})
	assert.Zero(t, live)

	// both audit logs
	for _, tid := range []tenant.ID{"a", "b"} {
		rows := moveAudits(t, d, tid)
		require.Len(t, rows, 1, tid)
		assert.Equal(t, "alice", rows[0].Username)
		assert.Equal(t, "mv01", rows[0].Affected)
		assert.Equal(t, "mv01", rows[0].ClientID)
		assert.JSONEq(t, `{"from": "a", "to": "b", "client_auth_id": "mv01-auth", "stored_tunnels": 1}`, rows[0].Request)
	}
	assert.Empty(t, moveAudits(t, d, operator.SystemTenant), "no operator moved it")

	// and back again
	code, out = h.do(t, http.MethodPost, "/clients/mv01/move", tokB, map[string]string{"organization": "a"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	tid, _, err = dt.TenantOfClientAuth(ctx, "mv01-auth")
	require.NoError(t, err)
	assert.Equal(t, tenant.ID("a"), tid)
}

// Moves that are refused change nothing.
func TestNodeMoveClientRefusals(t *testing.T) {
	d, h := moveFixture(t)
	addMovableClient(t, d, "a", "mv01", nil)
	// two clients sharing one credential
	addMovableClient(t, d, "a", "sh1", nil)
	addClientWithAuth(t, d, "a", "sh2", "sh1-auth", nil)
	// a client whose id b has too
	addMovableClient(t, d, "a", "dup", nil)
	addClientWithAuth(t, d, "b", "dup", "dup-auth-of-b", nil)
	tokA := h.loginTo(t, "alice", "a")

	for _, tc := range []struct {
		name, client, org string
		code              int
		msg               string
	}{
		{"not a member of the target", "mv01", "x", http.StatusForbidden, `you are not an administrator of organization "x"`},
		{"no such target", "mv01", "nowhere", http.StatusForbidden, `you are not an administrator of organization "nowhere"`},
		{"not an administrator of the target", "mv01", "c", http.StatusForbidden, `you are not an administrator of organization "c"`},
		{"suspended target", "mv01", "s", http.StatusConflict, "the target organization is not active (it is suspended)"},
		{"reserved target", "mv01", "_system", http.StatusNotFound, `organization "_system" not found`},
		{"same organization", "mv01", "a", http.StatusBadRequest, "the client is in this organization already"},
		{"unknown device", "nope", "b", http.StatusNotFound, ""},
		{"shared credential", "sh1", "b", http.StatusConflict, "the client's credential is shared with other clients (sh2)"},
		{"credential not stored", "web01", "b", http.StatusConflict, "the client's credential is not stored in this organization"},
		{"id taken in the target", "dup", "b", http.StatusConflict, "the target organization has a client with the same id"},
		{"no organization", "mv01", "", http.StatusBadRequest, "organization is required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := h.do(t, http.MethodPost, "/clients/"+tc.client+"/move", tokA, map[string]string{"organization": tc.org})
			assert.Equal(t, tc.code, code, out["_raw"])
			assert.Contains(t, errorTitle(out), tc.msg)
		})
	}

	// at the device limit (b has web01 and dup)
	_, err := d.Owner.Exec("UPDATE tenants SET max_clients = 2 WHERE id = 'b'")
	require.NoError(t, err)
	code, out := h.do(t, http.MethodPost, "/clients/mv01/move", tokA, map[string]string{"organization": "b"})
	assert.Equal(t, http.StatusConflict, code, out["_raw"])
	assert.Contains(t, errorTitle(out), "the target organization has reached its device limit (2 of 2 devices)")

	// a viewer of the source can't move anything (the API checks the source)
	tokC := h.loginTo(t, "alice", "c")
	addMovableClient(t, d, "c", "cv1", nil)
	require.Eventually(t, func() bool { // the server takes a moment to see a row that it didn't write
		code, out = h.do(t, http.MethodPost, "/clients/cv1/move", tokC, map[string]string{"organization": "a"})
		return code != http.StatusNotFound
	}, 10*time.Second, 50*time.Millisecond)
	assert.Equal(t, http.StatusForbidden, code, out["_raw"])

	// nothing moved
	for _, id := range []string{"mv01", "sh1", "sh2", "dup"} {
		c, _, _, _ := clientRows(t, d, "a", id, "")
		assert.Equal(t, 1, c, id)
	}
	_, _, _, cr := clientRows(t, d, "a", "mv01", "")
	assert.Equal(t, 1, cr)
	for _, tid := range []tenant.ID{"a", "b", "c", "s", "x"} {
		assert.Empty(t, moveAudits(t, d, tid), tid)
	}
	ok, err := pgclientauth.New(d.App).Verify(tenant.WithID(context.Background(), "a"), "mv01-auth", []byte(moverPassword))
	require.NoError(t, err)
	assert.True(t, ok)
}

// A platform operator moves a client of any organization through the operator API; the system tenant's audit log
// records it too. Others can't use the route.
func TestNodeOperatorMoveClient(t *testing.T) {
	d, h := moveFixture(t)
	addMovableClient(t, d, "a", "mv01", nil)
	op := h.login(t, "op")

	code, out := h.do(t, http.MethodPost, "/operator/organizations/a/clients/mv01/move", op, map[string]string{"organization": "_system"})
	assert.Equal(t, http.StatusNotFound, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/operator/organizations/a/clients/mv01/move", op, map[string]string{"organization": "s"})
	assert.Equal(t, http.StatusConflict, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/operator/organizations/a/clients/nope/move", op, map[string]string{"organization": "x"})
	assert.Equal(t, http.StatusNotFound, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/operator/organizations/a/clients/mv01/move", h.loginTo(t, "alice", "a"), map[string]string{"organization": "x"})
	assert.Equal(t, http.StatusNotFound, code, "no operator API outside the system tenant: %v", out["_raw"])

	code, out = h.do(t, http.MethodPost, "/operator/organizations/a/clients/mv01/move", op, map[string]string{"organization": "x"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = h.do(t, http.MethodGet, "/clients/mv01", h.login(t, "dave"), nil)
	assert.Equal(t, http.StatusOK, code, out["_raw"])
	for _, tid := range []tenant.ID{"a", "x", operator.SystemTenant} {
		rows := moveAudits(t, d, tid)
		require.Len(t, rows, 1, tid)
		assert.Equal(t, "op", rows[0].Username)
		want := `{"from": "a", "to": "x", "client_auth_id": "mv01-auth", "stored_tunnels": 0}`
		if tid == "x" { // the target isn't told which organization it came from
			want = `{"to": "x", "client_auth_id": "mv01-auth", "stored_tunnels": 0}`
		}
		assert.JSONEq(t, want, rows[0].Request, tid)
	}
}

// A connected device moves: the node holding its connection (another process) closes it on its next session
// renewal, and the device logs in again with the same credential, now into the target, without anyone touching it.
// Nothing of it comes back in the source.
func TestNodeMoveConnectedClientReconnectsIntoTarget(t *testing.T) {
	d := pgtest.New(t)
	seedTenants(t, d)
	ctx := context.Background()
	join(t, d, "b", "alice", "Administrators")
	added, err := pgclientauth.New(d.App).Add(tenant.WithID(ctx, "a"), &clientsauth.ClientAuth{ID: peerAuthID, Password: peerAuthPass})
	require.NoError(t, err)
	require.True(t, added)

	listenB := freeAddr(t)
	a := startNodeOn(t, d, nodeSettings{nodeID: "node-a"})
	startNodeOn(t, d, nodeSettings{nodeID: "node-b", role: "all", apiOff: true, listen: listenB})
	tokA, tokB := a.loginTo(t, "alice", "a"), a.loginTo(t, "alice", "b")
	connectClient(t, listenB)
	require.Eventually(t, func() bool { return clientState(t, a, tokA) == "connected" }, 20*time.Second, 100*time.Millisecond)

	code, out := a.do(t, http.MethodPost, "/clients/"+peerClientID+"/move", tokA, map[string]string{"organization": "b"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "", clientState(t, a, tokA), "gone from a at once")
	assert.Equal(t, "disconnected", clientState(t, a, tokB), "in b until it logs in there")

	// within a session renewal (20 s) and the client's reconnect
	require.Eventually(t, func() bool { return clientState(t, a, tokB) == "connected" }, 60*time.Second, 200*time.Millisecond,
		"the device reconnected into b")
	// the device is stored as connected just before its session is registered
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		var sessions []string
		assert.NoError(c, d.Owner.Select(&sessions, "SELECT tenant_id FROM client_sessions WHERE client_id = $1 AND lease_until > now()", peerClientID))
		assert.Equal(c, []string{"b"}, sessions)
	}, 10*time.Second, 50*time.Millisecond)
	c, s, _, _ := clientRows(t, d, "a", peerClientID, peerAuthID)
	assert.Equal(t, [2]int{0, 0}, [2]int{c, s}, "the old connection's close didn't store it in a again")
	assert.Equal(t, "", clientState(t, a, tokA))
	code, out = a.do(t, http.MethodGet, "/clients", tokA, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, []string{"a-web"}, clientNames(t, out))
}

// A device whose login found its credential in the source just before the move committed registers its session
// there after the move ended the old one: the recheck ends that one too, unless the credential is back.
func TestReleaseMovedClientEndsARacingSession(t *testing.T) {
	d := pgtest.New(t)
	seedTenants(t, d)
	ctx := context.Background()
	addMovableClient(t, d, "a", "mv01", nil)
	m := NewClientMover(d.App, nil)
	_, err := m.MoveClient(ctx, chserver.ClientMove{ClientID: "mv01", From: "a", To: "b", Operator: true, By: chserver.MoveActor{Username: "op"}})
	require.NoError(t, err)

	live := func() int {
		var n int
		require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM client_sessions WHERE tenant_id = 'a' AND client_id = 'mv01' AND lease_until > now()"))
		return n
	}
	register := func() {
		_, err := d.App.Exec("SELECT rport_register_session('a', 'mv01', 'node-1', $1, 60)", fmt.Sprintf("racing-session-%d", time.Now().UnixNano()))
		require.NoError(t, err)
		require.Equal(t, 1, live())
	}
	register()
	require.NoError(t, m.ReleaseMovedClient(ctx, "a", "mv01", "mv01-auth"))
	assert.Equal(t, 0, live())

	// moved back: a session in a is the device's own
	_, err = m.MoveClient(ctx, chserver.ClientMove{ClientID: "mv01", From: "b", To: "a", Operator: true, By: chserver.MoveActor{Username: "op"}})
	require.NoError(t, err)
	register()
	require.NoError(t, m.ReleaseMovedClient(ctx, "a", "mv01", "mv01-auth"))
	assert.Equal(t, 1, live())

	// the application role may run the release only in the tenant of its transaction
	_, err = d.App.Exec("SELECT rport_release_moved_client('a', 'mv01')")
	assert.ErrorContains(t, err, "not in tenant a's transaction")
	// the device role may not run it at all
	_, err = d.Device.Exec("SELECT rport_release_moved_client('a', 'mv01')")
	assert.ErrorContains(t, err, "permission denied")
}

// A door that is being created for a device known only from what a device process reported: the move waits for it, and is
// then refused. Without the wait, the door and a record of the device would stay behind.
func TestMoveWaitsForANewDoor(t *testing.T) {
	d, _ := moveFixture(t)
	ctx := context.Background()
	addMovableClient(t, d, "a", "mv02", nil)
	mustExec(t, d.Owner, `INSERT INTO client_state (tenant_id, client_id, client_auth_id, disconnected_at, details, reported_at)
		VALUES ('a', 'mv03', 'mv03-auth', now(), '{"name": "mv03"}', now())`)
	added, err := pgclientauth.New(d.App).Add(tenant.WithID(ctx, "a"), &clientsauth.ClientAuth{ID: "mv03-auth", Password: moverPassword})
	require.NoError(t, err)
	require.True(t, added)

	moved := make(chan error, 1)
	inTenant(t, d, "a", func(tx *sqlx.Tx) error {
		ok, err := postgres.LockClient(ctx, tx, "a", "mv03")
		require.NoError(t, err)
		require.True(t, ok)
		go func() {
			_, err := NewClientMover(d.App, nil).MoveClient(ctx, chserver.ClientMove{ClientID: "mv03", From: "a", To: "b", Operator: true})
			moved <- err
		}()
		select {
		case err := <-moved:
			t.Fatalf("the move didn't wait: %v", err)
		case <-time.After(500 * time.Millisecond):
		}
		_, err = tx.Exec(`INSERT INTO doors (tenant_id, id, name, entry_client_id, listen, exit_client_id, target,
				created_at, created_by, updated_at, updated_by)
			VALUES ('a', 'd1', 'to erp', 'mv03', '192.0.2.20:11112', 'mv02', '127.0.0.1:11112', now(), 'alice', now(), 'alice')`)
		return err
	})
	assert.ErrorIs(t, <-moved, chserver.ErrMoveHasDoors)
}

// A device that is a further entry or exit of a tunnel between devices isn't moved; a device that is in no tunnel moves
// while the organization has tunnels with further devices, which keep their devices (#41 H-1).
func TestMoveAndDoorMembers(t *testing.T) {
	d, _ := moveFixture(t)
	ctx := context.Background()
	for _, id := range []string{"mv11", "mv12", "mv13", "mv14", "mv15"} {
		addMovableClient(t, d, "a", id, nil)
	}
	mustExec(t, d.Owner, `INSERT INTO doors (tenant_id, id, name, entry_client_id, listen, exit_client_id, target,
			created_at, created_by, updated_at, updated_by)
		VALUES ('a', 'g1', 'group', 'mv11', '192.0.2.20:5432', 'mv13', '127.0.0.1:5432', now(), 'alice', now(), 'alice')`)
	mustExec(t, d.Owner, `INSERT INTO door_members (tenant_id, door_id, client_id, role, position)
		VALUES ('a', 'g1', 'mv12', 'entry', 1), ('a', 'g1', 'mv14', 'exit', 1)`)

	for _, member := range []string{"mv12", "mv14"} {
		_, err := NewClientMover(d.App, nil).MoveClient(ctx, chserver.ClientMove{ClientID: member, From: "a", To: "b", Operator: true, By: chserver.MoveActor{Username: "op"}})
		assert.ErrorIs(t, err, chserver.ErrMoveHasDoors, member)
	}
	_, err := NewClientMover(d.App, nil).MoveClient(ctx, chserver.ClientMove{ClientID: "mv15", From: "a", To: "b", Operator: true, By: chserver.MoveActor{Username: "op"}})
	require.NoError(t, err)
	var entry, exit string
	var members int
	inTenant(t, d, "a", func(tx *sqlx.Tx) error {
		if err := tx.QueryRow("SELECT entry_client_id, exit_client_id FROM doors WHERE id = 'g1'").Scan(&entry, &exit); err != nil {
			return err
		}
		return tx.Get(&members, "SELECT count(*) FROM door_members WHERE door_id = 'g1'")
	})
	assert.Equal(t, "mv11", entry)
	assert.Equal(t, "mv13", exit)
	assert.Equal(t, 2, members)
}
