package clients

import (
	"net"
	"testing"
	"time"

	mapset "github.com/deckarep/golang-set"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/ports"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
	"github.com/pohcee/procy-server/share/test"
)

// Tags and labels are kept by the server (SQLite, one server): a new device takes what it reports, a known one keeps
// what the server has, also after the server restarted and after an edit made while the device was offline.
func TestServerKeepsTagsAndLabelsAcrossConnects(t *testing.T) {
	store := NewFakeClientProvider(t, nil)
	newService := func() *ClientServiceProvider {
		repo, err := InitClientRepository(defaultCtx, store, nil, testLog)
		require.NoError(t, err)
		return &ClientServiceProvider{repo: repo, portDistributor: ports.NewPortDistributor(mapset.NewSet()), logger: testLog}
	}
	conn := func() *test.ConnMock {
		c := test.NewConnMock()
		c.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
		return c
	}
	// an old client reports the tags and labels of its configuration at every connect; no protocol change
	reported := func() *chshare.ConnectionRequest {
		return &chshare.ConnectionRequest{Name: "web-01", Version: "0.9.12", Tags: []string{"from-device"},
			Labels: map[string]string{"site": "from-device"}}
	}
	cs := newService()

	c1 := conn()
	client, err := cs.StartClient(defaultCtx, "auth", "web-01", c1, "", false, reported(), testLog)
	require.NoError(t, err)
	assert.Equal(t, []string{"from-device"}, client.GetTags(), "a new device adopts what it reports")
	assert.Equal(t, map[string]string{"site": "from-device"}, client.GetLabels())
	_, err = cs.ConnectionEnded(defaultCtx, client, c1)
	require.NoError(t, err)

	// edited while offline
	offline, err := cs.GetRepo().GetByID(defaultCtx, "web-01")
	require.NoError(t, err)
	require.False(t, offline.IsConnected())
	require.NoError(t, cs.GetRepo().SaveAttributes(defaultCtx, offline, models.Attributes{Tags: []string{"ci"}, Labels: map[string]string{"site": "lab-1"}}))

	// the server restarts; the device comes back reporting its old tags
	cs = newService()
	client, err = cs.StartClient(defaultCtx, "auth", "web-01", conn(), "", false, reported(), testLog)
	require.NoError(t, err)
	assert.Equal(t, []string{"ci"}, client.GetTags(), "the server's tags win")
	assert.Equal(t, map[string]string{"site": "lab-1"}, client.GetLabels())

	stored, err := store.GetAll(defaultCtx, testLog)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, []string{"ci"}, stored[0].GetTags())
	assert.Equal(t, map[string]string{"site": "lab-1"}, stored[0].GetLabels())
}

// A device stored without tags stays without them whatever it reports later.
func TestServerKeepsNoTags(t *testing.T) {
	store := NewFakeClientProvider(t, nil, &clientdata.Client{ID: "web-01", ClientAuthID: "auth", Name: "web-01"})
	repo, err := InitClientRepository(defaultCtx, store, nil, testLog)
	require.NoError(t, err)
	cs := &ClientServiceProvider{repo: repo, portDistributor: ports.NewPortDistributor(mapset.NewSet()), logger: testLog}
	c := test.NewConnMock()
	c.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}

	client, err := cs.StartClient(defaultCtx, "auth", "web-01", c, "", false,
		&chshare.ConnectionRequest{Name: "web-01", Version: "0.9.12", Tags: []string{"ci"}}, testLog)
	require.NoError(t, err)
	assert.Empty(t, client.GetTags())
	assert.Empty(t, client.GetLabels())
}

