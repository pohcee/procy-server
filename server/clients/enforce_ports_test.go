package clients

import (
	"bufio"
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

// endsWriter keeps the connections the tunnel activity writes.
type endsWriter struct {
	mu    sync.Mutex
	conns []tunnelactivity.Connection
}

func (w *endsWriter) Write(_ context.Context, cs []tunnelactivity.Connection) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.conns = append(w.conns, cs...)
	return nil
}

// ended are the ended connections by key (the last write of each).
func (w *endsWriter) ended() map[string]tunnelactivity.Connection {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := map[string]tunnelactivity.Connection{}
	for _, c := range w.conns {
		if c.EndedAt != nil {
			out[c.Key] = c
		}
	}
	return out
}

// echoConn dials 127.0.0.1:port and checks a line comes back through the tunnel and the echo device.
func echoConn(t *testing.T, port int) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	assertEchoes(t, conn)
	return conn
}

func assertEchoes(t *testing.T, conn net.Conn) {
	t.Helper()
	require.NoError(t, conn.SetDeadline(time.Now().Add(2*time.Second)))
	_, err := conn.Write([]byte("ping\n"))
	require.NoError(t, err)
	line, err := bufio.NewReader(conn).ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "ping\n", line)
}

// assertEnds checks conn is closed by the server within a second.
func assertEnds(t *testing.T, conn net.Conn) {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(time.Second)))
	_, err := conn.Read(make([]byte, 16))
	require.Error(t, err)
	var ne net.Error
	assert.False(t, errors.As(err, &ne) && ne.Timeout(), "ended, not timed out: %v", err)
}

func startTunnels(t *testing.T, env *portsEnv, c *clientdata.Client, remotes ...*models.Remote) []*clienttunnel.Tunnel {
	t.Helper()
	tunnels, err := env.s.StartClientTunnels(c.GetContext(), c, remotes)
	require.NoError(t, err)
	return tunnels
}

func setMode(env *portsEnv, m publicports.Mode) {
	_, _ = env.store.Set(ctxFor(portsOrg), m, "")
}

func TestEnforceClosesDisallowed(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 3)
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	tunnels := startTunnels(t, env, c,
		remoteOn(t, env.pool[0], "", nil),
		remoteOn(t, env.pool[1], "126.0.0.0/7", nil), // too wide, and lets 127.0.0.1 in
		remoteOn(t, env.pool[2], "127.0.0.0/24", nil))
	noList, wide, narrow := echoConn(t, env.pool[0]), echoConn(t, env.pool[1]), echoConn(t, env.pool[2])

	setMode(env, publicports.List)
	closed, err := env.s.EnforcePorts(context.Background(), portsOrg)
	require.NoError(t, err)
	require.Len(t, closed, 2)
	assert.Equal(t, publicports.Closed{ClientID: "c1", ClientName: c.GetName(), TunnelID: tunnels[0].ID, Port: env.pool[0],
		Protocol: "tcp", Why: publicports.WhyNoList, Connections: 1}, closed[0])
	assert.Equal(t, publicports.Closed{ClientID: "c1", ClientName: c.GetName(), TunnelID: tunnels[1].ID, Port: env.pool[1],
		Protocol: "tcp", ACL: "126.0.0.0/7", Why: publicports.WhyTooWide, Connections: 1}, closed[1])
	assertEnds(t, noList)
	assertEnds(t, wide)
	assertEchoes(t, narrow)
	require.Len(t, c.GetTunnels(), 1)
	assert.Equal(t, tunnels[2].ID, c.GetTunnels()[0].ID)
	saved, err := env.s.repo.GetByID(ctxFor(portsOrg), "c1")
	require.NoError(t, err)
	assert.Len(t, saved.GetTunnels(), 1, "the client is saved")
}

func TestEnforceOff(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 3)
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	startTunnels(t, env, c,
		remoteOn(t, env.pool[0], "", nil),
		remoteOn(t, env.pool[1], "127.0.0.0/24", nil),
		remoteOn(t, env.pool[2], "192.0.2.0/24", func(r *models.Remote) { r.Protocol = models.ProtocolUDP }))
	conn := echoConn(t, env.pool[1])

	setMode(env, publicports.Off)
	closed, err := env.s.EnforcePorts(context.Background(), portsOrg)
	require.NoError(t, err)
	assert.Len(t, closed, 3)
	assertEnds(t, conn)
	assert.Empty(t, c.GetTunnels())
	assert.True(t, portFree(env.pool[0]))
	assert.True(t, portFree(env.pool[1]))
	assert.Eventually(t, func() bool { return udpFree(env.pool[2]) }, time.Second, 10*time.Millisecond)
}

