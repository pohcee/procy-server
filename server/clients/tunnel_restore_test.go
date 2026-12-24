package clients

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/publicports"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

// deviceStore is the client store of a process that doesn't load the clients (a device process): GetAll returns
// none, Get the stored client, as it went through the store's JSON.
type deviceStore struct {
	mu     sync.Mutex
	stored *clientdata.Client
	err    error
	saves  atomic.Int32
}

func (s *deviceStore) GetAll(context.Context, *logger.Logger) ([]*clientdata.Client, error) {
	return nil, nil
}
func (s *deviceStore) Save(context.Context, *clientdata.Client) error       { s.saves.Add(1); return nil }
func (s *deviceStore) DeleteObsolete(context.Context, *logger.Logger) error { return nil }
func (s *deviceStore) Delete(context.Context, string, *logger.Logger) error { return nil }
func (s *deviceStore) Close() error                                         { return nil }
func (s *deviceStore) Get(_ context.Context, id string, l *logger.Logger) (*clientdata.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	if s.stored == nil || s.stored.GetID() != id {
		return nil, nil
	}
	enc, err := EncodeStoredClient(s.stored)
	if err != nil {
		return nil, err
	}
	return DecodeStoredClient(enc, l)
}

// restoreEnv is newPortsEnv on a deviceStore holding stored.
func restoreEnv(t *testing.T, mode publicports.Mode, nPorts int, stored *clientdata.Client) (*portsEnv, *deviceStore) {
	t.Helper()
	env := newPortsEnv(t, mode, nPorts)
	store := &deviceStore{stored: stored}
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, store, testLog)
	return env, store
}

// storedClient is client c1 as another process stored it: disconnected at disconnected (nil: stored connected).
func storedClient(disconnected *time.Time, tunnels ...*clienttunnel.Tunnel) *clientdata.Client {
	return &clientdata.Client{ID: "c1", ClientAuthID: "c1-auth", Name: "c1", DisconnectedAt: disconnected, Tunnels: tunnels}
}

// apiTunnel is a tunnel opened through the API on port, as stored: the server chose the port.
func apiTunnel(t *testing.T, id string, port int, created time.Time, mod func(r *models.Remote)) *clienttunnel.Tunnel {
	t.Helper()
	r := remoteOn(t, port, "", func(r *models.Remote) {
		r.LocalHost, r.LocalPortRandom, r.Owner = models.ZeroHost, true, "alice"
		if mod != nil {
			mod(r)
		}
	})
	return &clienttunnel.Tunnel{ID: id, Remote: *r, CreatedAt: created}
}

// usedAt sets the last activity the store has of t.
func usedAt(t *clienttunnel.Tunnel, at time.Time) *clienttunnel.Tunnel {
	t.LastActivityAt = &at
	return t
}

// startWith connects c1 to env with version and the tunnel_allowed answer allowed.
func startWith(t *testing.T, env *portsEnv, version string, allowed bool) (*clientdata.Client, func() string) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "client.log")
	f, err := os.Create(logPath)
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	clog := logger.NewLogger("client", logger.LogOutput{File: f}, logger.LogLevelInfo)
	connMock := test.NewConnMock()
	connMock.ReturnOk = true
	connMock.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
	connMock.ReturnResponsePayload = []byte(`{"IsAllowed":` + strconv.FormatBool(allowed) + `}`)
	c, err := env.s.StartClient(ctxFor(portsOrg), "c1-auth", "c1", echoDevice{connMock}, "", false,
		&chshare.ConnectionRequest{Name: "c1", Version: version}, clog)
	require.NoError(t, err, "the connect never fails because of a tunnel of the previous session")
	closeAll(t, env.s, c)
	return c, func() string {
		b, err := os.ReadFile(logPath)
		require.NoError(t, err)
		return string(b)
	}
}

