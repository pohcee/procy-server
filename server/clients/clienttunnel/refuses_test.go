package clienttunnel

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/session"
)

// refusingDevice rejects every channel as an updated client does by its [connections] settings.
func refusingDevice(t *testing.T) *device {
	return newDevice(t, func(ch ssh.NewChannel) {
		what := chshare.RefuseServer
		if ch.ChannelType() == session.ChannelType {
			what = chshare.RefusePeople
		}
		_ = ch.Reject(ssh.Prohibited, chshare.RefusedPrefix+" "+what)
	})
}

// A device that refuses, whatever the server knew of it: its rejection is ErrDeviceRefuses, not ErrTargetNotAllowed.
func TestDeviceRejectsAnyway(t *testing.T) {
	d := refusingDevice(t)
	req := StreamRequest{Host: "127.0.0.1", Port: 22}

	_, err := OpenStream(context.Background(), d.conn, req, StreamOptions{openTimeout: 5 * time.Second})
	require.ErrorIs(t, err, ErrDeviceRefuses)
	assert.NotErrorIs(t, err, ErrTargetNotAllowed)
	assert.Equal(t, chshare.RefuseServer, RefusedWhat(err))

	dev := DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey}
	_, err = OpenSession(context.Background(), d.conn, dev, sessionRequest(req, testPersonKey, true), StreamOptions{})
	require.ErrorIs(t, err, ErrDeviceRefuses)
	assert.Equal(t, chshare.RefusePeople, RefusedWhat(err))
}

// tunnel_allowed's own rejection stays ErrTargetNotAllowed.
func TestTunnelAllowedIsNotARefusal(t *testing.T) {
	d := newDevice(t, nil)
	_, err := OpenStream(context.Background(), d.conn, StreamRequest{Host: "127.0.0.1", Port: 1},
		StreamOptions{openTimeout: 5 * time.Second})
	require.ErrorIs(t, err, ErrTargetNotAllowed)
	assert.NotErrorIs(t, err, ErrDeviceRefuses)
}

func TestDeviceRefusesError(t *testing.T) {
	for _, what := range []string{chshare.RefuseServer, chshare.RefusePeople, ""} {
		err := DeviceRefuses(what)
		assert.ErrorIs(t, err, ErrDeviceRefuses)
		assert.Equal(t, what, RefusedWhat(err))
		// as an error message, e.g. through a peer call
		assert.Equal(t, what, RefusedWhat(errors.New(err.Error())))
		assert.Equal(t, what, RefusedWhat(fmt.Errorf("wrapped: %w", err)))
	}
	assert.Empty(t, RefusedWhat(errors.New("something else")))
	assert.Empty(t, RefusedWhat(nil))
}

func TestRefusalMessages(t *testing.T) {
	assert.Equal(t, "web-01 doesn't accept connections made by the Procy server, so the website can't open a "+
		"terminal, desktop or files there. From your computer: procy ssh web-01.", WebsiteRefusedMessage("web-01", false))
	assert.Equal(t, "pc-01 doesn't accept connections made by the Procy server, so the website can't open a "+
		"terminal, desktop or files there. From your computer: procy rdp pc-01.", WebsiteRefusedMessage("pc-01", true))
	assert.Equal(t, "web-01 doesn't accept connections from people's procy (its [connections] accept_people setting).",
		PeopleRefusedMessage("web-01"))
}
