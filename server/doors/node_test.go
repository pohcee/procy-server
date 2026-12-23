package doors

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/share/clientconfig"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

func (p *pair) peerOpen() PeerOpen {
	return PeerOpen{Tenant: testTenant, DoorID: p.door.ID, EntryClientID: p.entry.id, ConnectionID: "door-1", SourceIP: "192.0.2.31"}
}

// The exit's node reads the door itself: whatever the request says, nothing is sent to the exit client unless the door
// allows it.
func TestOpenForPeerRefuses(t *testing.T) {
	h := newHarness(t)
	p := h.pair("d1")
	other := h.connect(testTenant, "other", takesDoors)
	for name, tc := range map[string]struct {
		door func(*Door)
		req  func(*PeerOpen)
		want error
	}{
		"unknown door":         {req: func(o *PeerOpen) { o.DoorID = "nope" }, want: ErrRefused},
		"another organization": {req: func(o *PeerOpen) { o.Tenant = "t2" }, want: ErrRefused},
		"another entry":        {req: func(o *PeerOpen) { o.EntryClientID = other.id }, want: ErrRefused},
		"a source outside":     {req: func(o *PeerOpen) { o.SourceIP = "198.51.100.7" }, want: ErrRefused},
		"no source":            {req: func(o *PeerOpen) { o.SourceIP = "" }, want: ErrRefused},
		"off":                  {door: func(d *Door) { d.Enabled = false }, want: ErrRefused},
		"exit elsewhere":       {door: func(d *Door) { d.ExitClientID = "elsewhere" }, want: ErrExitOffline},
	} {
		d, req := p.door, p.peerOpen()
		if tc.door != nil {
			tc.door(&d)
		}
		if tc.req != nil {
			tc.req(&req)
		}
		h.store.put(d)
		_, err := h.svc.OpenForPeer(context.Background(), req)
		assert.ErrorIs(t, err, tc.want, name)
	}
	// an exit client that didn't say it takes doors
	before := noDoors
	before.Version = "0.32.0"
	old := h.connect(testTenant, "old", before)
	d := p.door
	d.ExitClientID = old.id
	h.store.put(d)
	_, err := h.svc.OpenForPeer(context.Background(), p.peerOpen())
	assert.ErrorIs(t, err, ErrExitOld)

	time.Sleep(50 * time.Millisecond)
	for _, dev := range []*device{p.exit, p.entry, other, old} {
		assert.Equal(t, int32(0), dev.channels.Load(), dev.id)
	}
	assert.Empty(t, h.svc.served)

	h.store.put(p.door)
	s, err := h.svc.OpenForPeer(context.Background(), p.peerOpen())
	require.NoError(t, err)
	assert.Equal(t, int32(1), p.exit.channels.Load())
	p.exit.mu.Lock()
	assert.Equal(t, sharedoors.ExitOpen{V: 1, DoorID: "d1", EntryName: p.entry.id + "-name", ConnectionID: "door-1"}, p.exit.exitOpens[0],
		"the names come from here, not from the caller")
	p.exit.mu.Unlock()
	require.NoError(t, s.Close())
	assert.Empty(t, h.svc.served)
}

// A node that was broken into can open a door's stream, and gets no further than the exit client's handshake.
func TestOpenForPeerHostileNode(t *testing.T) {
	h := newHarness(t)
	p := h.pair("d1")
	for name, alpn := range map[string]string{"a key of its own": session.ALPNDoor, "a person's ALPN": session.ALPNPerson} {
		s, err := h.svc.OpenForPeer(context.Background(), p.peerOpen())
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err = session.Dial(ctx, s, session.DialOptions{Key: newKey(t), PeerKey: p.exit.key.Fingerprint(), ALPN: alpn,
			Hello: session.Hello{Target: p.echo.addr}})
		cancel()
		assert.Error(t, err, name)
		_ = s.Close()
	}
	assert.Equal(t, int32(0), p.exit.dials.Load())
	assert.Equal(t, int32(0), p.echo.dials.Load())
}

// peerOf is the ExitOpener to another node's service, as server/peer's without the network.
type peerOf struct {
	node  *Service
	calls int
}

func (r *peerOf) OpenExit(ctx context.Context, d Door, source netip.Addr, req sharedoors.ExitOpen) (io.ReadWriteCloser, error) {
	r.calls++
	return r.node.OpenForPeer(context.WithoutCancel(ctx), PeerOpen{Tenant: d.TenantID, DoorID: d.ID, EntryClientID: d.EntryClientID,
		ConnectionID: req.ConnectionID, SourceIP: source.String()})
}

