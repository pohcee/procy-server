package chclient

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v3/host"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/client/system"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/test"
)

func boolp(b bool) *bool { return &b }

func connectionsConfig(acceptServer, acceptPeople bool) *clientconfig.Config {
	return &clientconfig.Config{Connections: clientconfig.ConnectionsConfig{
		AcceptFromServer: boolp(acceptServer), AcceptPeople: boolp(acceptPeople),
	}}
}

// openRport opens an rport channel to target as an old server would, and returns the device's rejection, if any.
func (d *deviceSSH) openRport(target string) error {
	ch, reqs, err := d.server.OpenChannel("rport", []byte(target))
	if err != nil {
		return err
	}
	go ssh.DiscardRequests(reqs)
	return ch.Close()
}

func rejectionMessage(t *testing.T, err error) (ssh.RejectionReason, string) {
	t.Helper()
	var oce *ssh.OpenChannelError
	require.True(t, errors.As(err, &oce), "not a rejection: %v", err)
	return oce.Reason, oce.Message
}

func TestConnectionsConfigDecode(t *testing.T) {
	for name, tc := range map[string]struct {
		toml           string
		server, people bool
	}{
		"absent":       {"", true, true},
		"server false": {"[connections]\naccept_from_server = false\n", false, true},
		"people false": {"[connections]\naccept_people = false\n", true, false},
		"both false":   {"[connections]\naccept_from_server = false\naccept_people = false\n", false, false},
		"both true":    {"[connections]\naccept_from_server = true\naccept_people = true\n", true, true},
	} {
		t.Run(name, func(t *testing.T) {
			v := viper.New()
			v.SetConfigType("toml")
			cfg := &clientconfig.Config{}
			require.NoError(t, chshare.DecodeViperConfig(v, cfg, strings.NewReader(tc.toml)))
			assert.Equal(t, tc.server, cfg.Connections.AcceptsServer())
			assert.Equal(t, tc.people, cfg.Connections.AcceptsPeople())
		})
	}
}

func TestRefuseServerChannel(t *testing.T) {
	target := newConnectTarget(t)
	d := newDeviceSSHConfig(t, true, connectionsConfig(false, true))

	reason, msg := rejectionMessage(t, d.openRport(target.addr))
	assert.Equal(t, ssh.Prohibited, reason)
	assert.Equal(t, chshare.RefusedPrefix+" "+chshare.RefuseServer, msg)
	assert.Zero(t, target.conns.Load(), "nothing dialed")

	// a person's connection still works
	person := personKey(t)
	data, _ := json.Marshal(channelRequest(target.addr, person.Fingerprint()))
	ch, results, err := d.openConnect(t, data)
	require.NoError(t, err)
	conn, err := session.Dial(context.Background(), ch, session.DialOptions{Key: person,
		PeerKey: d.client.deviceKey.Fingerprint(), ALPN: session.ALPNPerson, Hello: session.Hello{Target: target.addr}})
	require.NoError(t, err)
	defer conn.Close()
	assert.Equal(t, session.Result{OK: true}, result(t, results))
}

func TestRefusePeopleChannel(t *testing.T) {
	target := newConnectTarget(t)
	d := newDeviceSSHConfig(t, true, connectionsConfig(true, false))

	data, _ := json.Marshal(channelRequest(target.addr, personKey(t).Fingerprint()))
	_, _, err := d.openConnect(t, data)
	reason, msg := rejectionMessage(t, err)
	assert.Equal(t, ssh.Prohibited, reason)
	assert.Equal(t, chshare.RefusedPrefix+" "+chshare.RefusePeople, msg)
	assert.Zero(t, target.conns.Load())

	// the server's channels still work
	require.NoError(t, d.openRport(target.addr))
	assert.Eventually(t, func() bool { return target.conns.Load() == 1 }, 5*time.Second, 10*time.Millisecond)
}

func TestRefuseBothChannels(t *testing.T) {
	target := newConnectTarget(t)
	d := newDeviceSSHConfig(t, true, connectionsConfig(false, false))
	_, msg := rejectionMessage(t, d.openRport(target.addr))
	assert.Equal(t, "procy-refused: server", msg)
	data, _ := json.Marshal(channelRequest(target.addr, personKey(t).Fingerprint()))
	_, _, err := d.openConnect(t, data)
	_, msg = rejectionMessage(t, err)
	assert.Equal(t, "procy-refused: people", msg)
	assert.Zero(t, target.conns.Load())
}

// a person's connection to a device without a key, refusing people: refused for people, not for the key
func TestRefusePeopleBeforeKeyCheck(t *testing.T) {
	d := newDeviceSSHConfig(t, false, connectionsConfig(true, false))
	data, _ := json.Marshal(channelRequest("127.0.0.1:1", "x"))
	_, _, err := d.openConnect(t, data)
	reason, msg := rejectionMessage(t, err)
	assert.Equal(t, ssh.Prohibited, reason)
	assert.Equal(t, "procy-refused: people", msg)
}

