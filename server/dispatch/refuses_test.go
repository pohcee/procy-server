package dispatch

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/publicports"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

// A port tunnel to a device that refuses the server: answered with the code, and the device isn't asked anything.
func TestLocalRefusesServerTunnel(t *testing.T) {
	conn := &recordingConn{ConnMock: test.NewConnMock(), reply: []byte(`{"IsAllowed":true}`)}
	cl := clients.New(t).ID("c1").Logger(testLog).Connection(conn).Build()
	cl.Name = "web-01"
	cl.Refuses = []string{chshare.RefuseServer}
	d, _ := newLocal(t, cl)

	_, errAllowed := d.IsTunnelAllowed(defaultCtx(), "c1", "127.0.0.1:22")
	_, errStart := d.StartTunnels(defaultCtx(), "c1", []*models.Remote{{RemoteHost: "127.0.0.1", RemotePort: "22"}})
	for _, err := range []error{errAllowed, errStart} {
		var ae errors2.APIError
		require.ErrorAs(t, err, &ae)
		assert.Equal(t, http.StatusConflict, ae.HTTPStatus)
		assert.Equal(t, publicports.ErrCodeDeviceRefusesServer, ae.ErrCode)
		assert.Equal(t, "web-01 doesn't accept connections made by the Procy server (its [connections] "+
			"accept_from_server setting).", ae.Message)
	}
	assert.Empty(t, conn.types, "nothing sent to the device")
}

// A client that said nothing is asked as before.
func TestLocalOldClientTunnelAsked(t *testing.T) {
	conn := &recordingConn{ConnMock: test.NewConnMock(), reply: []byte(`{"IsAllowed":true}`)}
	cl := clients.New(t).ID("c1").Logger(testLog).Connection(conn).Build()
	d, _ := newLocal(t, cl)
	allowed, err := d.IsTunnelAllowed(defaultCtx(), "c1", "127.0.0.1:22")
	require.NoError(t, err)
	assert.True(t, allowed)
	assert.Len(t, conn.types, 1)
}