// twoServices are two nodes on one store, the entry of a door on a and its exit on b.
func twoServices(t *testing.T) (a, b *harness, p *pair, remote *peerOf) {
	b = newHarness(t)
	remote = &peerOf{node: b.svc}
	a = newHarness(t, func(o *ServiceOptions) {
		o.Store = b.store
		o.Opener = &NodeOpener{Clients: o.Clients, Remote: remote}
	})
	a.store = b.store
	p = &pair{entry: a.connect(testTenant, "entry", takesDoors), exit: b.connect(testTenant, "exit", takesDoors), echo: newEcho(t)}
	p.door = Door{TenantID: testTenant, ID: "d1", Name: "d1", EntryClientID: "entry", Listen: "192.0.2.20:11112",
		Sources: []string{"192.0.2.0/24"}, ExitClientID: "exit", Target: p.echo.addr, Enabled: true}
	a.store.put(p.door)
	p.exit.allowExit(p.echo.addr, p.entry)
	return a, b, p, remote
}

func TestDoorAcrossServices(t *testing.T) {
	a, b, p, remote := twoServices(t)
	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	roundTrip(t, c.conn, payloadWithMarker(256<<10))
	assert.Equal(t, 1, a.svc.Open(p.door))
	assert.Equal(t, 0, b.svc.Open(p.door), "counted on the entry's node only")
	_ = c.conn.Close()
	rows := a.endedRows(1)
	require.Len(t, rows, 1)
	assert.Equal(t, "allowed", string(rows[0].Status))
	assert.Empty(t, b.rowsNow(), "recorded on the entry's node only")
	for _, h := range []*harness{a, b} {
		log, err := os.ReadFile(h.logFile)
		require.NoError(t, err)
		assert.NotContains(t, string(log), marker)
	}

	// a change that reaches only the exit's node ends the stream there
	c, err = p.open("192.0.2.31")
	require.NoError(t, err)
	off := p.door
	off.Enabled = false
	a.store.put(off)
	b.svc.Recheck(tenantCtx(), "d1")
	assert.True(t, ended(c.conn, time.Second))
	_ = c.conn.Close() // as a real entry client does at an end without TLS's
	a.endedRows(2)

	// an exit connected to the entry's node is reached there, whatever other nodes say
	a.store.put(p.door)
	calls := remote.calls
	here := a.connectKey(testTenant, "exit", takesDoors, p.exit.key, nil)
	here.allowExit(p.echo.addr, p.entry)
	c, err = p.open("192.0.2.31")
	require.NoError(t, err)
	defer c.conn.Close()
	assert.Equal(t, calls, remote.calls)
	assert.Equal(t, int32(1), here.channels.Load())
}

// fakeCluster records what the service asks of the other nodes.
type fakeCluster struct {
	mu      sync.Mutex
	changed []string
	asked   [][]string
	states  map[string]EntryState
	block   chan struct{}
}

func (c *fakeCluster) Changed(ctx context.Context, id string) {
	tid, _ := tenant.FromContext(ctx)
	c.mu.Lock()
	c.changed = append(c.changed, string(tid)+"/"+id)
	c.mu.Unlock()
	if c.block != nil {
		<-c.block
	}
}

func (c *fakeCluster) EntryStates(_ context.Context, list []Door) map[string]EntryState {
	c.mu.Lock()
	defer c.mu.Unlock()
	var ids []string
	for _, d := range list {
		ids = append(ids, d.ID)
	}
	c.asked = append(c.asked, ids)
	return c.states
}

// An API process asks the other nodes once for the whole list; a door without an answer says so, and only when nothing
// before the entry's answer is wrong.
func TestStatusesInACluster(t *testing.T) {
	cl := &fakeCluster{states: map[string]EntryState{}}
	h := newHarness(t, func(o *ServiceOptions) { o.Cluster = cl })
	p := h.pair("d1")
	configured(p)
	// what an API process knows of clients connected to other nodes: the record, without a connection
	for _, dev := range []*device{p.entry, p.exit} {
		dev.client.SetConnection(nil)
	}
	mk := func(id string, change func(*Door)) Door {
		d := p.door
		d.ID, d.TenantID = id, ""
		if change != nil {
			change(&d)
		}
		return d
	}
	list := []Door{mk("d1", nil), mk("silent", nil), mk("off", func(d *Door) { d.Enabled = false }),
		mk("gone", func(d *Door) { d.EntryClientID = "gone" }), mk("unanswered", nil)}
	cl.states["d1"] = EntryState{Reply: &sharedoors.Status{ID: "d1", State: sharedoors.StateListening}, Open: 4}
	cl.states["unanswered"] = EntryState{}

	got := h.svc.Statuses(tenantCtx(), list)
	require.Len(t, got, 5)
	assert.Equal(t, [][]string{{"d1", "silent", "off", "gone", "unanswered"}}, cl.asked)
	assert.Equal(t, StatusListening, got[0].Status, got[0].Detail)
	assert.Equal(t, 4, got[0].Open)
	assert.Equal(t, StatusError, got[1].Status)
	assert.Contains(t, got[1].Detail, "the server couldn't ask the node of the entry device")
	assert.Equal(t, StatusDisabled, got[2].Status)
	assert.Equal(t, StatusEntryOffline, got[3].Status)
	assert.Equal(t, StatusError, got[4].Status)
	assert.Contains(t, got[4].Detail, "hasn't answered")
	assert.Equal(t, got[1], h.svc.Status(tenantCtx(), list[1]))

	// an entry connected here needs no question
	here := h.pair("d2")
	cl.asked = nil
	h.svc.Statuses(tenantCtx(), []Door{here.door})
	assert.Empty(t, cl.asked)
}

