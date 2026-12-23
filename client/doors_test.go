package chclient

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	clientdoors "github.com/pohcee/procy-server/client/doors"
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

const (
	doorsTestKeyA = "SHA256:AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE"
	doorsTestKeyB = "SHA256:AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI"
)

func testDoorsConfig(enabled bool) clientconfig.DoorsConfig {
	return clientconfig.DoorsConfig{
		Enabled: enabled,
		Entry:   []clientconfig.DoorEntry{{Listen: "192.0.2.20:11112", Target: "127.0.0.1:11112", ExitKey: doorsTestKeyA}},
		Exit:    []clientconfig.DoorExit{{Target: "127.0.0.1:104", EntryKeys: []string{doorsTestKeyB}}},
	}
}

// doorsClient is a client with dataDir and d, logging to a file that the test reads.
func doorsClient(t *testing.T, dataDir string, d clientconfig.DoorsConfig) (*Client, func() string) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "client.log")
	f, err := os.Create(logPath)
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	config := &ClientConfigHolder{Config: &clientconfig.Config{
		Client:  clientconfig.ClientConfig{ID: "id", Name: "name", DataDir: dataDir},
		Logging: clientconfig.LogConfig{LogOutput: logger.LogOutput{File: f}, LogLevel: logger.LogLevelInfo},
		Doors:   d,
	}}
	c, err := NewClient(config, test.NewFileAPIMock())
	require.NoError(t, err)
	e := errors.New("test error")
	c.systemInfo = &system.MockSystemInfo{ReturnGoArch: "test-arch", ReturnHostnameError: e, ReturnUnameError: e,
		ReturnHostInfoError: e, ReturnInterfaceAddrsError: e, ReturnCPUInfoError: e, ReturnMemoryError: e}
	return c, func() string {
		b, err := os.ReadFile(logPath)
		require.NoError(t, err)
		return string(b)
	}
}

func TestDoorsVersionReported(t *testing.T) {
	c, _ := doorsClient(t, t.TempDir(), testDoorsConfig(true))
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, doors.VersionFailover, req.DoorsVersion)

	c, _ = doorsClient(t, t.TempDir(), testDoorsConfig(false))
	req, err = c.connectionRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, req.DoorsVersion)

	dir := t.TempDir()
	path := filepath.Join(dir, DeviceKeyFile)
	require.NoError(t, os.WriteFile(path, []byte("garbage"), 0o600))
	c, log := doorsClient(t, dir, testDoorsConfig(true))
	req, err = c.connectionRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, req.DoorsVersion)
	var doorsLine string
	for _, l := range strings.Split(log(), "\n") {
		if strings.Contains(l, "Tunnels between devices are off") {
			doorsLine = l
		}
	}
	assert.Contains(t, doorsLine, path, log())
}

// A mistake in [doors] doesn't stop the client: it runs without doors, logs why, and reports why to the server.
func TestDoorsConfigInvalidAtStart(t *testing.T) {
	c, log := doorsClient(t, t.TempDir(), clientconfig.DoorsConfig{Error: "doors.entry[0].sources: 0.0.0.0/0"})
	assert.Nil(t, c.doors)
	assert.Contains(t, log(), "Tunnels between devices are off: the [doors] settings can't be used: doors.entry[0].sources: 0.0.0.0/0")
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, req.DoorsVersion)
	b, err := chshare.EncodeConnectionRequest(req)
	require.NoError(t, err)
	assert.Contains(t, string(b), "doors.entry[0].sources: 0.0.0.0/0")
}

func TestDoorsConfigSentWithoutKey(t *testing.T) {
	c, _ := doorsClient(t, t.TempDir(), testDoorsConfig(true))
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	b, err := chshare.EncodeConnectionRequest(req)
	require.NoError(t, err)
	assert.Contains(t, string(b), doorsTestKeyA)
	assert.Contains(t, string(b), doorsTestKeyB)
	assert.Contains(t, string(b), c.deviceKey.Fingerprint())
	assert.NotContains(t, string(b), "PRIVATE KEY")
}

// A client without [doors] reports no doors at all.
func TestNoDoorsNotReported(t *testing.T) {
	c, _ := doorsClient(t, t.TempDir(), clientconfig.DoorsConfig{})
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	b, err := chshare.EncodeConnectionRequest(req)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "DoorsVersion")
	assert.NotContains(t, string(b), `"doors"`)
}