// A process that never held the client (a device process after its restart) starts the tunnels of the stored client
// again: the same id, port, IP list, owner, options and creation time; a new tunnel gets a new id (#96).
func TestRestoreFromTheStoredClient(t *testing.T) {
	away := time.Now().Add(-time.Minute)
	created := time.Now().Add(-time.Hour).Truncate(time.Second)
	scheme := "ssh"
	stored := storedClient(&away, usedAt(apiTunnel(t, "7", 0, created, nil), time.Now().Add(-time.Minute)))
	env, _ := restoreEnv(t, publicports.Open, 2, stored)
	stored.Tunnels[0].Remote = *remoteOn(t, env.pool[0], "127.0.0.1", func(r *models.Remote) {
		r.LocalHost, r.LocalPortRandom, r.Owner = models.ZeroHost, true, "alice"
		r.Name, r.Scheme, r.AutoClose, r.IdleTimeoutMinutes = "web", &scheme, 2*time.Hour, 5
	})

	c, logs := startWith(t, env, "0.9.14", true)
	tunnels := c.GetTunnels()
	require.Len(t, tunnels, 1, logs())
	got := tunnels[0]
	assert.Equal(t, "7", got.ID)
	assert.Equal(t, strconv.Itoa(env.pool[0]), got.LocalPort, "the same port")
	assert.True(t, got.LocalPortRandom)
	require.NotNil(t, got.ACL)
	assert.Equal(t, "127.0.0.1", *got.ACL)
	assert.Equal(t, "alice", got.Owner)
	assert.Equal(t, "web", got.Name)
	assert.Equal(t, "ssh", *got.Scheme)
	assert.Equal(t, 2*time.Hour, got.AutoClose)
	assert.Equal(t, 5, got.IdleTimeoutMinutes)
	assert.True(t, created.Equal(got.CreatedAt), "opened then: %s", got.CreatedAt)
	assert.Equal(t, portsOrg, got.Tenant, "the organization it is open in")
	assert.False(t, portFree(env.pool[0]))

	opens := env.opens.all()
	require.Len(t, opens, 1)
	assert.Equal(t, portuse.OpenedByStored, opens[0].OpenedBy)

	// a connection from an address the list doesn't allow is refused: the list is in force
	addrs, err := net.InterfaceAddrs()
	require.NoError(t, err)
	for _, a := range addrs {
		ip, _, _ := net.ParseCIDR(a.String())
		if ip == nil || ip.IsLoopback() || ip.To4() == nil {
			continue
		}
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(ip.String(), got.LocalPort), time.Second)
		if err == nil {
			_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			_, _ = conn.Write([]byte("x"))
			_, rerr := conn.Read(make([]byte, 1))
			assert.Error(t, rerr, "refused from %s", ip)
			conn.Close()
		}
		break
	}

	more, err := env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{remoteOn(t, env.pool[1], "", nil)})
	require.NoError(t, err)
	assert.Equal(t, "8", more[0].ID, "a new tunnel doesn't take an id of the previous session")
}

// What must not come back doesn't, and says why; the connect goes on.
func TestRestoreDropsWhatMustNotComeBack(t *testing.T) {
	away := time.Now().Add(-10 * time.Minute)
	long := time.Now().Add(-3 * time.Hour)
	env, _ := restoreEnv(t, publicports.Open, 7, nil)
	p := env.pool
	elsewhere := apiTunnel(t, "7", p[6], long, nil)
	elsewhere.Tenant = "org-other"
	stored := storedClient(&away,
		apiTunnel(t, "1", p[0], long, func(r *models.Remote) { r.AutoClose = 2 * time.Hour }),
		apiTunnel(t, "2", p[1], time.Time{}, func(r *models.Remote) { r.AutoClose = 2 * time.Hour }),
		apiTunnel(t, "3", p[2], long, func(r *models.Remote) { r.IdleTimeoutMinutes = 5 }),
		apiTunnel(t, "4", p[3], long, func(r *models.Remote) { r.HTTPProxy, r.AuthUser, r.AuthPassword = true, "u", "p" }),
		apiTunnel(t, "5", p[4], long, func(r *models.Remote) { r.AuthUser = "u" }),
		apiTunnel(t, "6", p[5], long, func(r *models.Remote) { bad := "not-an-ip"; r.ACL = &bad }),
		elsewhere,
	)
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)

	c, logs := startWith(t, env, "0.6.0", true)
	assert.True(t, c.IsConnected())
	assert.Empty(t, c.GetTunnels())
	out := logs()
	for id, why := range map[string]string{
		"1": "its auto-close time passed",
		"2": "its auto-close time can't be told",
		"3": "its idle timeout passed",
		"4": "the HTTPS proxy is off on this server",
		"5": "its basic auth is incomplete",
		"6": "its IP list can't be read",
		"7": "it was opened in another organization",
	} {
		assert.Contains(t, out, "tunnel "+id+" (127.0.0.1:22) is not started again: "+why)
	}
	for _, port := range p {
		assert.True(t, portFree(port))
	}
}

