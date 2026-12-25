package pgserver

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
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

// An approval of a recorded desktop on a cluster: the desktop opens recorded although the organization doesn't record
// desktops, nothing else opens, another organization gets nothing, and the desktop ends with the approval.
func TestRecordedDesktopApprovalOnACluster(t *testing.T) {
	d := pgtest.New(t)
	seedTenants(t, d)
	require.NoError(t, AddUser(t.Context(), d.App, "a", "vendor", testPassword, []string{"vendors"}))
	_, err := pgclientauth.New(d.App).Add(tenant.WithID(t.Context(), "a"), &clientsauth.ClientAuth{ID: peerAuthID, Password: peerAuthPass})
	require.NoError(t, err)
	gone := time.Now() // the same device ID in b
	require.NoError(t, pgclients.New(d.App, nil).Save(tenant.WithID(t.Context(), "b"),
		&clientdata.Client{ID: peerClientID, ClientAuthID: "auth-b", Name: peerClientID, DisconnectedAt: &gone}))

	guacd := rdtest.NewGuacd(t)
	machine := rdtest.NewMachine(t, "Desk-Pass-1")
	certs := newPeerCerts(t)
	listen, peerAddr := freeAddr(t), freeAddr(t)
	store := filepath.Join(t.TempDir(), "desktops")
	h := startNodeOn(t, d, nodeSettings{nodeID: "node-a", cluster: certs.cluster(t, "node-a", "", peer.RoleAPI),
		extra: fmt.Sprintf("[remote_desktop]\n  guacd_address = %q\n[recordings]\n  desktop_store = \"directory\"\n  desktop_directory = %q\n",
			guacd.Address(), store)})
	startNodeOn(t, d, nodeSettings{nodeID: "node-b", role: "device", listen: listen,
		cluster: certs.cluster(t, "node-b", peerAddr, peer.RoleDevice)})
	connectClient(t, listen, "127.0.0.1")
	alice, vendor, bob := h.loginTo(t, "alice", "a"), h.loginTo(t, "vendor", "a"), h.login(t, "bob")
	require.Eventually(t, func() bool { return clientState(t, h, alice) == "connected" }, 20*time.Second, 100*time.Millisecond)
	assert.Equal(t, true, capabilities(t, h, alice)["recorded_desktop_access"])

	type ws struct{ *websocket.Conn }
	send := func(token string, frame map[string]any) (map[string]any, ws) {
		t.Helper()
		conn, resp, err := websocket.DefaultDialer.Dial(strings.Replace(h.base, "http://", "ws://", 1)+"/ws/remote-sessions?access_token="+token, nil)
		if err != nil && resp != nil {
			body, _ := io.ReadAll(resp.Body)
			require.NoError(t, err, "%d %s", resp.StatusCode, body)
		}
		require.NoError(t, err)
		resp.Body.Close()
		t.Cleanup(func() { conn.Close() })
		require.NoError(t, conn.WriteJSON(frame))
		return next(t, conn, time.Minute), ws{conn}
	}
	open := func() map[string]any {
		return map[string]any{"type": "open", "client_id": peerClientID, "kind": "rdp", "host": "127.0.0.1", "port": machine.Port(),
			"desktop": map[string]any{"width": 1024, "height": 768}, "username": `CORP\ann`, "password": "Desk-Pass-1"}
	}
	// the administrator trusts the device's certificate
	ready, conn := send(alice, open())
	require.Equal(t, "ready", ready["type"], "%v", ready)
	assert.Nil(t, ready["recording"], "the organization doesn't record desktops")
	require.NoError(t, conn.WriteJSON(map[string]any{"type": "disconnect"}))

	code, out := h.do(t, http.MethodPut, "/user-groups/vendors", alice, map[string]any{"permissions": map[string]bool{"tunnels": true}})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/client-groups", alice, map[string]any{"id": "site",
		"params": map[string]any{"client_id": []string{peerClientID}}, "allowed_user_groups": []string{"vendors"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	code, out = h.do(t, http.MethodPut, "/access-requests/policies/site", alice, map[string]any{"max_minutes": 60})
	require.Equal(t, http.StatusOK, code, out["_raw"])

	// desktop recordings are turned on by the operators: off, a recorded desktop can't be chosen
	var kinds []map[string]any
	status, got := h.do(t, http.MethodGet, "/access-requests/kinds", vendor, nil)
	require.Equal(t, http.StatusOK, status, got["_raw"])
	raw, _ := json.Marshal(got["data"])
	require.NoError(t, json.Unmarshal(raw, &kinds))
	require.Len(t, kinds, 4, got["_raw"])
	assert.Equal(t, false, kinds[2]["available"], "desktop recordings off")
	assert.Contains(t, kinds[2]["message"], "Procy's operators")
	code, out = h.do(t, http.MethodPut, "/operator/organizations/a/features/desktop_recordings", h.login(t, "op"),
		map[string]any{"enabled": true})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	require.Eventually(t, func() bool {
		status, got := h.do(t, http.MethodGet, "/access-requests/kinds", vendor, nil)
		require.Equal(t, http.StatusOK, status, got["_raw"])
		raw, _ := json.Marshal(got["data"])
		require.NoError(t, json.Unmarshal(raw, &kinds))
		return len(kinds) == 4 && kinds[2]["available"] == true
	}, 30*time.Second, 100*time.Millisecond, "the store passes its check")

	code, out = h.do(t, http.MethodPost, "/access-requests", vendor, map[string]any{"client_id": peerClientID,
		"kind": "recorded_desktop", "reason": "look at the screen", "minutes": 30})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	id := fmt.Sprint(out["data"].(map[string]any)["id"])
	code, out = h.do(t, http.MethodPost, "/access-requests/"+id+"/approve", alice, map[string]any{})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "recorded_desktop", out["data"].(map[string]any)["kind"])

	ready, conn = send(vendor, open())
	require.Equal(t, "ready", ready["type"], "%v", ready)
	assert.Equal(t, "required", ready["recording"])
	assert.Equal(t, true, ready["recorded_only"])
	assert.Equal(t, true, ready["no_clipboard"])
	connects := guacd.Connects()
	assert.Equal(t, "true", connects[len(connects)-1]["disable-copy"], "no clipboard on this node either")
	assert.Equal(t, "true", connects[len(connects)-1]["disable-paste"])

	f, _ := send(vendor, map[string]any{"type": "open", "client_id": peerClientID, "kind": "ssh", "cols": 80, "rows": 24})
	assert.Equal(t, "access_request_required", f["code"], "no terminal: %v", f)
	code, out = h.do(t, http.MethodPut, "/clients/"+peerClientID+"/tunnels?local=8080&remote=127.0.0.1:5900&scheme=vnc", vendor, nil)
	assert.Equal(t, http.StatusForbidden, code, out["_raw"])
	assert.Contains(t, out["_raw"], "VNC sessions aren't recorded")
	f, _ = send(bob, open())
	assert.Equal(t, "device_offline", f["code"], "another organization: %v", f)

	code, out = h.do(t, http.MethodPost, "/access-requests/"+id+"/end", alice, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	for {
		f := next(t, conn.Conn, time.Minute)
		if f["type"] == "exit" {
			assert.Equal(t, "access_ended", f["reason"])
			break
		}
	}
}

// next returns the next text frame of conn that isn't about progress.
func next(t *testing.T, conn *websocket.Conn, within time.Duration) map[string]any {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(within)))
	for {
		kind, data, err := conn.ReadMessage()
		require.NoError(t, err)
		if kind != websocket.TextMessage {
			continue
		}
		var f map[string]any
		require.NoError(t, json.Unmarshal(data, &f))
		if f["type"] != "status" && f["type"] != "pong" {
			return f
		}
	}
}