// doorsSSH is a client's request and channel handlers on one end of an SSH connection; the test is the server on
// the other, and gets the channels the client opens.
type doorsSSH struct {
	server   ssh.Conn
	client   ssh.Conn
	opened   chan ssh.NewChannel
	clientUp *Client
}

func newDoorsSSH(t *testing.T, c *Client) *doorsSSH {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(hostPriv)
	require.NoError(t, err)
	serverConf := &ssh.ServerConfig{NoClientAuth: true}
	serverConf.AddHostKey(signer)
	d := &doorsSSH{opened: make(chan ssh.NewChannel, 16), clientUp: c}
	srvErr := make(chan error, 1)
	go func() {
		nc, err := l.Accept()
		if err != nil {
			srvErr <- err
			return
		}
		conn, chans, reqs, err := ssh.NewServerConn(nc, serverConf)
		if err == nil {
			d.server = conn
			go ssh.DiscardRequests(reqs)
			go func() {
				for ch := range chans {
					d.opened <- ch
				}
			}()
		}
		srvErr <- err
	}()
	nc, err := net.Dial("tcp", l.Addr().String())
	require.NoError(t, err)
	cconn, chans, reqs, err := ssh.NewClientConn(nc, "", &ssh.ClientConfig{User: "u",
		HostKeyCallback: ssh.InsecureIgnoreHostKey()}) // #nosec G106 -- test
	require.NoError(t, err)
	d.client = cconn
	go c.handleSSHRequests(context.Background(), &sshClientConnection{Connection: cconn, Channels: chans, Requests: reqs})
	go c.connectStreams(chans)
	require.NoError(t, <-srvErr)
	t.Cleanup(func() {
		d.server.Close()
		cconn.Close()
		if c.doors != nil {
			c.doors.Disconnected(cconn)
		}
	})
	return d
}

func (d *doorsSSH) request(t *testing.T, name string, v any) (bool, []byte) {
	t.Helper()
	payload, err := json.Marshal(v)
	require.NoError(t, err)
	ok, reply, err := d.server.SendRequest(name, true, payload)
	require.NoError(t, err)
	return ok, reply
}

func entryDoorsConfig(t *testing.T) (clientconfig.DoorsConfig, doors.Definition) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	listen := l.Addr().String()
	require.NoError(t, l.Close())
	cfg := clientconfig.DoorsConfig{Enabled: true, Entry: []clientconfig.DoorEntry{
		{Listen: listen, Target: "127.0.0.1:11112", ExitKey: doorsTestKeyA}}}
	return cfg, doors.Definition{ID: "d1", Name: "erp", Listen: listen, Target: "127.0.0.1:11112",
		Sources: []string{"127.0.0.1"}}
}

func TestPutDoorsWired(t *testing.T) {
	cfg, def := entryDoorsConfig(t)
	c, _ := doorsClient(t, t.TempDir(), cfg)
	d := newDoorsSSH(t, c)
	ok, _ := d.request(t, comm.RequestTypePutCapabilities, models.Capabilities{DoorsVersion: doors.Version})
	require.True(t, ok)
	ok, reply := d.request(t, doors.PutRequestType, doors.Put{Doors: []doors.Definition{def}})
	require.True(t, ok, string(reply))
	var r doors.PutReply
	require.NoError(t, json.Unmarshal(reply, &r))
	assert.Equal(t, doors.PutReply{Doors: []doors.Status{{ID: "d1", State: doors.StateListening}}}, r)

	lan, err := net.Dial("tcp", def.Listen)
	require.NoError(t, err)
	defer lan.Close()
	select {
	case ch := <-d.opened:
		assert.Equal(t, doors.ChannelEntry, ch.ChannelType())
		var o doors.EntryOpen
		require.NoError(t, json.Unmarshal(ch.ExtraData(), &o))
		assert.Equal(t, "d1", o.DoorID)
		require.NoError(t, ch.Reject(ssh.ConnectionFailed, "test"))
	case <-time.After(5 * time.Second):
		t.Fatal("no procy-door channel")
	}
	require.NoError(t, lan.SetReadDeadline(time.Now().Add(5*time.Second)))
	_, err = lan.Read(make([]byte, 1))
	assert.Error(t, err)
}