// configured gives p's clients the configurations that match p's door.
func configured(p *pair) {
	for _, c := range []*clientdata.Client{p.entry.client, p.exit.client} {
		c.Version = FirstClientVersion
		c.ClientConfiguration = &clientconfig.Config{Doors: clientconfig.DoorsConfig{Enabled: true,
			Entry: []clientconfig.DoorEntry{{Listen: p.door.Listen, Target: p.door.Target, ExitKey: p.exit.key.Fingerprint()}},
			Exit:  []clientconfig.DoorExit{{Target: p.door.Target, EntryKeys: []string{p.entry.key.Fingerprint()}}}}}
	}
}

func TestStatesHere(t *testing.T) {
	h := newHarness(t)
	p := h.pair("d1")
	p.entry.putReply = func(sharedoors.Put) sharedoors.PutReply {
		return sharedoors.PutReply{Doors: []sharedoors.Status{{ID: "d1", State: sharedoors.StateListening}}}
	}
	ids := []string{"d1", "elsewhere", "unknown"}
	elsewhere := p.door
	elsewhere.ID, elsewhere.EntryClientID = "elsewhere", "not-here"
	h.store.put(elsewhere)
	assert.Equal(t, map[string]EntryState{"d1": {Entries: map[string]EntryReply{p.entry.id: {}}}}, h.svc.StatesHere(tenantCtx(), ids), "not synced yet")
	h.svc.Sync(tenantCtx(), p.entry.id)
	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	defer c.conn.Close()
	listening := &sharedoors.Status{ID: "d1", State: sharedoors.StateListening}
	assert.Equal(t, map[string]EntryState{"d1": {Reply: listening, Open: 1, Entries: map[string]EntryReply{p.entry.id: {Reply: listening, Open: 1}}}},
		h.svc.StatesHere(tenantCtx(), ids))
	assert.Empty(t, h.svc.StatesHere(tenant.WithID(context.Background(), "t2"), ids), "another organization")
}

// forgetful is a DeviceStore that answers with what it read first until it is told to forget it.
type forgetful struct {
	StoreDevices
	mu   sync.Mutex
	kept map[string]*Door
}

func (f *forgetful) Door(ctx context.Context, id string) (*Door, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d, ok := f.kept[id]; ok {
		return d, nil
	}
	d, err := f.StoreDevices.Door(ctx, id)
	f.kept[id] = d
	return d, err
}

func (f *forgetful) Forget(_ tenant.ID, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.kept, id)
}

// A change goes to the other nodes while this one still waits for its entry client, and a device process reads the door
// again, not from what it kept.
func TestChangedInACluster(t *testing.T) {
	cl := &fakeCluster{block: make(chan struct{})}
	h := newHarness(t, func(o *ServiceOptions) {
		o.Cluster = cl
		o.Devices = &forgetful{StoreDevices: StoreDevices{Store: o.Store}, kept: map[string]*Door{}}
		o.Store = nil
	})
	p := h.pair("d1")
	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	off := p.door
	off.Enabled = false
	h.store.put(off)
	done := make(chan struct{})
	go func() { h.svc.Changed(tenantCtx(), "d1"); close(done) }()
	assert.True(t, ended(c.conn, time.Second), "the other nodes hold up nothing here")
	close(cl.block)
	<-done
	assert.Equal(t, []string{string(testTenant) + "/d1"}, cl.changed)

	h.svc.ChangedHere(tenantCtx(), "d1")
	h.svc.Recheck(tenantCtx(), "d1")
	assert.Len(t, cl.changed, 1, "a change another node told isn't passed on")
}

