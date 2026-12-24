package clients

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	mapset "github.com/deckarep/golang-set"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	apiErrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/ports"
	"github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/publicports"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
	"github.com/pohcee/procy-server/share/test"
)

const portsOrg = tenant.ID("org-ports")

// portsStore is a publicports.Store in memory; err makes every read fail.
type portsStore struct {
	mu    sync.Mutex
	modes map[tenant.ID]publicports.Mode
	err   error
}

func (f *portsStore) Get(ctx context.Context) (publicports.Setting, bool, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return publicports.Setting{}, false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return publicports.Setting{}, false, f.err
	}
	m, ok := f.modes[tid]
	return publicports.Setting{Mode: m}, ok, nil
}

func (f *portsStore) Set(ctx context.Context, mode publicports.Mode, _ string) (publicports.Setting, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return publicports.Setting{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modes[tid] = mode
	return publicports.Setting{Mode: mode}, nil
}

func (f *portsStore) Init(_ context.Context, tid tenant.ID, mode publicports.Mode) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.modes[tid]; !ok {
		f.modes[tid] = mode
	}
	return nil
}

func (f *portsStore) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// opensRecorder is a portuse.Recorder that keeps the opens.
type opensRecorder struct {
	mu    sync.Mutex
	opens []portuse.Open
}

func (r *opensRecorder) Opened(_ context.Context, o portuse.Open) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.opens = append(r.opens, o)
}

func (r *opensRecorder) Used(tenant.ID, int, string, time.Time) {}

func (r *opensRecorder) all() []portuse.Open {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]portuse.Open(nil), r.opens...)
}

// portsEnv is a client service with a public ports policy over store, the ports in pool allowed and free.
type portsEnv struct {
	s      *ClientServiceProvider
	store  *portsStore
	policy *publicports.Policy
	opens  *opensRecorder
	pool   []int
}

func newPortsEnv(t *testing.T, mode publicports.Mode, nPorts int, existing ...*clientdata.Client) *portsEnv {
	t.Helper()
	pool := make([]interface{}, 0, nPorts)
	var ints []int
	for len(ints) < nPorts {
		p := quietPort(t)
		if !udpFree(p) || slices.Contains(ints, p) {
			continue
		}
		pool = append(pool, p)
		ints = append(ints, p)
	}
	pd := ports.NewPortDistributorForTests(mapset.NewSetFromSlice(pool), mapset.NewSetFromSlice(pool), mapset.NewSetFromSlice(pool))
	s := NewClientService(&clienttunnel.InternalTunnelProxyConfig{}, pd, NewClientRepository(existing, &hour, testLog), testLog, nil)
	store := &portsStore{modes: map[tenant.ID]publicports.Mode{portsOrg: mode}}
	policy := publicports.NewPolicy(store, publicports.Open, testLog)
	s.SetPublicPorts(policy)
	rec := &opensRecorder{}
	s.SetPortUse(rec)
	return &portsEnv{s: s, store: store, policy: policy, opens: rec, pool: ints}
}

// quietPort is a free TCP port below the ports the system hands out to programs that ask for any port (32768 and up
// on Linux, 49152 and up elsewhere): another program on the machine is then unlikely to take it between the steps of a
// test, as one asking for any port can with a port of that range (a test that needs the port free fails or hangs).
func quietPort(t *testing.T) int {
	t.Helper()
	for range 1000 {
		p := 20000 + rand.IntN(12000)
		l, err := net.Listen("tcp", "0.0.0.0:"+strconv.Itoa(p))
		if err != nil {
			continue
		}
		require.NoError(t, l.Close())
		return p
	}
	t.Fatal("no free port in 20000-31999")
	return 0
}