func TestEnforceRecords(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 2)
	w := &endsWriter{}
	rec := tunnelactivity.New(tunnelactivity.Options{Writer: w})
	env.s.SetTunnelActivity(rec)
	type audit struct{ client, tunnel string }
	var audits []audit
	env.s.SetPortsClosed(func(_ context.Context, c *clientdata.Client, cl publicports.Closed) {
		audits = append(audits, audit{c.GetID(), cl.TunnelID})
	})
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	tunnels := startTunnels(t, env, c, remoteOn(t, env.pool[0], "", nil), remoteOn(t, env.pool[1], "", nil))
	c1, c2 := echoConn(t, env.pool[0]), echoConn(t, env.pool[0])
	_ = echoConn(t, env.pool[1])
	_ = c2

	setMode(env, publicports.Off)
	_, err := env.s.EnforcePorts(context.Background(), portsOrg)
	require.NoError(t, err)
	assertEnds(t, c1)
	rec.Flush(context.Background(), true)

	ended := w.ended()
	require.Len(t, ended, 3, "one end per cut connection")
	for _, e := range ended {
		assert.Equal(t, tunnelactivity.StatusAllowed, e.Status)
		assert.Equal(t, "public_ports", e.Reason)
		assert.Positive(t, e.BytesToDevice)
		assert.Positive(t, e.BytesToUser)
	}
	assert.ElementsMatch(t, []audit{{"c1", tunnels[0].ID}, {"c1", tunnels[1].ID}}, audits, "one audit entry per tunnel")
}

func TestEnforceStoreDown(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 1)
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	startTunnels(t, env, c, remoteOn(t, env.pool[0], "", nil))
	conn := echoConn(t, env.pool[0])

	setMode(env, publicports.Off)
	env.store.setErr(errors.New("database down"))
	closed, err := env.s.EnforcePorts(context.Background(), portsOrg)
	require.Error(t, err)
	assert.Empty(t, closed)
	assert.Len(t, c.GetTunnels(), 1, "nothing closes")
	assertEchoes(t, conn)
}

func TestStartupSweep(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 1)
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	startTunnels(t, env, c, remoteOn(t, env.pool[0], "", nil))

	// the server restarts with [public_ports] max = "off"; the tenant is still stored open
	restarted := publicports.NewPolicy(env.store, publicports.Off, testLog)
	env.s.SetPublicPorts(restarted)
	publicports.NewEnforcer(restarted, env.s, testLog).EnforceAll(context.Background())
	assert.Empty(t, c.GetTunnels())
	assert.True(t, portFree(env.pool[0]))
}

func TestEnforceRace(t *testing.T) {
	n := 1000
	if testing.Short() {
		n = 100
	}
	env := newPortsEnv(t, publicports.Open, 1)
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	// between its check and its start, a tunnel waits a little, so that a change can come in that moment
	checked := make(chan struct{}, 1)
	env.s.afterPortsCheck = func() {
		checked <- struct{}{}
		time.Sleep(time.Duration(rand.IntN(2000)) * time.Microsecond)
	}
	for i := 0; i < n; i++ {
		setMode(env, publicports.Open)
		env.policy.Forget("")
		_, _ = env.policy.Effective(context.Background(), portsOrg) // cached open, as on a busy node

		var wg sync.WaitGroup
		wg.Add(2)
		started := make(chan struct{})
		var startErr error
		go func() {
			defer wg.Done()
			defer close(started)
			_, startErr = env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{remoteOn(t, env.pool[0], "", nil)})
		}()
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				// the change comes after the check; a start that ends before (its error is reported below) doesn't
				// leave this waiting
				select {
				case <-checked:
				case <-started:
				}
			}
			setMode(env, publicports.Off)
			env.policy.Forget(portsOrg) // what the change feed does first
			_, err := env.s.EnforcePorts(context.Background(), portsOrg)
			assert.NoError(t, err)
		}()
		wg.Wait()
		select {
		case <-checked:
		default:
		}
		if startErr != nil {
			require.True(t, isRefusal(startErr), "iteration %d: only the public ports refuse the tunnel: %v", i, startErr)
		}
		require.Empty(t, c.GetTunnels(), "iteration %d: a tunnel was left open", i)
		require.Eventually(t, func() bool { return portFree(env.pool[0]) }, time.Second, 10*time.Millisecond, "iteration %d", i)
	}
}

