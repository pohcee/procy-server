package directconn

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/direct/probe"
	"github.com/pohcee/procy-server/share/tenant"
)

// world is the devices of the default organization as the service sees them.
type world struct {
	mu      sync.Mutex
	clients map[string]Client
	got     map[string][]introduce.Settings
	state   introduce.State
	err     error
	during  func() // in a put
}

func (w *world) Client(_ context.Context, id string) (*Client, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	c, ok := w.clients[id]
	if !ok {
		return nil, nil
	}
	return &c, nil
}

func (w *world) Clients(context.Context) ([]Client, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := []Client{}
	for _, c := range w.clients {
		out = append(out, c)
	}
	return out, nil
}

func (w *world) PutDirect(_ context.Context, id string, s introduce.Settings) (*introduce.State, error) {
	w.mu.Lock()
	w.got[id] = append(w.got[id], s)
	st, err, during := w.state, w.err, w.during
	w.during = nil
	w.mu.Unlock()
	if during != nil {
		during()
	}
	return &st, err
}

func (w *world) DirectCheck(context.Context, string) (*introduce.State, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	st := w.state
	return &st, w.err
}

func (w *world) DirectOffer(context.Context, string, introduce.OfferRequest) (*introduce.Answer, error) {
	return &introduce.Answer{Status: 200, Body: json.RawMessage(`{"answers":["v=0"]}`)}, nil
}

func (w *world) puts(id string) []introduce.Settings {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.got[id])
}

const testKey = "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"

var orgCtx = tenant.WithID(context.Background(), tenant.Default)