// Without DoorsVersion in the capabilities, nothing listens and put_doors is refused.
func TestPutDoorsOldServer(t *testing.T) {
	cfg, def := entryDoorsConfig(t)
	c, log := doorsClient(t, t.TempDir(), cfg)
	d := newDoorsSSH(t, c)
	ok, _ := d.request(t, comm.RequestTypePutCapabilities, models.Capabilities{MonitoringVersion: 0})
	require.True(t, ok)
	ok, _ = d.request(t, doors.PutRequestType, doors.Put{Doors: []doors.Definition{def}})
	assert.False(t, ok)
	_, err := net.DialTimeout("tcp", def.Listen, time.Second)
	assert.Error(t, err)
	assert.Contains(t, log(), "doesn't support them")
}

// A client without [doors] answers put_doors as any unknown request, as before.
func TestPutDoorsWithoutDoors(t *testing.T) {
	_, def := entryDoorsConfig(t)
	c, _ := doorsClient(t, t.TempDir(), clientconfig.DoorsConfig{})
	d := newDoorsSSH(t, c)
	ok, _ := d.request(t, comm.RequestTypePutCapabilities, models.Capabilities{DoorsVersion: doors.Version})
	require.True(t, ok)
	ok, reply := d.request(t, doors.PutRequestType, doors.Put{Doors: []doors.Definition{def}})
	assert.False(t, ok)
	assert.Equal(t, "unknown request", string(reply))
	_, err := net.DialTimeout("tcp", def.Listen, time.Second)
	assert.Error(t, err)
}

// exitClient is a client with an exit entry for target that trusts entryKey, and tunnel_allowed.
func exitClient(t *testing.T, target string, entryKey session.Key, tunnelAllowed ...string) (*Client, *doorsSSH) {
	t.Helper()
	cfg := clientconfig.DoorsConfig{Enabled: true, Exit: []clientconfig.DoorExit{
		{Target: target, EntryKeys: []string{entryKey.Fingerprint()}}}}
	c, _ := doorsClient(t, t.TempDir(), cfg)
	c.configHolder.Client.TunnelAllowed = tunnelAllowed
	return c, newDoorsSSH(t, c)
}

func exitOpenData(t *testing.T) []byte {
	t.Helper()
	b, err := json.Marshal(doors.ExitOpen{V: doors.Version, DoorID: "d1", EntryName: "warehouse-gateway", ConnectionID: "c1"})
	require.NoError(t, err)
	return b
}

func doorThrough(t *testing.T, d *doorsSSH, entryKey session.Key, target string) (session.Conn, error) {
	t.Helper()
	return doorThroughALPN(t, d, entryKey, target, session.ALPNDoor)
}

func TestExitIgnoresTunnelAllowed(t *testing.T) {
	target := newConnectTarget(t)
	entryKey := personKey(t)
	_, d := exitClient(t, target.addr, entryKey, "192.0.2.1")

	conn, err := doorThrough(t, d, entryKey, target.addr)
	require.NoError(t, err)
	_, err = conn.Write([]byte("ping"))
	require.NoError(t, err)
	require.NoError(t, conn.CloseWrite())
	got, err := io.ReadAll(conn)
	require.NoError(t, err)
	assert.Equal(t, "ping", string(got))
	conn.Close()

	_, _, err = d.server.OpenChannel("rport", []byte(target.addr))
	assert.Equal(t, ssh.Prohibited, rejection(t, err), "tunnel_allowed no longer applies to tunnels")
	assert.Equal(t, int32(1), target.conns.Load())
}

func TestExitDoorsOff(t *testing.T) {
	target := newConnectTarget(t)
	c, _ := doorsClient(t, t.TempDir(), clientconfig.DoorsConfig{})
	d := newDoorsSSH(t, c)
	for _, data := range [][]byte{exitOpenData(t), []byte(target.addr)} {
		_, _, err := d.server.OpenChannel(doors.ChannelExit, data)
		assert.Equal(t, ssh.UnknownChannelType, rejection(t, err))
	}
	assert.Equal(t, int32(0), target.conns.Load())
}

func TestExitChannelIsNeverAnAddressClient(t *testing.T) {
	target := newConnectTarget(t)
	entryKey := personKey(t)
	_, d := exitClient(t, target.addr, entryKey)
	_, _, err := d.server.OpenChannel(doors.ChannelExit, []byte(target.addr))
	assert.Equal(t, ssh.ConnectionFailed, rejection(t, err))
	assert.Equal(t, int32(0), target.conns.Load())
}

