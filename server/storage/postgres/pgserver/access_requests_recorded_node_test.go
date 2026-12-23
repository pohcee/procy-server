package pgserver

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chserver "github.com/pohcee/procy-server/server"
	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/peer"
	pgclientauth "github.com/pohcee/procy-server/server/storage/postgres/clientauth"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/tenant"
)

// Devices connected through a device process exist only as what that process reports (client_state). When their
// group comes to require recorded terminals (here set in the database, as by another node), the API node's sweep
// narrows their approvals of the device in the data: of the device in the group, and of a second device held by its
// credential.
func TestRecordedTerminalNarrowsDevicesOnlyReported(t *testing.T) {
	d := pgtest.New(t)
	ctx := tenant.WithID(context.Background(), tenant.Default)
	require.NoError(t, AddUser(ctx, d.App, tenant.Default, peerAdmin, testPassword, []string{"Administrators"}))
	require.NoError(t, AddUser(ctx, d.App, tenant.Default, "vendor", testPassword, []string{"vendors"}))
	_, err := pgclientauth.New(d.App).Add(ctx, &clientsauth.ClientAuth{ID: peerAuthID, Password: peerAuthPass})
	require.NoError(t, err)

	certs := newPeerCerts(t)
	a := startNodeOn(t, d, nodeSettings{nodeID: "node-a", cluster: certs.cluster(t, "node-a", "", peer.RoleAPI),
		opts: func(o *chserver.ServerOpts) { o.AccessRequestsSweepEvery = 100 * time.Millisecond }})
	listenB := freeAddr(t)
	startNodeOn(t, d, nodeSettings{nodeID: "node-b", role: "device", listen: listenB,
		cluster: certs.cluster(t, "node-b", freeAddr(t), peer.RoleDevice)})
	admin := a.login(t, peerAdmin)
	connectClient(t, listenB)
	require.Eventually(t, func() bool { return clientState(t, a, admin) == "connected" }, 20*time.Second, 100*time.Millisecond)

	code, out := a.do(t, http.MethodPost, "/client-groups", admin, map[string]any{"id": "site",
		"params": map[string]any{"client_id": []string{peerClientID}}, "allowed_user_groups": []string{"vendors"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	code, out = a.do(t, http.MethodPut, "/access-requests/policies/site", admin, map[string]any{"max_minutes": 60})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	// the vendors may use dev2 through a group of its own, without a policy: it needs approval by the credential
	code, out = a.do(t, http.MethodPost, "/client-groups", admin, map[string]any{"id": "second",
		"params": map[string]any{"client_id": []string{"dev2"}}, "allowed_user_groups": []string{"vendors"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	connectClientWith(t, listenB, func(c *clientconfig.ClientConfig) { c.ID, c.Name = "dev2", "dev2" })
	require.Eventually(t, func() bool {
		code, out := a.do(t, http.MethodGet, "/access-requests/held", admin, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		held, _ := out["data"].([]any)
		return len(held) > 0
	}, 20*time.Second, 100*time.Millisecond)
	var rows int
	require.NoError(t, d.Owner.Get(&rows, `SELECT count(*) FROM clients WHERE id IN ($1, 'dev2')`, peerClientID))
	require.Zero(t, rows, "the devices are only reported (client_state)")

	vendor := a.login(t, "vendor")
	ids := map[string]string{}
	for _, c := range []string{peerClientID, "dev2"} {
		code, out := a.do(t, http.MethodPost, "/access-requests", vendor, map[string]any{"client_id": c, "reason": "maintenance", "minutes": 60})
		require.Equal(t, http.StatusCreated, code, out["_raw"])
		ids[c] = fmt.Sprint(out["data"].(map[string]any)["id"])
		code, out = a.do(t, http.MethodPost, "/access-requests/"+ids[c]+"/approve", admin, map[string]any{})
		require.Equal(t, http.StatusOK, code, out["_raw"])
		assert.Equal(t, "device", out["data"].(map[string]any)["kind"])
	}

	_, err = d.Owner.Exec(`UPDATE access_request_policies SET recorded_terminal_only = true WHERE group_id = 'site'`)
	require.NoError(t, err)
	for c, id := range ids {
		require.Eventually(t, func() bool {
			var kind string
			var port int
			require.NoError(t, d.Owner.QueryRow(`SELECT kind, service_port FROM access_requests WHERE id = $1`, id).Scan(&kind, &port))
			return kind == "recorded_terminal" && port == -1
		}, 20*time.Second, 100*time.Millisecond, "the approval of %s is narrowed in the data", c)
	}
}