func udpFree(port int) bool {
	c, err := net.ListenPacket("udp", "0.0.0.0:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// connectedClient is a connected client of portsOrg on a mock connection.
func connectedClient(t *testing.T, id string) *clientdata.Client {
	connMock := test.NewConnMock()
	connMock.ReturnOk = true
	c := New(t).ID(id).ClientAuthID(id + "-auth").Logger(testLog).Build()
	c.Connection = echoDevice{connMock}
	c.Context = ctxFor(portsOrg)
	c.Tunnels = nil
	return c
}

func remoteOn(t *testing.T, port int, acl string, mod func(r *models.Remote)) *models.Remote {
	t.Helper()
	r, err := models.NewRemote(strconv.Itoa(port) + ":127.0.0.1:22")
	require.NoError(t, err)
	if acl != "" {
		r.ACL = &acl
	}
	if mod != nil {
		mod(r)
	}
	return r
}

// portFree says whether nothing listens on port (TCP, every address).
func portFree(port int) bool {
	l, err := net.Listen("tcp", "0.0.0.0:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

func requireCode(t *testing.T, err error, code string, status int) {
	t.Helper()
	require.Error(t, err)
	var ae apiErrors.APIError
	require.True(t, errors.As(err, &ae), "an APIError: %T %v", err, err)
	assert.Equal(t, code, ae.ErrCode)
	assert.Equal(t, status, ae.HTTPStatus)
}

func closeAll(t *testing.T, s *ClientServiceProvider, c *clientdata.Client) {
	t.Cleanup(func() {
		for _, tun := range c.GetTunnels() {
			_ = s.TerminateTunnel(c.GetContext(), c, tun, true)
		}
	})
}

func TestPortsOffAPI(t *testing.T) {
	env := newPortsEnv(t, publicports.Off, 1)
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)

	for _, acl := range []string{"", "192.0.2.0/24"} {
		tunnels, err := env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{remoteOn(t, env.pool[0], acl, nil)})
		requireCode(t, err, publicports.ErrCodeOff, 403)
		assert.Equal(t, publicports.MsgOff, err.Error())
		assert.Nil(t, tunnels)
	}
	assert.True(t, portFree(env.pool[0]), "nothing listens")
	assert.Empty(t, c.GetTunnels())
	assert.Empty(t, env.opens.all(), "no port use opened")
}

// startOwn connects a new client of portsOrg with its own remotes; the log goes to a file it returns the lines of.
func startOwn(t *testing.T, env *portsEnv, id string, version string, remotes []*models.Remote) (*clientdata.Client, func() string) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "client.log")
	f, err := os.Create(logPath)
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	clog := logger.NewLogger("client", logger.LogOutput{File: f}, logger.LogLevelInfo)
	connMock := test.NewConnMock()
	connMock.ReturnOk = true
	connMock.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
	c, err := env.s.StartClient(ctxFor(portsOrg), id+"-auth", id, echoDevice{connMock}, "", false,
		&chshare.ConnectionRequest{Name: id, Version: version, Remotes: remotes}, clog)
	require.NoError(t, err, "the connect never fails because of public ports")
	require.NotNil(t, c)
	closeAll(t, env.s, c)
	return c, func() string {
		b, err := os.ReadFile(logPath)
		require.NoError(t, err)
		return string(b)
	}
}

func TestPortsOffConnectOwnRemotes(t *testing.T) {
	env := newPortsEnv(t, publicports.Off, 2)
	r1 := remoteOn(t, env.pool[0], "", nil)
	r2 := remoteOn(t, env.pool[1], "192.0.2.0/24", nil)
	c, logs := startOwn(t, env, "c1", "0.9.14", []*models.Remote{r1, r2})

	assert.True(t, c.IsConnected())
	assert.Empty(t, c.GetTunnels())
	assert.True(t, portFree(env.pool[0]))
	assert.True(t, portFree(env.pool[1]))
	saved, err := env.s.repo.GetByID(ctxFor(portsOrg), "c1")
	require.NoError(t, err)
	require.NotNil(t, saved, "the client is saved")

	out := logs()
	for _, r := range []*models.Remote{r1, r2} {
		line := "client c1: tunnel to " + r.String() + " not started: " + publicports.MsgOff
		assert.Equal(t, 1, strings.Count(out, line), "one line per remote: %s\n%s", line, out)
	}
	opens := env.opens.all()
	require.Len(t, opens, 2, "openers recorded with Refused")
	for i, o := range opens {
		assert.Equal(t, publicports.ErrCodeOff, o.Refused)
		assert.Equal(t, portuse.OpenedByDevice, o.OpenedBy)
		assert.Equal(t, "", o.Username)
		assert.Equal(t, portsOrg, o.Tenant)
		assert.Equal(t, "c1", o.ClientID)
		assert.Equal(t, env.pool[i], o.Port)
		assert.Equal(t, "tcp", o.Protocol)
	}
	assert.Equal(t, publicports.WhyNoList, opens[0].ACLClass)
	assert.Equal(t, publicports.WhyAllowed, opens[1].ACLClass)
}

