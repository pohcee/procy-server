package pgserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/peer"
	"github.com/pohcee/procy-server/server/remotedesktop/rdtest"
	pgclientauth "github.com/pohcee/procy-server/server/storage/postgres/clientauth"
	pgclients "github.com/pohcee/procy-server/server/storage/postgres/clients"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/tenant"
)

// A remote desktop on a cluster: an api process with guacd, a device process that has the device, and two organizations
// that know a device of the same ID. Everything stays in the organization that opened the desktop.
func TestDesktopsOfOrganizations(t *testing.T) {
	d := pgtest.New(t)
	seedTenants(t, d)
	join(t, d, "b", "alice", "Administrators")
	_, err := pgclientauth.New(d.App).Add(tenant.WithID(t.Context(), "a"), &clientsauth.ClientAuth{ID: peerAuthID, Password: peerAuthPass})
	require.NoError(t, err)
	gone := time.Now()
	require.NoError(t, pgclients.New(d.App, nil).Save(tenant.WithID(t.Context(), "b"),
		&clientdata.Client{ID: peerClientID, ClientAuthID: "auth-b", Name: peerClientID, DisconnectedAt: &gone}))

	guacd := rdtest.NewGuacd(t)
	machine := rdtest.NewMachine(t, "Desk-Pass-1")
	certs := newPeerCerts(t)
	listen, peerAddr := freeAddr(t), freeAddr(t)
	h := startNodeOn(t, d, nodeSettings{nodeID: "node-a", cluster: certs.cluster(t, "node-a", "", peer.RoleAPI),
		extra: fmt.Sprintf("[remote_desktop]\n  guacd_address = %q\n", guacd.Address())})
	startNodeOn(t, d, nodeSettings{nodeID: "node-b", role: "all", apiOff: true, listen: listen,
		cluster: certs.cluster(t, "node-b", peerAddr, peer.RoleAPI, peer.RoleDevice)})
	connectClient(t, listen, "127.0.0.1")
	aliceA, aliceB, bob := h.loginTo(t, "alice", "a"), h.loginTo(t, "alice", "b"), h.login(t, "bob")
	require.Eventually(t, func() bool { return clientState(t, h, aliceA) == "connected" }, 20*time.Second, 100*time.Millisecond)
	assert.Equal(t, true, capabilities(t, h, aliceA)["remote_desktop"])

	// send opens a websocket with a first frame, and returns the first answer that isn't about progress.
	send := func(token string, frame map[string]any) (map[string]any, *websocket.Conn) {
		t.Helper()
		conn, resp, err := websocket.DefaultDialer.Dial(strings.Replace(h.base, "http://", "ws://", 1)+"/ws/remote-sessions?access_token="+token, nil)
		require.NoError(t, err)
		resp.Body.Close()
		t.Cleanup(func() { conn.Close() })
		require.NoError(t, conn.WriteJSON(frame))
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(time.Minute)))
		for {
			kind, data, err := conn.ReadMessage()
			require.NoError(t, err)
			var f map[string]any
			if kind == websocket.TextMessage {
				require.NoError(t, json.Unmarshal(data, &f))
				if f["type"] != "status" {
					return f, conn
				}
			}
		}
	}
	rows := func(tid tenant.ID, query string) (n int) {
		t.Helper()
		inTenant(t, d, tid, func(tx *sqlx.Tx) error { return tx.Get(&n, query) })
		return n
	}
	const remoteSessions = "SELECT count(*) FROM auditlog WHERE application = 'client.remote_session'"
	open := func() map[string]any {
		return map[string]any{"type": "open", "client_id": peerClientID, "kind": "rdp", "host": "127.0.0.1", "port": machine.Port(),
			"desktop": map[string]any{"width": 1024, "height": 768}}
	}
	first := open()
	first["username"], first["password"], first["save"] = `CORP\ann`, "Desk-Pass-1", true
	ready, conn := send(aliceA, first)
	require.Equal(t, "ready", ready["type"], "%v", ready)
	ended := func(count int) {
		t.Helper()
		require.NoError(t, conn.WriteJSON(map[string]any{"type": "disconnect"}))
		require.Eventually(t, func() bool { return rows("a", remoteSessions+" AND action = 'end'") == count }, 10*time.Second, 20*time.Millisecond)
	}
	ended(1)

	// with the saved sign-in from now on
	ready, conn = send(aliceA, open())
	require.Equal(t, "ready", ready["type"], "%v", ready)
	assert.NotZero(t, ready["credential_id"])
	conn.Close()
	resume := map[string]any{"type": "resume", "session_id": ready["session_id"], "token": ready["resume_token"], "received": 0,
		"desktop": map[string]any{"width": 1024, "height": 768}}
	signIns := len(machine.Received())
	for name, token := range map[string]string{"the same person in b": aliceB, "the administrator of b": bob} {
		f, _ := send(token, resume)
		assert.Equal(t, "resume_failed", f["code"], "%s: %v", name, f)
		f, _ = send(token, open())
		assert.Equal(t, "device_offline", f["code"], "%s: %v", name, f)
		withID := open()
		withID["credential_id"] = ready["credential_id"]
		f, _ = send(token, withID)
		assert.Equal(t, "error", f["type"], "%s: %v", name, f)
		code, out := h.do(t, http.MethodGet, "/clients/"+peerClientID+"/credentials", token, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		assert.Empty(t, out["data"], name)
	}
	assert.Len(t, machine.Received(), signIns, "nothing was sent to the machine for them")
	var f map[string]any
	f, conn = send(aliceA, resume)
	require.Equal(t, "ready", f["type"], "%v", f)
	ended(2)

	for query, want := range map[string]int{
		"SELECT count(*) FROM client_known_hosts WHERE algorithm = 'x509'":                            1,
		"SELECT count(*) FROM client_credentials WHERE type = 'rdp' AND domain = 'CORP'":              1,
		remoteSessions + " AND action = 'start'":                                                      2,
		"SELECT count(*) FROM auditlog WHERE application = 'client.credential' AND action = 'create'": 1,
		remoteSessions + " AND username <> 'alice'":                                                   0,
	} {
		assert.Equal(t, want, rows("a", query), query)
		assert.Zero(t, rows("b", query), query)
	}
}
