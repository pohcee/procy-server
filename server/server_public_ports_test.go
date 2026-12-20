package chserver

import (
	"context"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	mapset "github.com/deckarep/golang-set"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/auditlog"
	auditconfig "github.com/pohcee/procy-server/server/auditlog/config"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/ports"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
	"github.com/pohcee/procy-server/share/test"
)

// memTenantPublicPorts is a publicports.Store in memory, one setting per tenant.
type memTenantPublicPorts struct {
	mu    sync.Mutex
	modes map[tenant.ID]publicports.Mode
}

func (m *memTenantPublicPorts) Get(ctx context.Context) (publicports.Setting, bool, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return publicports.Setting{}, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	mode, ok := m.modes[tid]
	return publicports.Setting{Mode: mode}, ok, nil
}

func (m *memTenantPublicPorts) Set(ctx context.Context, mode publicports.Mode, by string) (publicports.Setting, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return publicports.Setting{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.modes[tid] = mode
	return publicports.Setting{Mode: mode, UpdatedBy: by}, nil
}

func (m *memTenantPublicPorts) Init(_ context.Context, tid tenant.ID, mode publicports.Mode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.modes[tid]; !ok {
		m.modes[tid] = mode
	}
	return nil
}

// Standalone: the policy checks every tunnel, EnforcePorts closes what a change no longer allows, and each closed
// tunnel is in the audit log.
func TestSetupPublicPortsStandalone(t *testing.T) {
	ctx := tenant.WithID(context.Background(), tenant.Default)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()

	conn := test.NewConnMock()
	conn.ReturnOk = true
	c := clients.New(t).ID("c1").Logger(testLog).Build()
	c.Connection = conn
	c.Context = ctx
	c.Tunnels = nil
	pool := mapset.NewSetFromSlice([]interface{}{port})
	keep := time.Hour
	cs := clients.NewClientService(&clienttunnel.InternalTunnelProxyConfig{}, ports.NewPortDistributorForTests(pool, pool, pool),
		clients.NewClientRepository([]*clientdata.Client{c}, &keep, testLog), testLog, nil)
	audit := &memAuditLog{}
	al, err := auditlog.New(ctx, testLog, noClients{}, auditconfig.Config{Enable: true}, audit)
	require.NoError(t, err)
	s := &Server{Logger: testLog, clientService: cs, cluster: cluster.Standalone{}, auditLog: al}

	store := &memTenantPublicPorts{modes: map[tenant.ID]publicports.Mode{tenant.Default: publicports.Open}}
	s.setupPublicPorts(store, publicports.Open)
	require.NotNil(t, s.publicPorts)
	assert.Nil(t, s.publicPortsWatcher, "standalone: no change feed")

	r, err := models.NewRemote(strconv.Itoa(port) + ":127.0.0.1:22")
	require.NoError(t, err)
	tunnels, err := cs.StartClientTunnels(ctx, c, []*models.Remote{r})
	require.NoError(t, err)
	require.Len(t, tunnels, 1)

	_, err = store.Set(ctx, publicports.Off, "jason")
	require.NoError(t, err)
	closed, err := cs.EnforcePorts(ctx, tenant.Default)
	require.NoError(t, err)
	require.Len(t, closed, 1)
	assert.Empty(t, c.GetTunnels())

	audit.mu.Lock()
	defer audit.mu.Unlock()
	require.Len(t, audit.entries, 1)
	e := audit.entries[0]
	assert.Equal(t, auditlog.ApplicationClientTunnel, e.Application)
	assert.Equal(t, auditlog.ActionDelete, e.Action)
	assert.Equal(t, tunnels[0].ID, e.ID)
	assert.Equal(t, "c1", e.ClientID)
	assert.Equal(t, `{"reason":"public_ports"}`, e.Request)
}

func TestSetupPublicPortsInACluster(t *testing.T) {
	keep := time.Hour
	cs := clients.NewClientService(&clienttunnel.InternalTunnelProxyConfig{}, ports.NewPortDistributor(mapset.NewSet()),
		clients.NewClientRepository(nil, &keep, testLog), testLog, nil)
	s := &Server{Logger: testLog, clientService: cs, cluster: &fakeCluster{}}
	s.setupPublicPorts(&memTenantPublicPorts{modes: map[tenant.ID]publicports.Mode{}}, publicports.List)
	require.NotNil(t, s.publicPortsWatcher)
	assert.Equal(t, publicports.List, s.publicPorts.Policy().Max())

	none := &Server{Logger: testLog, clientService: cs, cluster: &fakeCluster{}}
	none.setupPublicPorts(nil, publicports.Open)
	assert.Nil(t, none.publicPorts, "without a store nothing is checked")
}