func TestPortsOffReconnectKept(t *testing.T) {
	now := time.Now()
	env := newPortsEnv(t, publicports.Off, 1)
	r := remoteOn(t, env.pool[0], "", nil)
	r.Owner = "jason"
	old := &clientdata.Client{ID: "c1", ClientAuthID: "c1-auth", DisconnectedAt: &now, Context: ctxFor(portsOrg),
		Tunnels: []*clienttunnel.Tunnel{{ID: "1", Remote: *r}}}
	require.NoError(t, env.s.repo.Save(ctxFor(portsOrg), old))

	// 0.6.0: before tunnel_allowed, so the kept tunnel isn't asked about
	c, logs := startOwn(t, env, "c1", "0.6.0", nil)
	assert.True(t, c.IsConnected())
	assert.Empty(t, c.GetTunnels(), "none re-established")
	assert.True(t, portFree(env.pool[0]))
	assert.Contains(t, logs(), "not started: "+publicports.MsgOff)
	opens := env.opens.all()
	require.Len(t, opens, 1)
	assert.Equal(t, portuse.OpenedByStored, opens[0].OpenedBy)
	assert.Equal(t, publicports.ErrCodeOff, opens[0].Refused)
	assert.Equal(t, "", opens[0].Username, "a kept tunnel has no opener")
}

func TestPortsListConnect(t *testing.T) {
	env := newPortsEnv(t, publicports.List, 4)
	remotes := []*models.Remote{
		remoteOn(t, env.pool[0], "192.0.2.0/24", nil),
		remoteOn(t, env.pool[1], "", nil),
		remoteOn(t, env.pool[2], "10.0.0.0/7", nil),
		remoteOn(t, env.pool[3], "10.0.0.0/8", nil),
	}
	c, logs := startOwn(t, env, "c1", "0.9.14", remotes)
	tunnels := c.GetTunnels()
	require.Len(t, tunnels, 2)
	assert.Equal(t, strconv.Itoa(env.pool[0]), tunnels[0].LocalPort)
	assert.Equal(t, strconv.Itoa(env.pool[3]), tunnels[1].LocalPort)
	assert.False(t, portFree(env.pool[0]))
	assert.True(t, portFree(env.pool[1]))
	assert.True(t, portFree(env.pool[2]))
	assert.False(t, portFree(env.pool[3]))
	out := logs()
	assert.Contains(t, out, "not started: "+publicports.MsgListRequired)
	assert.Contains(t, out, "not started: 10.0.0.0/7 is wider than this organization allows")

	refused := map[int]string{}
	for _, o := range env.opens.all() {
		refused[o.Port] = o.Refused
	}
	assert.Equal(t, map[int]string{env.pool[0]: "", env.pool[1]: publicports.ErrCodeListRequired,
		env.pool[2]: publicports.ErrCodeListTooWide, env.pool[3]: ""}, refused)
}

// A device's own remote that is refused doesn't cost it the allowed tunnels of its previous session.
func TestPortsListReconnectKeepsAllowed(t *testing.T) {
	now := time.Now()
	env := newPortsEnv(t, publicports.List, 2)
	own := remoteOn(t, env.pool[0], "", nil)
	kept := remoteOn(t, env.pool[1], "192.0.2.0/24", nil)
	old := &clientdata.Client{ID: "c1", ClientAuthID: "c1-auth", DisconnectedAt: &now, Context: ctxFor(portsOrg),
		Tunnels: []*clienttunnel.Tunnel{{ID: "1", Remote: *kept}}}
	require.NoError(t, env.s.repo.Save(ctxFor(portsOrg), old))

	// 0.6.0: before tunnel_allowed, so the kept tunnel isn't asked about
	c, logs := startOwn(t, env, "c1", "0.6.0", []*models.Remote{own})
	tunnels := c.GetTunnels()
	require.Len(t, tunnels, 1)
	assert.Equal(t, strconv.Itoa(env.pool[1]), tunnels[0].LocalPort)
	assert.True(t, portFree(env.pool[0]))
	assert.Contains(t, logs(), "not started: "+publicports.MsgListRequired)
}

