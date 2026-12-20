package peer

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/dispatch"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/models"
)

// API on one node, the device on another: what the device refuses crosses as device_refuses, with what it refuses.
func TestRefusesAcrossNodes(t *testing.T) {
	forBothTransports(t, func(t *testing.T, pr *pair) {
		for _, what := range []string{chshare.RefuseServer, chshare.RefusePeople} {
			pr.local.err = clienttunnel.DeviceRefuses(what)
			_, err := pr.dispatcher.OpenStream(ctxA(), "c1", streamReq)
			assert.ErrorIs(t, err, dispatch.ErrDeviceRefuses)
			assert.NotErrorIs(t, err, dispatch.ErrTargetNotAllowed)
			assert.Equal(t, what, clienttunnel.RefusedWhat(err))

			_, err = pr.dispatcher.OpenSession(ctxA(), "c1", sessionReq)
			assert.ErrorIs(t, err, dispatch.ErrDeviceRefuses)
			assert.Equal(t, what, clienttunnel.RefusedWhat(err))
		}
		pr.local.err = nil
	})
}

// A port tunnel's refusal keeps its status and code.
func TestRefusesServerTunnelAcrossNodes(t *testing.T) {
	p := newPKI(t)
	pr := startPair(t, p.auth(t, "node-b", false, RoleDevice), p.auth(t, "node-a", false, RoleAPI))
	pr.local.err = errors2.APIError{HTTPStatus: http.StatusConflict, ErrCode: "ERR_CODE_DEVICE_REFUSES_SERVER",
		Message: "web-01 doesn't accept connections made by the Procy server (its [connections] accept_from_server setting)."}
	_, err := pr.dispatcher.StartTunnels(ctxA(), "c1", []*models.Remote{{RemoteHost: "127.0.0.1", RemotePort: "22"}})
	var ae errors2.APIError
	require.ErrorAs(t, err, &ae)
	assert.Equal(t, http.StatusConflict, ae.HTTPStatus)
	assert.Equal(t, "ERR_CODE_DEVICE_REFUSES_SERVER", ae.ErrCode)
	pr.local.err = nil
}

func TestWireDeviceRefuses(t *testing.T) {
	w := toWire(fmt.Errorf("opening: %w", clienttunnel.DeviceRefuses(chshare.RefuseServer)))
	assert.Equal(t, "device_refuses", w.Kind)
	err := w.err()
	assert.ErrorIs(t, err, dispatch.ErrDeviceRefuses)
	assert.Equal(t, chshare.RefuseServer, clienttunnel.RefusedWhat(err))

	// a device node before this release sends the device's rejection as target_not_allowed
	old := &wireError{Kind: kindNotAllowed, Message: "the device doesn't allow connections to this address: procy-refused: people"}
	err = old.err()
	assert.ErrorIs(t, err, dispatch.ErrDeviceRefuses)
	assert.Equal(t, chshare.RefusePeople, clienttunnel.RefusedWhat(err))

	// tunnel_allowed's own rejection is unchanged
	assert.ErrorIs(t, (&wireError{Kind: kindNotAllowed, Message: "x"}).err(), dispatch.ErrTargetNotAllowed)
	assert.False(t, errors.Is((&wireError{Kind: kindNotAllowed, Message: "x"}).err(), dispatch.ErrDeviceRefuses))
}