// A device that connects for the first time is in the repository only once its tunnels listen: a lowering enforced
// in that moment doesn't see it, so the connect itself checks again once the device is saved.
func TestEnforceNewDeviceBeforeSave(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 2)
	var closedAtLowering []publicports.Closed
	env.s.beforeConnectSave = func() {
		setMode(env, publicports.List)
		env.policy.Forget(portsOrg) // what the change feed does first
		closed, err := env.s.EnforcePorts(context.Background(), portsOrg)
		assert.NoError(t, err)
		closedAtLowering = closed
	}
	type audit struct{ client, why string }
	var audits []audit
	env.s.SetPortsClosed(func(_ context.Context, c *clientdata.Client, cl publicports.Closed) {
		audits = append(audits, audit{c.GetID(), cl.Why})
	})
	c, logs := startOwn(t, env, "c1", "0.9.14", []*models.Remote{
		remoteOn(t, env.pool[0], "", nil),
		remoteOn(t, env.pool[1], "127.0.0.0/24", nil),
	})

	assert.Empty(t, closedAtLowering, "the enforcement didn't see the device yet")
	assert.True(t, c.IsConnected(), "the device still connects")
	require.Len(t, c.GetTunnels(), 1, "only what the new mode allows is left")
	assert.Equal(t, strconv.Itoa(env.pool[1]), c.GetTunnels()[0].LocalPort)
	assert.Eventually(t, func() bool { return portFree(env.pool[0]) }, time.Second, 10*time.Millisecond)
	assert.False(t, portFree(env.pool[1]))
	assert.Equal(t, []audit{{"c1", publicports.WhyNoList}}, audits, "audited as an enforcement")
	assert.Contains(t, logs(), "no longer allow it")
	saved, err := env.s.repo.GetByID(ctxFor(portsOrg), "c1")
	require.NoError(t, err)
	require.NotNil(t, saved)
	assert.Len(t, saved.GetTunnels(), 1, "saved without the closed tunnel")
}

// New devices connect while the setting is lowered: whichever comes first, no port is left open.
func TestEnforceNewDeviceRace(t *testing.T) {
	n := 300
	if testing.Short() {
		n = 50
	}
	env := newPortsEnv(t, publicports.Open, 1)
	checked := make(chan struct{}, 1)
	env.s.afterPortsCheck = func() {
		select {
		case checked <- struct{}{}:
		default:
		}
	}
	env.s.beforeConnectSave = func() {
		time.Sleep(time.Duration(rand.IntN(1000)) * time.Microsecond)
	}
	for i := 0; i < n; i++ {
		setMode(env, publicports.Open)
		env.policy.Forget("")
		_, _ = env.policy.Effective(context.Background(), portsOrg)

		id := "race-" + strconv.Itoa(i)
		var c *clientdata.Client
		var connectErr error
		var wg sync.WaitGroup
		wg.Add(2)
		connected := make(chan struct{})
		go func() {
			defer wg.Done()
			defer close(connected)
			connMock := test.NewConnMock()
			connMock.ReturnOk = true
			connMock.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
			c, connectErr = env.s.StartClient(ctxFor(portsOrg), id+"-auth", id, echoDevice{connMock}, "", false,
				&chshare.ConnectionRequest{Name: id, Version: "0.9.14", Remotes: []*models.Remote{remoteOn(t, env.pool[0], "", nil)}}, testLog)
		}()
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				// the change comes once the tunnel is allowed, before or after the save; a connect that ends before
				// (its error is reported below) doesn't leave this waiting
				select {
				case <-checked:
				case <-connected:
				}
			} else {
				time.Sleep(time.Duration(rand.IntN(1500)) * time.Microsecond)
			}
			setMode(env, publicports.Off)
			env.policy.Forget(portsOrg)
			_, err := env.s.EnforcePorts(context.Background(), portsOrg)
			assert.NoError(t, err)
		}()
		wg.Wait()
		select {
		case <-checked:
		default:
		}
		require.NoError(t, connectErr, "iteration %d: the device connects", i)
		require.Empty(t, c.GetTunnels(), "iteration %d: a tunnel was left open", i)
		require.Eventually(t, func() bool { return portFree(env.pool[0]) }, time.Second, 10*time.Millisecond, "iteration %d", i)
	}
}

// A lowering whose enforcement can't read the setting closes the tunnels once the setting can be read.
func TestEnforceRetriedAfterStoreDown(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 1)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	env.s.PortsEnforcer().SetLifetime(ctx)
	env.s.PortsEnforcer().SetRetryBackoff(5*time.Millisecond, 20*time.Millisecond)
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	startTunnels(t, env, c, remoteOn(t, env.pool[0], "", nil))
	conn := echoConn(t, env.pool[0])

	setMode(env, publicports.Off)
	env.store.setErr(errors.New("database down"))
	_, err := env.s.EnforcePorts(context.Background(), portsOrg)
	require.Error(t, err)
	assertEchoes(t, conn)

	env.store.setErr(nil)
	assert.Eventually(t, func() bool { return len(c.GetTunnels()) == 0 }, 2*time.Second, 5*time.Millisecond)
	assertEnds(t, conn)
	assert.Eventually(t, func() bool { return portFree(env.pool[0]) }, time.Second, 10*time.Millisecond)
}
