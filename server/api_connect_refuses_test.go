package chserver

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
)

func (a *connectAPI) refuses(clientID string, refuses ...string) {
	a.t.Helper()
	c, err := a.al.clientService.GetByID(storageTestCtx(), clientID)
	require.NoError(a.t, err)
	c.Refuses = refuses
}

// A device that refuses people: 403 device_refuses on the preflight, device_refuses in the answer, nothing opened.
func TestRefusesPeopleConnect(t *testing.T) {
	a := newConnectAPI(t)
	a.echoTarget()
	a.refuses("c1", chshare.RefusePeople)
	want := "name of c1 doesn't accept connections from people's procy (its [connections] accept_people setting)."

	w, body := a.preflight("tunnels", "client_id=c1&port=22")
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, "device_refuses", errorCode(body))
	assert.Equal(t, want, errorTitle(body))

	ws, _, err := a.connectWS("tunnels", "client_id=c1&port=22&key="+keyParam+"&scheme=ssh")
	require.NoError(t, err)
	ans := readAnswer(t, ws)
	assert.Equal(t, false, ans["ok"])
	assert.Equal(t, "device_refuses", ans["code"])
	assert.Equal(t, want, ans["message"])
	assert.Empty(t, a.sessions.opened(), "no channel of any type")
	assert.Zero(t, a.device.dialCount(), "no stream")
}

// A device that refuses the server and can be reached encrypted: procy forward works, encrypted to the device.
func TestRefusesServerConnectEncrypted(t *testing.T) {
	a := newConnectAPI(t)
	a.echoTarget()
	a.refuses("c1", chshare.RefuseServer)

	w, body := a.preflight("tunnels", "client_id=c1&port=22")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, true, body["data"].(map[string]any)["encrypted"])

	ws, _, err := a.connectWS("tunnels", "client_id=c1&port=22&key="+keyParam+"&scheme=ssh")
	require.NoError(t, err)
	ans := readAnswer(t, ws)
	assert.Equal(t, true, ans["ok"], ans)
	assert.Equal(t, "device", ans["mode"])
	got := a.sessions.opened()
	require.Len(t, got, 1)
	assert.True(t, got[0].EndToEnd, "never plain")
}

// A device that refuses the server and can't be reached encrypted: refused, never mode server.
func TestRefusesServerConnectNoPlainAPI(t *testing.T) {
	a := newConnectAPI(t)
	a.echoTarget()
	a.refuses("c2", chshare.RefuseServer) // c2 has no device key
	want := "name of c2 doesn't accept connections made by the Procy server (its [connections] accept_from_server setting)."

	w, body := a.preflight("tunnels", "client_id=c2&port=22")
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, "device_refuses", errorCode(body))
	assert.Equal(t, want, errorTitle(body))

	ws, _, err := a.connectWS("tunnels", "client_id=c2&port=22&key="+keyParam+"&scheme=ssh")
	require.NoError(t, err)
	ans := readAnswer(t, ws)
	assert.Equal(t, "device_refuses", ans["code"])
	assert.Equal(t, want, ans["message"])

	// c1 can be, but the person sent no key
	a.refuses("c1", chshare.RefuseServer)
	ws, _, err = a.connectWS("tunnels", "client_id=c1&port=22&scheme=ssh")
	require.NoError(t, err)
	ans = readAnswer(t, ws)
	assert.Equal(t, "device_refuses", ans["code"])
	assert.Zero(t, a.device.dialCount(), "no plain stream")
}

func (d *dialingDispatcher) dialCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.reqs)
}
