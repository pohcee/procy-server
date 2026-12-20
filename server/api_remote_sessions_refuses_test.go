package chserver

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/remotesession"
	chshare "github.com/pohcee/procy-server/share"
)

func (a *terminalAPI) refusingDevice(kernel string, refuses ...string) {
	a.t.Helper()
	c, err := a.al.clientService.GetActiveByID(storageTestCtx(), "c1")
	require.NoError(a.t, err)
	c.Name, c.OSKernel, c.Refuses = "web-01", kernel, refuses
}

// A device that refuses the server: the website's terminal, desktop and files say so, with the way in from the
// person's computer (procy ssh, procy rdp for Windows), and nothing is dialed.
func TestRefusesServerRemoteSession(t *testing.T) {
	for name, tc := range map[string]struct {
		kernel, kind, code, msg string
	}{
		"terminal on linux": {"linux", remotesession.KindSSH, "device_refuses",
			"web-01 doesn't accept connections made by the Procy server, so the website can't open a terminal, desktop or files there. From your computer: procy ssh web-01."},
		"desktop on windows": {"windows", remotesession.KindRDP, "device_refuses",
			"web-01 doesn't accept connections made by the Procy server, so the website can't open a terminal, desktop or files there. From your computer: procy rdp web-01."},
		"terminal on windows": {"windows", remotesession.KindSSH, "device_refuses",
			"web-01 doesn't accept connections made by the Procy server, so the website can't open a terminal, desktop or files there. From your computer: procy rdp web-01."},
		"drive": {"linux", remotesession.KindSFTP, publicports.ErrCodeDeviceRefusesServer,
			"web-01 doesn't accept connections made by the Procy server (its [connections] accept_from_server setting)."},
		"windows share": {"windows", remotesession.KindSMB, publicports.ErrCodeDeviceRefusesServer,
			"web-01 doesn't accept connections made by the Procy server (its [connections] accept_from_server setting)."},
	} {
		t.Run(name, func(t *testing.T) {
			a := newTerminalAPI(t)
			a.refusingDevice(tc.kernel, chshare.RefuseServer)
			_, err := a.prepare("tunnels", remotesession.Open{Kind: tc.kind, Username: "u", Password: "p"})
			var e *remotesession.Error
			require.ErrorAs(t, err, &e)
			assert.Equal(t, tc.code, e.Code)
			assert.Equal(t, tc.msg, e.Message)

			// refused by the device's node, or by the device itself
			a.device.err = clienttunnel.DeviceRefuses(chshare.RefuseServer)
			_, err = a.backend("tunnels").Dial(storageTestCtx(), "c1", tc.kind, remotesession.Target{Host: "127.0.0.1", Port: 22})
			require.ErrorAs(t, err, &e)
			assert.Equal(t, tc.code, e.Code)
			assert.Equal(t, tc.msg, e.Message)
		})
	}
}

// A device that refuses only people: the website works as before.
func TestRefusesPeopleRemoteSessionUnchanged(t *testing.T) {
	a := newTerminalAPI(t)
	a.refusingDevice("linux", chshare.RefusePeople)
	_, err := a.prepare("tunnels", remotesession.Open{Username: "u", Password: "p"})
	require.NoError(t, err)
}
