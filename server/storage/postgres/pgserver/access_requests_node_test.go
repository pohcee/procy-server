package pgserver

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// Turning on access requests on an API node closes the public tunnels of the group's devices that another node holds,
// also those opened before, and lists them; the next one is refused. With B a device process too, which reads the
// setting through its granted function.
func TestAccessRequestsCloseTunnelsOnAnotherNode(t *testing.T) {
	for _, role := range []string{"all", "device"} {
		t.Run(role, func(t *testing.T) {
			d := pgtest.New(t)
			dsn := ""
			if role == "device" {
				dsn = d.DeviceURL
			}
			a, token := portsCluster(t, d, role, dsn)
			id, port, conn := openTunnel(t, a, token)

			code, out := a.do(t, http.MethodPost, "/client-groups", token, map[string]any{"id": "site",
				"params": map[string]any{"client_id": []string{peerClientID}}})
			require.Equal(t, http.StatusCreated, code, out["_raw"])
			code, out = a.do(t, http.MethodPut, "/access-requests/policies/site", token, map[string]any{"max_minutes": 60})
			require.Equal(t, http.StatusOK, code, out["_raw"])
			closed, _ := out["data"].(map[string]any)["closed_public_tunnels"].([]any)
			require.Len(t, closed, 1, out["_raw"])
			assert.Equal(t, id, closed[0].(map[string]any)["tunnel_id"])

			assertClosed(t, conn, port, 15*time.Second)
			assert.Eventually(t, func() bool { return tunnelCount(t, a, token) == 0 }, 15*time.Second, 100*time.Millisecond)
			code, out = a.do(t, http.MethodPut, "/clients/"+peerClientID+"/tunnels?remote="+echoServer(t)+"&scheme=other", token, nil)
			assert.Equal(t, http.StatusForbidden, code, out["_raw"])
			assert.Contains(t, out["_raw"], "access_request_required")
			assert.Equal(t, "connected", clientState(t, a, token), "the device stays connected")
		})
	}
}
