package connect

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/dispatch"
	chshare "github.com/pohcee/procy-server/share"
)

const serverRefusedMsg = "pacs-gateway doesn't accept connections made by the Procy server (its [connections] accept_from_server setting)."

// An updated device that refuses only the server: procy's connection works, encrypted to the device.
func TestRefusesServerConnectDeviceMode(t *testing.T) {
	b := &fakeBackend{}
	b.session = deviceSession(b, true)
	req := testRequest(false)
	req.RefusesServer = true
	a := readJSON(t, serve(t, b, req, Options{}))
	assert.Equal(t, true, a["ok"])
	assert.Equal(t, "device", a["mode"])
	assert.True(t, b.sessionReq.EndToEnd, "the device's node is told never to go plain")
}

// The same device when the connection can't be encrypted to it: device_refuses, never mode server.
func TestRefusesServerConnectNoPlain(t *testing.T) {
	for name, s := range map[string]func(*fakeBackend) func(dispatch.SessionRequest) (*dispatch.Session, error){
		"node old": func(*fakeBackend) func(dispatch.SessionRequest) (*dispatch.Session, error) {
			return func(dispatch.SessionRequest) (*dispatch.Session, error) { return nil, dispatch.ErrStreamUnsupported }
		},
		"no person key or device key": func(*fakeBackend) func(dispatch.SessionRequest) (*dispatch.Session, error) {
			return func(dispatch.SessionRequest) (*dispatch.Session, error) { return nil, dispatch.ErrDeviceOld }
		},
		"the device's node refuses": func(*fakeBackend) func(dispatch.SessionRequest) (*dispatch.Session, error) {
			return func(dispatch.SessionRequest) (*dispatch.Session, error) {
				return nil, clienttunnel.DeviceRefuses(chshare.RefuseServer)
			}
		},
		"a node that answers plain anyway": func(b *fakeBackend) func(dispatch.SessionRequest) (*dispatch.Session, error) {
			return deviceSession(b, false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := &fakeBackend{}
			b.session = s(b)
			req := testRequest(false)
			req.RefusesServer = true
			a := readJSON(t, serve(t, b, req, Options{}))
			assert.Equal(t, false, a["ok"])
			assert.Equal(t, "device_refuses", a["code"])
			assert.Equal(t, serverRefusedMsg, a["message"])
			assert.Equal(t, 0, b.streamCalls(), "no plain stream")
		})
	}
}

// A device that refuses people, found out by its own rejection or its node.
func TestRefusesPeopleConnectAnswer(t *testing.T) {
	b := &fakeBackend{session: func(dispatch.SessionRequest) (*dispatch.Session, error) {
		return nil, clienttunnel.DeviceRefuses(chshare.RefusePeople)
	}}
	a := readJSON(t, serve(t, b, testRequest(false), Options{}))
	assert.Equal(t, false, a["ok"])
	assert.Equal(t, "device_refuses", a["code"])
	assert.Equal(t, "pacs-gateway doesn't accept connections from people's procy (its [connections] accept_people setting).",
		a["message"])
	assert.Equal(t, 0, b.streamCalls())
}

// The device refuses, and nobody knew: a node too old for sessions doesn't fall back to plain either.
func TestRefusesServerByTheDeviceOnly(t *testing.T) {
	b := &fakeBackend{session: func(dispatch.SessionRequest) (*dispatch.Session, error) {
		return nil, clienttunnel.DeviceRefuses(chshare.RefuseServer)
	}}
	a := readJSON(t, serve(t, b, testRequest(false), Options{}))
	assert.Equal(t, "device_refuses", a["code"])
	assert.Equal(t, serverRefusedMsg, a["message"])
}

// An old client (nothing reported): as before.
func TestOldClientConnectUnchanged(t *testing.T) {
	b := &fakeBackend{session: func(dispatch.SessionRequest) (*dispatch.Session, error) { return nil, dispatch.ErrStreamUnsupported }}
	a := readJSON(t, serve(t, b, testRequest(false), Options{}))
	assert.Equal(t, true, a["ok"])
	assert.Equal(t, "server", a["mode"])
	assert.False(t, b.sessionReq.EndToEnd)
}

// Without a person key the connection could only be plain: refused before anything is opened.
func TestRefusesServerConnectNoPersonKey(t *testing.T) {
	b := &fakeBackend{session: func(dispatch.SessionRequest) (*dispatch.Session, error) { panic("opened") }}
	req := testRequest(false)
	req.RefusesServer = true
	req.Session.PersonKey = ""
	a := readJSON(t, serve(t, b, req, Options{}))
	assert.Equal(t, "device_refuses", a["code"])
	assert.Equal(t, serverRefusedMsg, a["message"])
}