// With doors on, tunnels and people's connections are as before.
func TestRportChannelUnchangedWithDoors(t *testing.T) {
	target := newConnectTarget(t)
	_, d := exitClient(t, target.addr, personKey(t))
	ch, reqs, err := d.server.OpenChannel("rport", []byte(target.addr))
	require.NoError(t, err)
	go ssh.DiscardRequests(reqs)
	_, err = ch.Write([]byte("ping"))
	require.NoError(t, err)
	got := make([]byte, 4)
	_, err = io.ReadFull(ch, got)
	require.NoError(t, err)
	assert.Equal(t, "ping", string(got))
	ch.Close()
}

func TestConnectChannelUnchangedWithDoors(t *testing.T) {
	target := newConnectTarget(t)
	entryKey := personKey(t)
	c, d := exitClient(t, target.addr, entryKey)
	// a door's key and ALPN on a person's channel: refused before TLS as in step 1
	data, err := json.Marshal(session.ChannelRequest{V: session.Version, ALPN: session.ALPNDoor, Person: "jason",
		PersonKey: entryKey.Fingerprint(), Target: target.addr, ConnectionID: "c1"})
	require.NoError(t, err)
	_, _, err = d.server.OpenChannel(session.ChannelType, data)
	assert.Equal(t, ssh.ConnectionFailed, rejection(t, err))

	// a person's connection still works
	data, err = json.Marshal(channelRequest(target.addr, entryKey.Fingerprint()))
	require.NoError(t, err)
	ch, reqs, err := d.server.OpenChannel(session.ChannelType, data)
	require.NoError(t, err)
	go ssh.DiscardRequests(reqs)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := session.Dial(ctx, ch, session.DialOptions{Key: entryKey, PeerKey: c.deviceKey.Fingerprint(),
		ALPN: session.ALPNPerson, Hello: session.Hello{Target: target.addr}})
	require.NoError(t, err)
	conn.Close()
	// and a person's ALPN on a door's channel fails the handshake
	_, err = doorThroughALPN(t, d, entryKey, target.addr, session.ALPNPerson)
	assert.Error(t, err)
	assert.Equal(t, int32(1), target.conns.Load())
}

func doorThroughALPN(t *testing.T, d *doorsSSH, key session.Key, target, alpn string) (session.Conn, error) {
	t.Helper()
	ch, reqs, err := d.server.OpenChannel(doors.ChannelExit, exitOpenData(t))
	if err != nil {
		return nil, err
	}
	go ssh.DiscardRequests(reqs)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return session.Dial(ctx, ch, session.DialOptions{Key: key, PeerKey: d.clientUp.deviceKey.Fingerprint(),
		ALPN: alpn, Hello: session.Hello{Target: target}})
}

// On a stop, Run removes the health file before it returns, so a health check fails at once instead of passing until the
// file is too old (the process may end before a goroutine would remove it).
func TestRunRemovesTheHealthFile(t *testing.T) {
	dir := t.TempDir()
	c, _ := doorsClient(t, dir, testDoorsConfig(true))
	c.configHolder.Client.Server = "127.0.0.1:1"
	c.configHolder.Connection.MaxRetryCount = -1 // keeps trying until the stop
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	path := filepath.Join(dir, clientdoors.HealthFile)
	require.Eventually(t, func() bool { _, err := os.Stat(path); return err == nil }, 5*time.Second, 10*time.Millisecond)
	cancel()
	assert.ErrorIs(t, <-done, context.Canceled)
	_, err := os.Stat(path)
	assert.ErrorIs(t, err, os.ErrNotExist)
}

// As an OS service the client is stopped by Close, without its context ending: the health file must go too.
func TestCloseRemovesTheHealthFile(t *testing.T) {
	dir := t.TempDir()
	c, _ := doorsClient(t, dir, testDoorsConfig(true))
	c.configHolder.Client.Server = "127.0.0.1:1"
	require.NoError(t, c.Start(context.Background()))
	path := filepath.Join(dir, clientdoors.HealthFile)
	require.Eventually(t, func() bool { _, err := os.Stat(path); return err == nil }, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, c.Close())
	_, err := os.Stat(path)
	assert.ErrorIs(t, err, os.ErrNotExist)
}