// A tunnel started again keeps the end time it was opened with, and its idle timeout counts from its last activity.
func TestRestoreKeepsTheEndTimes(t *testing.T) {
	away := time.Now().Add(-time.Minute + 1500*time.Millisecond) // idle for 1 minute in 1.5 s
	env, _ := restoreEnv(t, publicports.Open, 2, nil)
	stored := storedClient(&away,
		apiTunnel(t, "1", env.pool[0], time.Now().Add(-time.Hour+1500*time.Millisecond), func(r *models.Remote) { r.AutoClose = time.Hour }),
		usedAt(apiTunnel(t, "2", env.pool[1], time.Now().Add(-time.Hour), func(r *models.Remote) { r.IdleTimeoutMinutes = 1 }), away),
	)
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)

	c, logs := startWith(t, env, "0.6.0", true)
	require.Len(t, c.GetTunnels(), 2, logs())
	assert.Eventually(t, func() bool { return len(c.GetTunnels()) == 0 }, 10*time.Second, 50*time.Millisecond,
		"both close within seconds, not an hour or a minute later")
	assert.Eventually(t, func() bool { return portFree(env.pool[0]) && portFree(env.pool[1]) }, 5*time.Second, 50*time.Millisecond)
}

// A connection through a tunnel started again keeps it open past its idle timeout counted from its last activity.
func TestRestoreIdleTimeoutAfterAConnection(t *testing.T) {
	away := time.Now().Add(-time.Minute + 1500*time.Millisecond)
	env, _ := restoreEnv(t, publicports.Open, 1, nil)
	stored := storedClient(&away, usedAt(apiTunnel(t, "1", env.pool[0], time.Now().Add(-time.Hour), func(r *models.Remote) { r.IdleTimeoutMinutes = 1 }), away))
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)

	c, logs := startWith(t, env, "0.6.0", true)
	require.Len(t, c.GetTunnels(), 1, logs())
	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(env.pool[0]))
	require.NoError(t, err)
	time.Sleep(3 * time.Second)
	assert.Len(t, c.GetTunnels(), 1, "in use: open")
	conn.Close()
}

// The port of a tunnel started again: another one when the server had chosen it and it is taken now; none (the
// tunnel isn't started again, the connect goes on) when it was asked for.
func TestRestorePortTaken(t *testing.T) {
	away := time.Now().Add(-time.Minute)
	env, _ := restoreEnv(t, publicports.Open, 3, nil)
	p := env.pool
	asked := apiTunnel(t, "2", p[1], time.Now(), nil)
	asked.LocalPortRandom = false
	stored := storedClient(&away, apiTunnel(t, "1", p[0], time.Now(), nil), asked)
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)
	for _, port := range p[:2] {
		l, err := net.Listen("tcp", "0.0.0.0:"+strconv.Itoa(port))
		require.NoError(t, err)
		t.Cleanup(func() { l.Close() })
	}

	c, logs := startWith(t, env, "0.6.0", true)
	tunnels := c.GetTunnels()
	require.Len(t, tunnels, 1, logs())
	assert.Equal(t, "1", tunnels[0].ID)
	assert.Equal(t, strconv.Itoa(p[2]), tunnels[0].LocalPort, "another port")
	assert.Contains(t, logs(), "tunnel 2 (127.0.0.1:22) is not started again: its port "+strconv.Itoa(p[1])+" is in use")
}

