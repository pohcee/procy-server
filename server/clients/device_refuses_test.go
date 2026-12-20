package clients

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	apiErrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/test"
)

const refusesTestPersonKey = "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"

// countingConn counts the channels the server opens; it opens none.
type countingConn struct {
	*test.ConnMock
	opened atomic.Int32
}

func (c *countingConn) OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	c.opened.Add(1)
	return nil, nil, errors.New("connect: connection refused")
}

func refusingClient(t *testing.T, conn ssh.Conn, refuses ...string) *clientdata.Client {
	c := New(t).ID("c1").Logger(testLog).Connection(conn).Build()
	c.Name = "web-01"
	c.Refuses = refuses
	c.ConnectVersion = session.Version
	c.DeviceKey = "SHA256:xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
	return c
}

func TestRefuseFor(t *testing.T) {
	for name, tc := range map[string]struct {
		refuses                 []string
		stream, tunnel, session bool // refused
	}{
		"old client":   {nil, false, false, false},
		"accepts both": {[]string{}, false, false, false},
		"server":       {[]string{chshare.RefuseServer}, true, true, false},
		"people":       {[]string{chshare.RefusePeople}, false, false, true},
		"both":         {[]string{chshare.RefuseServer, chshare.RefusePeople}, true, true, true},
		"unknown":      {[]string{"later"}, false, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			c := refusingClient(t, nil, tc.refuses...)
			assert.Equal(t, tc.stream, refuseFor(c, refuseStream) != nil, "stream")
			assert.Equal(t, tc.tunnel, refuseFor(c, refuseTunnel) != nil, "tunnel")
			assert.Equal(t, tc.session, refuseFor(c, refuseSession) != nil, "session")
		})
	}
}

func TestRefusesServerStream(t *testing.T) {
	conn := &countingConn{ConnMock: test.NewConnMock()}
	s := &ClientServiceProvider{}
	_, err := s.OpenStream(context.Background(), refusingClient(t, conn, chshare.RefuseServer),
		clienttunnel.StreamRequest{Host: "127.0.0.1", Port: 22, Scheme: "ssh"})
	require.ErrorIs(t, err, clienttunnel.ErrDeviceRefuses)
	assert.Equal(t, chshare.RefuseServer, clienttunnel.RefusedWhat(err))
	assert.Zero(t, conn.opened.Load(), "no channel")
}

func TestRefusesServerTunnel(t *testing.T) {
	s := &ClientServiceProvider{}
	_, err := s.StartTunnel(refusingClient(t, nil, chshare.RefuseServer),
		&models.Remote{LocalHost: "0.0.0.0", LocalPort: "20000", RemoteHost: "127.0.0.1", RemotePort: "22"}, nil)
	var ae apiErrors.APIError
	require.ErrorAs(t, err, &ae)
	assert.Equal(t, http.StatusConflict, ae.HTTPStatus)
	assert.Equal(t, publicports.ErrCodeDeviceRefusesServer, ae.ErrCode)
	assert.Equal(t, "web-01 doesn't accept connections made by the Procy server (its [connections] accept_from_server setting).",
		ae.Message)
}

func TestRefusesPeopleSession(t *testing.T) {
	conn := &countingConn{ConnMock: test.NewConnMock()}
	s := &ClientServiceProvider{}
	_, err := s.OpenSession(context.Background(), refusingClient(t, conn, chshare.RefusePeople),
		clienttunnel.SessionRequest{StreamRequest: clienttunnel.StreamRequest{Host: "127.0.0.1", Port: 22},
			PersonKey: refusesTestPersonKey})
	require.ErrorIs(t, err, clienttunnel.ErrDeviceRefuses)
	assert.Equal(t, chshare.RefusePeople, clienttunnel.RefusedWhat(err))
	assert.Zero(t, conn.opened.Load(), "no channel of any type")
}

// A device that refuses only the server: a person's connection goes encrypted to the device, never plain.
func TestRefusesServerSessionNoPlain(t *testing.T) {
	for name, tc := range map[string]struct {
		personKey string
		old       bool // the device's client can't take procy-connect channels
	}{
		"no person key":      {"", false},
		"device without key": {refusesTestPersonKey, true},
	} {
		t.Run(name, func(t *testing.T) {
			conn := &countingConn{ConnMock: test.NewConnMock()}
			c := refusingClient(t, conn, chshare.RefuseServer)
			if tc.old {
				c.DeviceKey = ""
			}
			_, err := (&ClientServiceProvider{}).OpenSession(context.Background(), c, clienttunnel.SessionRequest{
				StreamRequest: clienttunnel.StreamRequest{Host: "127.0.0.1", Port: 22}, PersonKey: tc.personKey})
			require.ErrorIs(t, err, clienttunnel.ErrDeviceRefuses)
			assert.Equal(t, chshare.RefuseServer, clienttunnel.RefusedWhat(err))
			assert.Zero(t, conn.opened.Load(), "no rport channel")
		})
	}
}

func TestOldClientNeverRefused(t *testing.T) {
	conn := &countingConn{ConnMock: test.NewConnMock()}
	c := refusingClient(t, conn)
	c.ConnectVersion, c.DeviceKey = 0, ""
	s := &ClientServiceProvider{}
	_, err := s.OpenStream(context.Background(), c, clienttunnel.StreamRequest{Host: "127.0.0.1", Port: 22})
	assert.NotErrorIs(t, err, clienttunnel.ErrDeviceRefuses)
	_, err = s.OpenSession(context.Background(), c, clienttunnel.SessionRequest{
		StreamRequest: clienttunnel.StreamRequest{Host: "127.0.0.1", Port: 22}})
	assert.NotErrorIs(t, err, clienttunnel.ErrDeviceRefuses)
	assert.Equal(t, int32(2), conn.opened.Load(), "both went to the device, plain, as before")
}