// A change that never reached this node is caught by the timer.
func TestTimerCatchesMissedChange(t *testing.T) {
	a, b, p, _ := twoServices(t)
	tick := make(chan time.Time)
	a.svc.recheckTick = tick
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.svc.Run(ctx)
	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	assert.Len(t, b.svc.served, 1)
	off := p.door
	off.Enabled = false
	a.store.put(off)
	assert.True(t, alive(c.conn, time.Second), "nobody told it")
	tick <- time.Now()
	assert.True(t, ended(c.conn, time.Second))
}

// The entry's and the exit's name and key come from the stored record where the client isn't connected, read once.
func TestStoredName(t *testing.T) {
	reads := 0
	h := newHarness(t, func(o *ServiceOptions) {
		o.StoredClient = func(_ context.Context, id string) (string, string) {
			reads++
			if id == "pacs" {
				return "pacs-gateway", "SHA256:XXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX"
			}
			return "", ""
		}
	})
	assert.Equal(t, "pacs-gateway", h.svc.clientName(tenantCtx(), "pacs"))
	assert.Equal(t, "pacs-gateway", h.svc.clientName(tenantCtx(), "pacs"))
	assert.Equal(t, "SHA256:XXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX", h.svc.clientKeyOf(tenantCtx(), "pacs"))
	assert.Equal(t, "unknown", h.svc.clientName(tenantCtx(), "unknown"))
	assert.Equal(t, "", h.svc.clientKeyOf(tenantCtx(), "unknown"))
	assert.Equal(t, 2, reads)
}

var errNoNode = errors.New("no node")

// A failing read of the door refuses, and sends nothing.
func TestOpenForPeerReadFails(t *testing.T) {
	h := newHarness(t, func(o *ServiceOptions) { o.Devices = failingDevices{} })
	p := h.pair("d1")
	_, err := h.svc.OpenForPeer(context.Background(), p.peerOpen())
	assert.ErrorIs(t, err, ErrRefused)
	assert.Equal(t, int32(0), p.exit.channels.Load())
}

type failingDevices struct{}

func (failingDevices) EntryDoors(context.Context, string) ([]Door, error) { return nil, errNoNode }
func (failingDevices) Door(context.Context, string) (*Door, error)        { return nil, errNoNode }

// racingDevices applies a change after the first read of a door and before it answers that read with the door as it was.
// The reads after it fail with err when that is set.
type racingDevices struct {
	StoreDevices
	once   sync.Once
	change func()
	err    error
}

func (r *racingDevices) Door(ctx context.Context, id string) (*Door, error) {
	d, err := r.StoreDevices.Door(ctx, id)
	first := false
	r.once.Do(func() {
		first = true
		r.change()
	})
	if !first && r.err != nil {
		return nil, r.err
	}
	return d, err
}

// A change between the read of the door and the registration of the connection finds no connection to end: the door is
// read again once the connection is registered, and nothing was sent to the exit by then.
func TestChangeDuringTheSetup(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*Door)
		err    error
	}{
		"off":              {change: func(d *Door) { d.Enabled = false }},
		"source removed":   {change: func(d *Door) { d.Sources = []string{"198.51.100.0/24"} }},
		"other entry":      {change: func(d *Door) { d.EntryClientID = "someone" }},
		"the read failing": {change: func(*Door) {}, err: errors.New("the database is gone")},
	} {
		start := func(t *testing.T) (*harness, *pair) {
			race := &racingDevices{err: tc.err}
			h := newHarness(t, func(o *ServiceOptions) {
				race.StoreDevices = StoreDevices{Store: o.Store}
				o.Devices = race
			})
			p := h.pair("d1")
			race.change = func() {
				d := p.door
				tc.change(&d)
				h.store.put(d)
				h.svc.Recheck(tenantCtx(), "d1")
			}
			return h, p
		}
		check := func(t *testing.T, h *harness, p *pair) {
			require.Eventually(t, func() bool {
				h.svc.mu.Lock()
				defer h.svc.mu.Unlock()
				return len(h.svc.open) == 0 && len(h.svc.served) == 0
			}, 5*time.Second, 5*time.Millisecond, "nothing stays registered")
			assert.Equal(t, int32(0), p.exit.channels.Load(), "nothing is sent to the exit")
		}
		t.Run("entry, "+name, func(t *testing.T) {
			h, p := start(t)
			_, err := p.open("192.0.2.31")
			requireRejected(t, err, ssh.Prohibited, CodeNotAllowed)
			check(t, h, p)
		})
		t.Run("peer, "+name, func(t *testing.T) {
			h, p := start(t)
			s, err := h.svc.OpenForPeer(context.Background(), p.peerOpen())
			if err == nil {
				_ = s.Close()
			}
			require.ErrorIs(t, err, ErrRefused)
			check(t, h, p)
		})
	}
}