func TestDefaultsAcceptBothChannels(t *testing.T) {
	target := newConnectTarget(t)
	d := newDeviceSSHConfig(t, true, &clientconfig.Config{})
	require.NoError(t, d.openRport(target.addr))
	assert.Eventually(t, func() bool { return target.conns.Load() == 1 }, 5*time.Second, 10*time.Millisecond)
}

func newRefusingClient(t *testing.T, cfg *clientconfig.Config) (*Client, *os.File) {
	t.Helper()
	logFile := testLogFile(t)
	cfg.Client.ID = "test-client-id"
	cfg.Logging = clientconfig.LogConfig{LogOutput: logger.LogOutput{File: logFile}, LogLevel: logger.LogLevelInfo}
	cfg.Client.DataDir = t.TempDir()
	c, err := NewClient(&ClientConfigHolder{Config: cfg}, test.NewFileAPIMock())
	require.NoError(t, err)
	c.systemInfo = &system.MockSystemInfo{ReturnHostInfo: &host.InfoStat{OS: "linux"}}
	return c, logFile
}

func TestRefusesInRequest(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg  *clientconfig.Config
		want []string
	}{
		"defaults":     {&clientconfig.Config{}, nil},
		"both true":    {connectionsConfig(true, true), nil},
		"server false": {connectionsConfig(false, true), []string{"server"}},
		"people false": {connectionsConfig(true, false), []string{"people"}},
		"both false":   {connectionsConfig(false, false), []string{"server", "people"}},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := newRefusingClient(t, tc.cfg)
			req, err := c.connectionRequest(context.Background())
			require.NoError(t, err)
			assert.Equal(t, tc.want, req.Refuses)
			b, err := chshare.EncodeConnectionRequest(req)
			require.NoError(t, err)
			assert.Equal(t, tc.want != nil, strings.Contains(string(b), `"Refuses"`))
			assert.NotContains(t, string(b), "accept_from_server", "the request carries no new configuration")
		})
	}
}

func TestRefuseServerDropsRemotes(t *testing.T) {
	remote := &models.Remote{LocalHost: "0.0.0.0", LocalPort: "2000", RemoteHost: "127.0.0.1", RemotePort: "22"}
	cfg := connectionsConfig(false, true)
	cfg.Client.Tunnels = []*models.Remote{remote}
	c, logFile := newRefusingClient(t, cfg)

	for range 2 { // every connect
		req, err := c.connectionRequest(context.Background())
		require.NoError(t, err)
		assert.Empty(t, req.Remotes)
	}
	logged, err := os.ReadFile(logFile.Name())
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(logged), "remotes are ignored: [connections] accept_from_server = false"),
		string(logged))

	// accepting the server, the remotes are sent as before
	cfg = connectionsConfig(true, false)
	cfg.Client.Tunnels = []*models.Remote{remote}
	c, _ = newRefusingClient(t, cfg)
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []*models.Remote{remote}, req.Remotes)
}

func TestRefuseServerCheckTunnel(t *testing.T) {
	payload, _ := json.Marshal(comm.CheckTunnelAllowedRequest{Remote: "127.0.0.1:22"})
	for name, tc := range map[string]struct {
		cfg  *clientconfig.Config
		want bool
	}{
		"defaults":     {&clientconfig.Config{}, true},
		"server false": {connectionsConfig(false, true), false},
		"people false": {connectionsConfig(true, false), true},
	} {
		t.Run(name, func(t *testing.T) {
			c := &Client{
				Logger:       logger.NewLogger("client", logger.LogOutput{File: testLogFile(t)}, logger.LogLevelDebug),
				configHolder: &ClientConfigHolder{Config: tc.cfg},
			}
			res, err := c.checkTunnelAllowed(payload)
			require.NoError(t, err)
			assert.Equal(t, tc.want, res.IsAllowed)
		})
	}
}

// Commands, scripts and file reception are global requests, never channels: a device refusing both still answers
// them (here check_port, the cheapest of them).
func TestCommandsUnaffected(t *testing.T) {
	target := newConnectTarget(t)
	d := newDeviceSSHConfig(t, true, connectionsConfig(false, false))
	payload, _ := json.Marshal(comm.CheckPortRequest{HostPort: target.addr, Timeout: time.Second})
	ok, resp, err := d.server.SendRequest(comm.RequestTypeCheckPort, true, payload)
	require.NoError(t, err)
	require.True(t, ok, string(resp))
	assert.Contains(t, string(resp), `"Open":true`)
}

// Doors are not affected by accept_from_server: a door's exit channel isn't rejected as refused.
func TestRefuseServerLeavesDoors(t *testing.T) {
	d := newDeviceSSHConfig(t, true, connectionsConfig(false, true))
	ch, reqs, err := d.server.OpenChannel(doors.ChannelExit, []byte(`{}`))
	if err == nil {
		go ssh.DiscardRequests(reqs)
		_ = ch.Close()
		return
	}
	_, msg := rejectionMessage(t, err)
	assert.NotContains(t, msg, chshare.RefusedPrefix)
}
