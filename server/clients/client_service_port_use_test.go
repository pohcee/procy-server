package clients

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	mapset "github.com/deckarep/golang-set"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/ports"
	"github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
	"github.com/pohcee/procy-server/share/test"
)

type failingPortUseWriter struct {
	mu     sync.Mutex
	calls  int
	writes []portuse.Item
}

func (w *failingPortUseWriter) Write(_ context.Context, items []portuse.Item) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls++
	if w.calls == 1 {
		return errors.New("database down")
	}
	w.writes = append(w.writes, items...)
	return nil
}

// refusingConn is a device that refuses every connection to its targets.
type refusingConn struct{ *test.ConnMock }

func (refusingConn) OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	return nil, nil, errors.New("connect: connection refused")
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestPortUseOfATunnelOpenedThroughTheAPI(t *testing.T) {
	port := freeTCPPort(t)
	connMock := test.NewConnMock()
	connMock.ReturnOk = true
	ctx := tenant.WithID(context.Background(), "org-a")
	c1 := New(t).ID("client-1").ClientAuthID(cl1.ID).Logger(testLog).Build()
	c1.Connection = refusingConn{connMock}
	c1.Context = ctx
	pd := ports.NewPortDistributorForTests(mapset.NewSetFromSlice([]interface{}{port}), mapset.NewSetFromSlice([]interface{}{port}), mapset.NewSetFromSlice([]interface{}{port}))
	s := NewClientService(&clienttunnel.InternalTunnelProxyConfig{}, pd, NewClientRepository([]*clientdata.Client{c1}, &hour, testLog), testLog, nil)
	w := &failingPortUseWriter{}
	rec := portuse.New(portuse.Options{Writer: w})
	s.SetPortUse(rec)

	scheme := "ssh"
	remote, err := models.NewRemote(strconv.Itoa(port) + ":127.0.0.1:22")
	require.NoError(t, err)
	remote.Scheme = &scheme
	rec.Flush(ctx) // nothing yet
	tunnels, err := s.StartClientTunnels(ctx, c1, []*models.Remote{remote})
	require.NoError(t, err)
	require.Len(t, tunnels, 1)
	t.Cleanup(func() { _ = s.TerminateTunnel(ctx, c1, tunnels[0], true) })

	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	require.NoError(t, err)
	_, _ = conn.Read(make([]byte, 1)) // the mock device refuses: closed
	conn.Close()

	require.Eventually(t, func() bool {
		rec.Flush(ctx)
		w.mu.Lock()
		defer w.mu.Unlock()
		var conns int64
		for _, it := range w.writes {
			conns += it.Connections
		}
		return conns == 1
	}, 2*time.Second, 10*time.Millisecond)
	var opened int64
	for _, it := range w.writes {
		opened += it.TunnelsOpened
		if it.TunnelsOpened > 0 {
			assert.Equal(t, tenant.ID("org-a"), it.Tenant)
			assert.Equal(t, port, it.Port)
			assert.Equal(t, "tcp", it.Protocol)
			assert.Equal(t, "client-1", it.ClientID)
			assert.Equal(t, "ssh", it.Scheme)
			assert.Equal(t, portuse.OpenedByAPI, it.OpenedBy)
		}
	}
	assert.EqualValues(t, 1, opened)
}

func TestAFailingPortUseStoreDoesNotStopATunnel(t *testing.T) {
	port := freeTCPPort(t)
	connMock := test.NewConnMock()
	connMock.ReturnOk = true
	c1 := New(t).ID("client-1").ClientAuthID(cl1.ID).Logger(testLog).Build()
	c1.Connection = connMock
	c1.Context = defaultCtx
	pd := ports.NewPortDistributorForTests(mapset.NewSetFromSlice([]interface{}{port}), mapset.NewSetFromSlice([]interface{}{port}), mapset.NewSetFromSlice([]interface{}{port}))
	s := NewClientService(&clienttunnel.InternalTunnelProxyConfig{}, pd, NewClientRepository([]*clientdata.Client{c1}, &hour, testLog), testLog, nil)
	w := &failingPortUseWriter{}
	rec := portuse.New(portuse.Options{Writer: w})
	s.SetPortUse(rec)
	rec.Opened(defaultCtx, portuse.Open{Tenant: tenant.Default, Port: 1, Protocol: "tcp", At: time.Now()})
	rec.Flush(defaultCtx) // fails: the store is down

	remote, err := models.NewRemote(strconv.Itoa(port) + ":127.0.0.1:22")
	require.NoError(t, err)
	tunnels, err := s.StartClientTunnels(defaultCtx, c1, []*models.Remote{remote})
	require.NoError(t, err, "a failing store never stops a tunnel from opening")
	require.Len(t, tunnels, 1)
	require.NoError(t, s.TerminateTunnel(defaultCtx, c1, tunnels[0], true))
	// a second caller that found the tunnel before it was closed didn't close it
	assert.ErrorIs(t, s.TerminateTunnel(defaultCtx, c1, tunnels[0], true), clienttunnel.ErrNotFound)
}

func TestWhoOpensATunnelAtConnect(t *testing.T) {
	by := connectOpenedBy(2)
	assert.Equal(t, portuse.OpenedByDevice, by(0), "the client's own remotes")
	assert.Equal(t, portuse.OpenedByDevice, by(1))
	assert.Equal(t, portuse.OpenedByStored, by(2), "kept from its previous session")
}

func TestPortProtocols(t *testing.T) {
	assert.Equal(t, []string{"tcp"}, portProtocols(models.Remote{Protocol: models.ProtocolTCP}))
	assert.Equal(t, []string{"udp"}, portProtocols(models.Remote{Protocol: models.ProtocolUDP}))
	assert.Equal(t, []string{"tcp", "udp"}, portProtocols(models.Remote{Protocol: models.ProtocolTCPUDP}))
	assert.Equal(t, []string{"tcp"}, portProtocols(models.Remote{Protocol: models.ProtocolTCPUDP, HTTPProxy: true}), "the HTTPS proxy")
}