func newWorld(t *testing.T) (*world, *Service, Store) {
	db, err := sqlite.New(":memory:", clientsmigration.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	w := &world{got: map[string][]introduce.Settings{}, state: introduce.State{State: introduce.StateReady}, clients: map[string]Client{
		"on":  {ID: "on", Connected: true, Version: 1, ConnectedAt: time.Now()},
		"old": {ID: "old", Connected: true, ConnectedAt: time.Now()},
		"off": {ID: "off", Version: 1, ConnectedAt: time.Now()},
	}}
	for id := range w.clients {
		_, err := db.Exec("INSERT INTO clients (tenant_id, id, client_auth_id, details) VALUES ('default', ?, 'a', '{}')", id)
		require.NoError(t, err)
	}
	life, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	st := NewSQLiteStore(db)
	s, err := NewService(life, Options{Store: st, Clients: w, Sender: w, STUN: []string{"stun.example.com:3478"}})
	require.NoError(t, err)
	return w, s, st
}

func eventually(t *testing.T, ok func() bool, what string) {
	t.Helper()
	require.Eventually(t, ok, 5*time.Second, 5*time.Millisecond, what)
}

func TestServiceSends(t *testing.T) {
	w, s, st := newWorld(t)
	// every device that takes them gets the STUN servers, without anything set
	s.Changed(tenant.Default, "")
	eventually(t, func() bool { return len(w.puts("on")) == 1 }, "sent")
	assert.Equal(t, introduce.Settings{STUN: []string{"stun.example.com:3478"}}, w.puts("on")[0])
	reports, err := st.Reports(orgCtx)
	require.NoError(t, err)
	assert.Empty(t, reports, "nothing is set, nothing is kept")

	// a tunnel without keys lets nobody in
	_, err = st.SetDevice(orgCtx, Device{ClientID: "on", Web: &Web{Name: "a", Target: "127.0.0.1:80", Enabled: true, ProgramGroup: "g"}}, "jason")
	require.NoError(t, err)
	s.Changed(tenant.Default, "on")
	time.Sleep(50 * time.Millisecond)
	assert.Len(t, w.puts("on"), 1, "the same settings aren't sent twice")
	_, err = st.Set(orgCtx, Setting{Keys: []Key{{ID: "k", Key: testKey}}}, "jason")
	require.NoError(t, err)
	s.OnChanges(context.Background(), []cluster.Change{{Tenant: tenant.Default, Entity: EntityConnections, Key: "default"}})
	eventually(t, func() bool { return len(w.puts("on")) == 2 }, "sent")
	assert.Equal(t, introduce.Settings{Target: "127.0.0.1:80", Keys: map[string]string{"k": testKey}, ProgramGroup: "g",
		STUN: []string{"stun.example.com:3478"}}, w.puts("on")[1])
	eventually(t, func() bool {
		r, err := st.Reports(orgCtx, "on")
		return err == nil && r["on"].State != nil && r["on"].Checked != nil
	}, "its state, and a check")

	// a heartbeat sends nothing; a new connection does
	feed := []cluster.Change{{Tenant: tenant.Default, Entity: cluster.EntityClients, Key: "on"}}
	s.OnChanges(context.Background(), feed)
	time.Sleep(50 * time.Millisecond)
	assert.Len(t, w.puts("on"), 2)
	w.mu.Lock()
	w.clients["on"] = Client{ID: "on", Connected: true, Version: 1, ConnectedAt: time.Now().Add(time.Second)}
	w.mu.Unlock()
	s.OnChanges(context.Background(), feed)
	eventually(t, func() bool { return len(w.puts("on")) == 3 }, "sent")

	assert.Empty(t, w.puts("old"), "never to a client before it")
	assert.Empty(t, w.puts("off"))
}

// A change during a send is sent afterwards, also when nobody says so.
func TestServiceChangeDuringSend(t *testing.T) {
	w, s, st := newWorld(t)
	w.during = func() {
		_, err := st.SetDevice(orgCtx, Device{ClientID: "on", Forwarded: introduce.Forwarded{UDPPort: 5000}}, "jason")
		assert.NoError(t, err)
	}
	s.Changed(tenant.Default, "on")
	eventually(t, func() bool { return len(w.puts("on")) == 2 }, "sent again")
	assert.Equal(t, 5000, w.puts("on")[1].UDPPort)
}

func TestServiceCheck(t *testing.T) {
	w, s, st := newWorld(t)
	yes, no := true, false
	var reached *bool
	s.reach = func(context.Context, probe.Probe, string, int) (bool, error) {
		if reached == nil {
			return false, probe.ErrNoAddress
		}
		return *reached, nil
	}
	check := func(id string) Check {
		t.Helper()
		c, err := s.Check(orgCtx, id)
		require.NoError(t, err)
		assert.WithinDuration(t, time.Now(), c.At, 5*time.Second)
		return c
	}
	is := func(result, reason string, c Check) {
		t.Helper()
		assert.Equal(t, [2]string{result, reason}, [2]string{c.Result, c.Reason})
	}
	w.state = introduce.State{State: introduce.StateOff, STUN: &yes, SamePort: &no}
	c := check("on")
	is(ResultUnavailable, ReasonNotSetUp, c)
	assert.Equal(t, []*bool{&yes, &no}, []*bool{c.STUN, c.SamePort}, "other tunnels need the network too")
	is(ResultUnavailable, ReasonNotSetUp, check("off"))
	for _, id := range []string{"on", "old", "off"} {
		_, err := st.SetDevice(orgCtx, Device{ClientID: id, Web: &Web{Name: "a", Target: "127.0.0.1:80", Enabled: true}}, "jason")
		require.NoError(t, err)
	}
	is(ResultUnavailable, ReasonNoKeys, check("on"))
	org, err := st.Set(orgCtx, Setting{Keys: []Key{{ID: "k", Key: testKey}}}, "jason")
	require.NoError(t, err)
	is(ResultUnavailable, ReasonOffline, check("off"))
	is(ResultUnavailable, ReasonUpdateNeeded, check("old"))

	last := func() Check {
		t.Helper()
		d, err := st.Device(orgCtx, "on")
		require.NoError(t, err)
		r, err := st.Reports(orgCtx, "on")
		require.NoError(t, err)
		c := w.clients["on"]
		return Last(&c, org, d, r["on"])
	}
	is(ResultUnknown, ReasonNotChecked, last())
	for _, c := range []struct {
		state          introduce.State
		err            error
		result, reason string
	}{
		{introduce.State{State: introduce.StateReady, Program: &yes, STUN: &yes, SamePort: &yes}, nil, ResultReady, ""},
		{introduce.State{State: introduce.StateReady, Program: &yes, STUN: &yes, SamePort: &no}, nil, ResultDepends, ReasonNetwork},
		{introduce.State{State: introduce.StateReady, Program: &yes, STUN: &yes}, nil, ResultDepends, ReasonNetwork},
		{introduce.State{State: introduce.StateReady, Program: &yes, STUN: &no}, nil, ResultDepends, ReasonDeviceUDP},
		{introduce.State{State: introduce.StateReady, Program: &no, STUN: &yes}, nil, ResultUnavailable, ReasonProgram},
		{introduce.State{State: introduce.StateRefused, Detail: "tunnel_allowed"}, nil, ResultUnavailable, ReasonRefused},
		{introduce.State{State: introduce.StateError}, nil, ResultUnavailable, ReasonDevice},
		{introduce.State{State: introduce.StateOff}, nil, ResultUnknown, ReasonNotChecked},
		{introduce.State{}, errors.New("no answer"), ResultUnknown, ReasonNoAnswer},
		{introduce.State{}, dispatch.ErrClientNotConnected, ResultUnavailable, ReasonOffline},
	} {
		w.state, w.err = c.state, c.err
		is(c.result, c.reason, check("on"))
		is(c.result, c.reason, last())
	}

	w.state, w.err = introduce.State{State: introduce.StateReady, Program: &yes, STUN: &no}, nil
	_, err = st.SetDevice(orgCtx, Device{ClientID: "on", Web: &Web{Name: "a", Target: "127.0.0.1:80", Enabled: true},
		Forwarded: introduce.Forwarded{UDPPort: 5000}}, "jason")
	require.NoError(t, err)
	reached = &yes
	is(ResultReady, "", check("on"))
	reached = &no
	w.state.STUN = &yes
	w.state.SamePort = &yes
	c = check("on")
	is(ResultDepends, ReasonPort, c)
	assert.Equal(t, &no, c.PortReached)
	reached = nil
	assert.Nil(t, check("on").PortReached)
}