// The rules that apply to any tunnel apply to one started again: the organization's public ports, the device's
// tunnel_allowed.
func TestRestoreChecksTheRulesAgain(t *testing.T) {
	away := time.Now().Add(-time.Minute)
	env, _ := restoreEnv(t, publicports.Off, 1, nil)
	stored := storedClient(&away, apiTunnel(t, "1", env.pool[0], time.Now(), nil))
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)
	c, logs := startWith(t, env, "0.6.0", true)
	assert.Empty(t, c.GetTunnels())
	assert.Contains(t, logs(), "not started: "+publicports.MsgOff)
	assert.True(t, portFree(env.pool[0]))

	env, _ = restoreEnv(t, publicports.Open, 1, nil)
	stored = storedClient(&away, apiTunnel(t, "1", env.pool[0], time.Now(), nil))
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)
	c, logs = startWith(t, env, "0.9.14", false)
	assert.Empty(t, c.GetTunnels())
	assert.Contains(t, logs(), "is no longer allowed by client config")
}

// A store that can't be read restores nothing, and the device connects.
func TestRestoreStoreFails(t *testing.T) {
	env, store := restoreEnv(t, publicports.Open, 1, nil)
	store.err = errors.New("database down")
	c, logs := startWith(t, env, "0.6.0", true)
	assert.True(t, c.IsConnected())
	assert.Empty(t, c.GetTunnels())
	assert.Contains(t, logs(), "are not started again: reading them failed: database down")
}

// A tunnel stored without its last activity (by a server of 0.39) counts its idle time from its creation: when in
// doubt, it doesn't come back.
func TestRestoreIdleWithoutStoredActivity(t *testing.T) {
	away := time.Now().Add(-5 * time.Second)
	env, _ := restoreEnv(t, publicports.Open, 2, nil)
	idle := func(r *models.Remote) { r.IdleTimeoutMinutes = 1 }
	stored := storedClient(&away,
		apiTunnel(t, "1", env.pool[0], time.Now().Add(-30*time.Second), idle),
		apiTunnel(t, "2", env.pool[1], time.Now().Add(-2*time.Minute), idle),
	)
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)
	c, logs := startWith(t, env, "0.6.0", true)
	require.Len(t, c.GetTunnels(), 1, logs())
	assert.Equal(t, "1", c.GetTunnels()[0].ID)
	assert.Contains(t, logs(), "tunnel 2 (127.0.0.1:22) is not started again: its idle timeout passed")
}

// The last activity of a tunnel is written with the client's state, and a tunnel started again keeps it: its idle
// timeout isn't extended by reconnecting.
func TestRestoredActivityIsStored(t *testing.T) {
	used := time.Now().Add(-40 * time.Second).UTC().Truncate(time.Millisecond)
	away := time.Now().Add(-5 * time.Second)
	env, _ := restoreEnv(t, publicports.Open, 1, nil)
	stored := storedClient(&away, usedAt(apiTunnel(t, "1", env.pool[0], time.Now().Add(-time.Hour), func(r *models.Remote) { r.IdleTimeoutMinutes = 1 }), used))
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, &deviceStore{stored: stored}, testLog)
	c, logs := startWith(t, env, "0.6.0", true)
	require.Len(t, c.GetTunnels(), 1, logs())
	enc, err := EncodeStoredClient(c)
	require.NoError(t, err)
	dec, err := DecodeStoredClient(enc, testLog)
	require.NoError(t, err)
	require.Len(t, dec.GetTunnels(), 1)
	require.NotNil(t, dec.GetTunnels()[0].LastActivityAt, enc.Details)
	assert.True(t, used.Equal(*dec.GetTunnels()[0].LastActivityAt), "kept: %s", dec.GetTunnels()[0].LastActivityAt)
	assert.Equal(t, portsOrg, dec.GetTunnels()[0].Tenant)
}

func TestKeepTunnelIDsAbove(t *testing.T) {
	c := &clientdata.Client{}
	c.KeepTunnelIDsAbove([]*clienttunnel.Tunnel{{ID: "3"}, {ID: "x"}, {ID: "12"}, {ID: "5"}})
	assert.Equal(t, "13", c.NewTunnelID())
	c.KeepTunnelIDsAbove([]*clienttunnel.Tunnel{{ID: "2"}})
	assert.Equal(t, "14", c.NewTunnelID())
}