// A process that doesn't cache every stored client (a device process) reads a device's tags and labels from the
// store at its connect: it is known there, so it keeps them.
func TestConnectReadsStoredTagsOfAnUncachedClient(t *testing.T) {
	store := newMemStore()
	repo := NewClientRepositoryWithDB(nil, nil, store, testLog) // the default tenant is loaded, empty
	stored := New(t).ID("web-01").ClientAuthID("auth").DisconnectedDuration(time.Minute).Logger(testLog).Build()
	stored.Tags = []string{"ci"}
	stored.Labels = map[string]string{"site": "lab-1"}
	store.put(t, tenant.Default, stored)
	cs := &ClientServiceProvider{repo: repo, portDistributor: ports.NewPortDistributor(mapset.NewSet()), logger: testLog}
	c := test.NewConnMock()
	c.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}

	client, err := cs.StartClient(defaultCtx, "auth", "web-01", c, "", false,
		&chshare.ConnectionRequest{Name: "web-01", Version: "0.9.12", Tags: []string{"from-device"}}, testLog)
	require.NoError(t, err)
	assert.Equal(t, []string{"ci"}, client.GetTags())
	assert.Equal(t, map[string]string{"site": "lab-1"}, client.GetLabels())
}

// readingStore is a store of a process that sees no changes (a device process).
type readingStore struct{ *memStore }

func (readingStore) ReadsAttributesAtConnect() {}

// A device process keeps a disconnected device cached but hears of no change made elsewhere: it reads the device's
// tags and labels at every connect, so an administrator's change made meanwhile counts at once.
func TestConnectReadsStoredTagsWhereNoChangesAreSeen(t *testing.T) {
	store := readingStore{newMemStore()}
	repo := NewClientRepositoryWithDB(nil, nil, store, testLog)
	cs := &ClientServiceProvider{repo: repo, portDistributor: ports.NewPortDistributor(mapset.NewSet()), logger: testLog}
	conn := func() *test.ConnMock {
		c := test.NewConnMock()
		c.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
		return c
	}
	req := func() *chshare.ConnectionRequest {
		return &chshare.ConnectionRequest{Name: "web-01", Version: "0.9.12", Tags: []string{"prod"}}
	}
	c1 := conn()
	client, err := cs.StartClient(defaultCtx, "auth", "web-01", c1, "", false, req(), testLog)
	require.NoError(t, err)
	assert.Equal(t, []string{"prod"}, client.GetTags())
	_, err = cs.ConnectionEnded(defaultCtx, client, c1)
	require.NoError(t, err)

	// changed on another process: the store has it, this cache doesn't
	elsewhere, err := store.Get(defaultCtx, "web-01", testLog)
	require.NoError(t, err)
	elsewhere.Tags = []string{"staging"}
	store.put(t, tenant.Default, elsewhere)

	client, err = cs.StartClient(defaultCtx, "auth", "web-01", conn(), "", false, req(), testLog)
	require.NoError(t, err)
	assert.Equal(t, []string{"staging"}, client.GetTags())
}

// A device process that still caches a device deleted on an api process (the store has no record any more) treats it as
// new when it connects again: it takes the tags and labels it reports, not those of the deleted record.
func TestConnectAfterDeleteElsewhereAdoptsReportedTags(t *testing.T) {
	store := readingStore{newMemStore()}
	repo := NewClientRepositoryWithDB(nil, nil, store, testLog)
	cs := &ClientServiceProvider{repo: repo, portDistributor: ports.NewPortDistributor(mapset.NewSet()), logger: testLog}
	conn := func() *test.ConnMock {
		c := test.NewConnMock()
		c.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
		return c
	}
	c1 := conn()
	client, err := cs.StartClient(defaultCtx, "auth", "web-01", c1, "", false,
		&chshare.ConnectionRequest{Name: "web-01", Version: "0.9.12", Tags: []string{"old"}, Labels: map[string]string{"site": "a"}}, testLog)
	require.NoError(t, err)
	assert.Equal(t, []string{"old"}, client.GetTags())
	_, err = cs.ConnectionEnded(defaultCtx, client, c1)
	require.NoError(t, err)

	// deleted on another process: the store has no record, this cache still holds it
	store.remove(tenant.Default, "web-01")

	client, err = cs.StartClient(defaultCtx, "auth", "web-01", conn(), "", false,
		&chshare.ConnectionRequest{Name: "web-01", Version: "0.9.12", Tags: []string{"changed"}, Labels: map[string]string{"site": "b"}}, testLog)
	require.NoError(t, err)
	assert.Equal(t, []string{"changed"}, client.GetTags())
	assert.Equal(t, map[string]string{"site": "b"}, client.GetLabels())
}