func TestPortsOpenUnchanged(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 3)
	c, logs := startOwn(t, env, "c1", "0.9.14", []*models.Remote{remoteOn(t, env.pool[0], "", nil)})
	require.Len(t, c.GetTunnels(), 1)
	assert.NotContains(t, logs(), "not started")

	tunnels, err := env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{remoteOn(t, env.pool[1], "", nil),
		remoteOn(t, env.pool[2], "2000::/3", nil)})
	require.NoError(t, err)
	require.Len(t, tunnels, 2)
	for _, o := range env.opens.all() {
		assert.Equal(t, "", o.Refused)
	}

	// a failure that isn't the setting's is answered as before
	_, err = env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{remoteOn(t, env.pool[1], "", nil)})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already in use")
}

func TestPortsUnknownFailsClosed(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 3)
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	open, err := env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{remoteOn(t, env.pool[0], "", nil)})
	require.NoError(t, err)
	require.Len(t, open, 1)

	env.store.setErr(errors.New("database down"))
	env.policy.Forget("")
	_, err = env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{remoteOn(t, env.pool[1], "", nil)})
	requireCode(t, err, publicports.ErrCodeUnknown, 503)
	assert.True(t, portFree(env.pool[1]))
	require.Len(t, c.GetTunnels(), 1, "nothing open is closed")
	assert.False(t, portFree(env.pool[0]))

	c2, logs := startOwn(t, env, "c2", "0.9.14", []*models.Remote{remoteOn(t, env.pool[2], "", nil)})
	assert.True(t, c2.IsConnected(), "the connect succeeds")
	assert.Empty(t, c2.GetTunnels(), "without its tunnels")
	assert.Contains(t, logs(), "not started: "+publicports.MsgUnknown)
}

func TestPortsProxyAndSubdomain(t *testing.T) {
	env := newPortsEnv(t, publicports.Off, 1)
	env.s.tunnelProxyConfig = &clienttunnel.InternalTunnelProxyConfig{Enabled: true, Host: "tunnels.example.com"}
	// no caddy API: a route asked for would panic
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	for _, r := range []*models.Remote{
		remoteOn(t, env.pool[0], "192.0.2.0/24", func(r *models.Remote) { r.HTTPProxy = true }),
		remoteOn(t, env.pool[0], "192.0.2.0/24", func(r *models.Remote) {
			r.HTTPProxy = true
			r.TunnelURL = "https://abc.tunnels.example.com"
		}),
	} {
		_, err := env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{r})
		requireCode(t, err, publicports.ErrCodeOff, 403)
	}
	assert.Empty(t, c.GetTunnels())
	assert.True(t, portFree(env.pool[0]))
}

func TestPortsUDP(t *testing.T) {
	env := newPortsEnv(t, publicports.List, 2)
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	udp := func(r *models.Remote) { r.Protocol = models.ProtocolUDP }
	tunnels, err := env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{remoteOn(t, env.pool[0], "192.0.2.0/24", udp)})
	require.NoError(t, err)
	require.Len(t, tunnels, 1)
	_, err = env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{remoteOn(t, env.pool[1], "", udp)})
	requireCode(t, err, publicports.ErrCodeListRequired, 400)
	assert.True(t, udpFree(env.pool[1]))
}

func TestPortsACLChangeChecked(t *testing.T) {
	env := newPortsEnv(t, publicports.List, 1)
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	tunnels, err := env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{remoteOn(t, env.pool[0], "127.0.0.0/24", nil)})
	require.NoError(t, err)
	tun := tunnels[0]

	wide := "10.0.0.0/7"
	err = env.s.SetTunnelACL(c.GetContext(), c, tun, nil)
	requireCode(t, err, publicports.ErrCodeListRequired, 400)
	err = env.s.SetTunnelACL(c.GetContext(), c, tun, &wide)
	requireCode(t, err, publicports.ErrCodeListTooWide, 400)
	require.NotNil(t, tun.ACL)
	assert.Equal(t, "127.0.0.0/24", *tun.ACL, "the stored list is kept")

	// the list in force too: a connection from 127.0.0.1 is still let in, so it reaches the (mock) device
	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(env.pool[0]))
	require.NoError(t, err)
	defer conn.Close()

	narrower := "127.0.0.1"
	require.NoError(t, env.s.SetTunnelACL(c.GetContext(), c, tun, &narrower))
	assert.Equal(t, "127.0.0.1", *tun.ACL)
}

