package pgserver

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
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

// A device connected through a device process exists only as what that process reports (client_state), with no
// clients row. The API node's sweeps, a minute apart on its clock, don't take it for gone: its approval keeps running.
// A second device with its credential, connected through the device process, is held in the group by that credential.
func TestAccessRequestsOfDeviceOnlyReported(t *testing.T) {
	d := pgtest.New(t)
	ctx := tenant.WithID(context.Background(), tenant.Default)
	require.NoError(t, AddUser(ctx, d.App, tenant.Default, peerAdmin, testPassword, []string{"Administrators"}))
	require.NoError(t, AddUser(ctx, d.App, tenant.Default, "vendor", testPassword, []string{"vendors"}))
	_, err := pgclientauth.New(d.App).Add(ctx, &clientsauth.ClientAuth{ID: peerAuthID, Password: peerAuthPass})
	require.NoError(t, err)

	var shift atomic.Int64
	certs := newPeerCerts(t)
	a := startNodeOn(t, d, nodeSettings{nodeID: "node-a", cluster: certs.cluster(t, "node-a", "", peer.RoleAPI),
		opts: func(o *chserver.ServerOpts) {
			o.AccessRequestsNow = func() time.Time { return time.Now().Add(time.Duration(shift.Load())) }
			o.AccessRequestsSweepEvery = 100 * time.Millisecond
		}})
	listenB := freeAddr(t)
	startNodeOn(t, d, nodeSettings{nodeID: "node-b", role: "device", listen: listenB,
		cluster: certs.cluster(t, "node-b", freeAddr(t), peer.RoleDevice)})
	admin := a.login(t, peerAdmin)
	connectClient(t, listenB)
	require.Eventually(t, func() bool { return clientState(t, a, admin) == "connected" }, 20*time.Second, 100*time.Millisecond)
	var rows int
	require.NoError(t, d.Owner.Get(&rows, `SELECT count(*) FROM clients WHERE id = $1`, peerClientID))
	require.Zero(t, rows, "the device is only reported (client_state)")

	code, out := a.do(t, http.MethodPost, "/client-groups", admin, map[string]any{"id": "site",
		"params": map[string]any{"client_id": []string{peerClientID}}, "allowed_user_groups": []string{"vendors"}})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	code, out = a.do(t, http.MethodPut, "/access-requests/policies/site", admin, map[string]any{"max_minutes": 60})
	require.Equal(t, http.StatusOK, code, out["_raw"])

	vendor := a.login(t, "vendor")
	code, out = a.do(t, http.MethodPost, "/access-requests", vendor, map[string]any{"client_id": peerClientID,
		"reason": "maintenance", "minutes": 60})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	id := fmt.Sprint(out["data"].(map[string]any)["id"])
	code, out = a.do(t, http.MethodPost, "/access-requests/"+id+"/approve", admin, map[string]any{})
	require.Equal(t, http.StatusOK, code, out["_raw"])

	// running: approved, active and not ended
	running := func() string {
		code, out := a.do(t, http.MethodGet, "/access-requests/"+id, admin, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		r := out["data"].(map[string]any)
		return fmt.Sprintf("%v/%v/%v", r["state"], r["active"], r["end_reason"])
	}
	require.Equal(t, "approved/true/", running())
	for i := 0; i < 4; i++ { // sweeps more than a minute apart, as the API node sees the time
		shift.Add(int64(time.Minute + time.Second))
		time.Sleep(500 * time.Millisecond)
		require.Equal(t, "approved/true/", running(), "after the sweeps of minute %d", i+1)
	}

	// a second device with the same credential, through the device process: held by the credential
	connectClientWith(t, listenB, func(c *clientconfig.ClientConfig) { c.ID, c.Name = "dev2", "dev2" })
	var held []any
	require.Eventually(t, func() bool {
		code, out := a.do(t, http.MethodGet, "/access-requests/held", admin, nil)
		require.Equal(t, http.StatusOK, code, out["_raw"])
		held, _ = out["data"].([]any)
		return len(held) > 0
	}, 20*time.Second, 100*time.Millisecond)
	require.Len(t, held, 1)
	h := held[0].(map[string]any)
	assert.Equal(t, "dev2", h["client_id"])
	assert.Equal(t, "site", h["group_id"])
	assert.Equal(t, true, h["via_auth"])
	assert.Equal(t, peerAuthID, h["client_auth_id"])
	assert.Equal(t, "approved/true/", running())
}