func TestPortsExistingTunnelNotReturned(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 1)
	c := connectedClient(t, "c1")
	require.NoError(t, env.s.repo.Save(c.GetContext(), c))
	closeAll(t, env.s, c)
	r := remoteOn(t, env.pool[0], "", nil)
	_, err := env.s.StartClientTunnels(c.GetContext(), c, []*models.Remote{r})
	require.NoError(t, err)

	_, _ = env.store.Set(ctxFor(portsOrg), publicports.Off, "")
	env.policy.Forget(portsOrg)
	same := *r
	tunnel, err := env.s.StartTunnel(c, &same, nil)
	requireCode(t, err, publicports.ErrCodeOff, 403)
	assert.Nil(t, tunnel, "not given the old tunnel")
}

// echoDevice is a device whose every channel echoes what it is sent, until either side closes it.
type echoDevice struct{ *test.ConnMock }

func (echoDevice) OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	a, b := net.Pipe()
	go func() {
		_, _ = io.Copy(b, b)
		b.Close()
	}()
	reqs := make(chan *ssh.Request)
	close(reqs)
	return &pipeChannel{Conn: a}, reqs, nil
}

// pipeChannel is an ssh.Channel over a net.Conn.
type pipeChannel struct{ net.Conn }

func (p *pipeChannel) CloseWrite() error { return p.Conn.Close() }
func (p *pipeChannel) SendRequest(string, bool, []byte) (bool, error) {
	return false, nil
}
func (p *pipeChannel) Stderr() io.ReadWriter { return p.Conn }

func TestRefusalsAndCodedErrors(t *testing.T) {
	deviceCoded := apiErrors.APIError{HTTPStatus: 409, ErrCode: publicports.ErrCodeDeviceRefusesServer, Message: "x"}
	assert.True(t, isRefusal(deviceCoded), "skipped at connect")
	assert.True(t, isRefusal(fmt.Errorf("wrapped: %w", clienttunnel.ErrDeviceRefuses)))
	assert.True(t, isRefusal(refusalError(publicports.RefusedOff)))
	assert.False(t, isRefusal(errors.New("listen: address in use")))
	assert.True(t, hasCode(apiErrors.APIError{ErrCode: "ERR_CODE_X"}), "answered as it is")
	assert.False(t, hasCode(apiErrors.APIError{HTTPStatus: 409}))
}

func TestClientTenantWithoutContext(t *testing.T) {
	_, err := clientTenant(&clientdata.Client{})
	assert.ErrorIs(t, err, tenant.ErrMissing)
}

// A database blip at a device's connect starts its tunnels in an organization whose mode was read before and hasn't
// changed since (the device process's recheck only expires it); after a change the mode is unknown.
func TestPortsUnknownUsesLastKnown(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 3)
	c1, _ := startOwn(t, env, "c1", "0.9.14", []*models.Remote{remoteOn(t, env.pool[0], "", nil)})
	require.Len(t, c1.GetTunnels(), 1)

	env.store.setErr(errors.New("database down"))
	env.policy.Expire("") // the recheck of a device process
	c2, logs := startOwn(t, env, "c2", "0.9.14", []*models.Remote{remoteOn(t, env.pool[1], "", nil)})
	require.Len(t, c2.GetTunnels(), 1, "the last known mode: open")
	assert.NotContains(t, logs(), "not started")

	env.policy.Forget(portsOrg) // the setting changed
	c3, logs := startOwn(t, env, "c3", "0.9.14", []*models.Remote{remoteOn(t, env.pool[2], "", nil)})
	assert.True(t, c3.IsConnected())
	assert.Empty(t, c3.GetTunnels())
	assert.Contains(t, logs(), "not started: "+publicports.MsgUnknown)
}
