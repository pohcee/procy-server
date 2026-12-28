package doors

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
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	chshare "github.com/pohcee/procy-server/share"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// The harness: a Service with in-memory doors and clients, and devices that play the entry and the exit client with
// share/session over real SSH connections (the fakes of task C2 until client/doors lands).

const testTenant tenant.ID = "t1"

type memStore struct {
	mu    sync.Mutex
	doors map[string]Door
}

func newMemStore() *memStore { return &memStore{doors: map[string]Door{}} }

func (m *memStore) tid(ctx context.Context) (tenant.ID, error) { return tenant.FromContext(ctx) }

func (m *memStore) put(d Door) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d.TenantID == "" {
		d.TenantID = testTenant
	}
	m.doors[d.ID] = d
}

func (m *memStore) List(ctx context.Context) ([]Door, error) {
	tid, err := m.tid(ctx)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Door
	for _, d := range m.doors {
		if d.TenantID == tid {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *memStore) ListByClient(ctx context.Context, clientID string) ([]Door, error) {
	all, err := m.List(ctx)
	var out []Door
	for _, d := range all {
		if d.HasDevice(clientID) {
			out = append(out, d)
		}
	}
	return out, err
}

func (m *memStore) Get(ctx context.Context, id string) (*Door, error) {
	tid, err := m.tid(ctx)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.doors[id]
	if !ok || d.TenantID != tid {
		return nil, nil
	}
	return &d, nil
}

func (m *memStore) Insert(_ context.Context, d *Door) error { m.put(*d); return nil }
func (m *memStore) Update(_ context.Context, d *Door) (bool, error) {
	m.put(*d)
	return true, nil
}
func (m *memStore) UpdateFrom(ctx context.Context, d *Door, _ time.Time) (bool, error) {
	return m.Update(ctx, d)
}
func (m *memStore) Delete(_ context.Context, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.doors[id]
	delete(m.doors, id)
	return ok, nil
}

type memClients struct {
	mu sync.Mutex
	m  map[clientKey]*clientdata.Client
}

func (c *memClients) GetActiveByID(ctx context.Context, id string) (*clientdata.Client, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m[clientKey{tid, id}], nil
}

func (c *memClients) GetByID(ctx context.Context, id string) (*clientdata.Client, error) {
	return c.GetActiveByID(ctx, id)
}

func (c *memClients) remove(tid tenant.ID, id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, clientKey{tid, id})
}

type memWriter struct {
	mu  sync.Mutex
	got map[string]tunnelactivity.Connection
}

func (w *memWriter) Write(_ context.Context, cs []tunnelactivity.Connection) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, c := range cs {
		w.got[c.Key] = c
	}
	return nil
}

type memUsage struct {
	mu   sync.Mutex
	recs []metering.Record
}

func (u *memUsage) WriteUsage(_ context.Context, recs []metering.Record) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.recs = append(u.recs, recs...)
	return nil
}

type harness struct {
	t       *testing.T
	store   *memStore
	clients *memClients
	rec     *tunnelactivity.Recorder
	rows    *memWriter
	meter   *metering.Meter
	usage   *memUsage
	svc     *Service
	logFile string
}

type harnessOption func(*ServiceOptions)

func newHarness(t *testing.T, opts ...harnessOption) *harness {
	t.Helper()
	h := &harness{t: t, store: newMemStore(), clients: &memClients{m: map[clientKey]*clientdata.Client{}},
		rows: &memWriter{got: map[string]tunnelactivity.Connection{}}, usage: &memUsage{}}
	h.rec = tunnelactivity.New(tunnelactivity.Options{NodeID: "n1", Writer: h.rows})
	h.meter = metering.New(metering.Options{Node: "n1", Writer: h.usage})
	h.logFile = filepath.Join(t.TempDir(), "doors.log")
	f, err := os.Create(h.logFile)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	o := ServiceOptions{Store: h.store, Clients: h.clients, Meter: h.meter, Activity: h.rec,
		Limits: Limits{SetupTimeout: 5 * time.Second},
		Log:    logger.NewLogger("doors", logger.LogOutput{File: f}, logger.LogLevelDebug)}
	for _, opt := range opts {
		opt(&o)
	}
	h.svc, err = NewService(o)
	require.NoError(t, err)
	return h
}

// rowsNow flushes the recorder and returns its rows.
func (h *harness) rowsNow() []tunnelactivity.Connection {
	h.rec.Flush(context.Background(), true)
	h.rows.mu.Lock()
	defer h.rows.mu.Unlock()
	out := make([]tunnelactivity.Connection, 0, len(h.rows.got))
	for _, c := range h.rows.got {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.Before(out[j].StartedAt) })
	return out
}

// endedRows waits for n rows that have ended.
func (h *harness) endedRows(n int) []tunnelactivity.Connection {
	h.t.Helper()
	var rows []tunnelactivity.Connection
	require.Eventually(h.t, func() bool {
		rows = h.rowsNow()
		ended := 0
		for _, r := range rows {
			if r.EndedAt != nil {
				ended++
			}
		}
		return ended >= n
	}, 10*time.Second, 20*time.Millisecond)
	return rows
}

var (
	takesDoors = chshare.ConnectionRequest{Name: "", ConnectVersion: 1, DoorsVersion: 1}
	noDoors    = chshare.ConnectionRequest{ConnectVersion: 1}
)

// device is a client connected to the service: the server's side (client) and the device's (conn).
type device struct {
	t      *testing.T
	id     string
	key    session.Key
	client *clientdata.Client
	conn   ssh.Conn

	// the exit's config: target → entry keys
	mu        sync.Mutex
	exits     map[string][]string
	puts      []sharedoors.Put
	putReply  func(sharedoors.Put) sharedoors.PutReply
	refuse    int          // put_doors refused this many more times (a client whose doors aren't ready yet)
	channels  atomic.Int32 // every channel the server opened on this device
	exitOpens []sharedoors.ExitOpen
	dials     atomic.Int32
}

func newKey(t *testing.T) session.Key {
	t.Helper()
	k, err := session.LoadOrCreateKey(filepath.Join(t.TempDir(), "device.key"))
	require.NoError(t, err)
	return k
}

// connect connects a device id of tid with req (DeviceKey filled in when req has ConnectVersion).
func (h *harness) connect(tid tenant.ID, id string, req chshare.ConnectionRequest) *device {
	h.t.Helper()
	return h.connectKey(tid, id, req, newKey(h.t), nil)
}

// connectKey is connect with the device's key; serve, when set, serves the device's side of the connection instead
// of the fakes.
func (h *harness) connectKey(tid tenant.ID, id string, req chshare.ConnectionRequest, key session.Key,
	serve func(conn ssh.Conn, chans <-chan ssh.NewChannel, reqs <-chan *ssh.Request)) *device {
	t := h.t
	t.Helper()
	d := &device{t: t, id: id, key: key, exits: map[string][]string{}}
	if req.ConnectVersion > 0 {
		req.DeviceKey = d.key.Fingerprint()
	}
	req.Name = id + "-name"

	_, hostKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(hostKey)
	require.NoError(t, err)
	sc := &ssh.ServerConfig{NoClientAuth: true}
	sc.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	ready := make(chan struct{})
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		conn, chans, reqs, err := ssh.NewServerConn(c, sc)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		ctx := tenant.WithID(context.Background(), tid)
		d.client = clientdata.NewClientFromConnRequest(ctx, nil, "auth", id, &req, "", "", conn, nil)
		h.clients.mu.Lock()
		h.clients.m[clientKey{tid, id}] = d.client
		h.clients.mu.Unlock()
		close(ready)
		for ch := range chans {
			if ch.ChannelType() == sharedoors.ChannelEntry {
				go h.svc.HandleEntryChannel(d.client, ch)
				continue
			}
			_ = ch.Reject(ssh.UnknownChannelType, "unknown channel type")
		}
	}()
	c, err := net.Dial("tcp", l.Addr().String())
	require.NoError(t, err)
	conn, chans, reqs, err := ssh.NewClientConn(c, "", &ssh.ClientConfig{HostKeyCallback: ssh.FixedHostKey(signer.PublicKey())})
	require.NoError(t, err)
	d.conn = conn
	t.Cleanup(func() { _ = conn.Close() })
	<-ready
	if serve != nil {
		go serve(conn, chans, reqs)
		return d
	}
	go d.serveRequests(reqs)
	go d.serveChannels(chans)
	return d
}

func (d *device) serveRequests(reqs <-chan *ssh.Request) {
	for r := range reqs {
		if r.Type != sharedoors.PutRequestType {
			_ = r.Reply(false, nil)
			continue
		}
		var p sharedoors.Put
		_ = json.Unmarshal(r.Payload, &p)
		d.mu.Lock()
		d.puts = append(d.puts, p)
		if d.refuse > 0 {
			d.refuse--
			d.mu.Unlock()
			_ = r.Reply(false, []byte("not ready"))
			continue
		}
		reply := sharedoors.PutReply{}
		if d.putReply != nil {
			reply = d.putReply(p)
		}
		d.mu.Unlock()
		b, _ := json.Marshal(reply)
		_ = r.Reply(true, b)
	}
}

func (d *device) putCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.puts)
}

// serveChannels plays the exit client: procy-door-exit channels only, with session.Accept and its exits.
func (d *device) serveChannels(chans <-chan ssh.NewChannel) {
	for nc := range chans {
		d.channels.Add(1)
		if nc.ChannelType() != sharedoors.ChannelExit {
			_ = nc.Reject(ssh.UnknownChannelType, "unknown channel type")
			continue
		}
		var o sharedoors.ExitOpen
		if err := json.Unmarshal(nc.ExtraData(), &o); err != nil || o.V != 1 {
			_ = nc.Reject(ssh.ConnectionFailed, "bad data")
			continue
		}
		d.mu.Lock()
		d.exitOpens = append(d.exitOpens, o)
		d.mu.Unlock()
		ch, reqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go ssh.DiscardRequests(reqs)
		go d.exit(ch)
	}
}

func (d *device) exit(ch ssh.Channel) {
	inner, up, err := session.Accept(context.Background(), ch, session.AcceptOptions{
		Key: d.key, ALPN: session.ALPNDoor,
		Check: func(fp string, hello session.Hello) *session.Refused {
			d.mu.Lock()
			defer d.mu.Unlock()
			for _, k := range d.exits[hello.Target] {
				if k == fp {
					return nil
				}
			}
			return &session.Refused{Code: sharedoors.CodeNotConfigured}
		},
		Dial: func(ctx context.Context, target string) (net.Conn, error) {
			d.dials.Add(1)
			var dl net.Dialer
			return dl.DialContext(ctx, "tcp", target)
		},
	})
	if err != nil {
		return
	}
	session.Relay(inner, up.(*net.TCPConn))
}

// allowExit lets entry's key reach target through this exit.
func (d *device) allowExit(target string, entry *device) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.exits[target] = append(d.exits[target], entry.key.Fingerprint())
}

// entryConn is one LAN connection through a door, on the entry's side.
type entryConn struct {
	ch   ssh.Channel
	conn session.Conn
}

// open plays the entry client: a procy-door channel for doorID from source, then session.Dial to exitKey with
// target, then procy-door-result. It returns the channel's open error, or the Dial's.
func (d *device) open(doorID, source, exitKey, target string) (*entryConn, error) {
	data, _ := json.Marshal(sharedoors.EntryOpen{V: 1, DoorID: doorID, SourceIP: source, SourcePort: 40000})
	return d.openRaw(data, exitKey, target, true)
}

func (d *device) openRaw(data []byte, exitKey, target string, sendResult bool) (*entryConn, error) {
	ch, reqs, err := d.conn.OpenChannel(sharedoors.ChannelEntry, data)
	if err != nil {
		return nil, err
	}
	go ssh.DiscardRequests(reqs)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	raw := &resultFirst{Channel: ch}
	conn, err := session.Dial(ctx, raw, session.DialOptions{Key: d.key, PeerKey: exitKey, ALPN: session.ALPNDoor,
		Hello: session.Hello{Target: target}})
	if sendResult {
		res := session.Result{OK: err == nil}
		var refused *session.Refused
		switch {
		case errors.As(err, &refused):
			res.Code = refused.Code
		case err != nil:
			res.Code = "failed"
		}
		b, _ := json.Marshal(res)
		_, _ = ch.SendRequest(sharedoors.ResultRequest, false, b)
	}
	raw.done.Store(true)
	if err != nil {
		_ = ch.Close()
		return nil, err
	}
	return &entryConn{ch: ch, conn: conn}, nil
}

// echo is a target that echoes, counting its connections.
type echo struct {
	addr  string
	dials atomic.Int32
	seen  *capture
}

func newEcho(t *testing.T) *echo {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	e := &echo{addr: l.Addr().String(), seen: &capture{}}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			e.dials.Add(1)
			go func() {
				defer c.Close()
				_, _ = io.Copy(io.MultiWriter(c, e.seen), c)
			}()
		}
	}()
	return e
}

// capture keeps what is written to it.
type capture struct {
	mu  sync.Mutex
	buf []byte
}

func (c *capture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.buf = append(c.buf, p...)
	return len(p), nil
}

func (c *capture) bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.buf...)
}

// roundTrip writes msg through c and reads it back.
func roundTrip(t *testing.T, c session.Conn, msg []byte) {
	t.Helper()
	_, err := c.Write(msg)
	require.NoError(t, err)
	got := make([]byte, len(msg))
	_, err = io.ReadFull(c, got)
	require.NoError(t, err)
	require.Equal(t, msg, got)
}

// alive reports whether c still carries bytes within d.
func alive(c session.Conn, d time.Duration) bool {
	done := make(chan bool, 1)
	go func() {
		if _, err := c.Write([]byte("x")); err != nil {
			done <- false
			return
		}
		b := make([]byte, 1)
		_, err := io.ReadFull(c, b)
		done <- err == nil
	}()
	select {
	case ok := <-done:
		return ok
	case <-time.After(d):
		return false
	}
}

// ended reports whether c ends (a read error) within d.
func ended(c session.Conn, d time.Duration) bool {
	done := make(chan struct{})
	go func() {
		b := make([]byte, 64)
		for {
			if _, err := c.Read(b); err != nil {
				close(done)
				return
			}
		}
	}()
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}

// pair is an entry and an exit with a door between them to an echo target, the keys exchanged.
type pair struct {
	entry, exit *device
	echo        *echo
	door        Door
}

func (h *harness) pair(id string) *pair {
	h.t.Helper()
	p := &pair{entry: h.connect(testTenant, id+"-entry", takesDoors), exit: h.connect(testTenant, id+"-exit", takesDoors),
		echo: newEcho(h.t)}
	p.door = Door{TenantID: testTenant, ID: id, Name: "door " + id, EntryClientID: p.entry.id, Listen: "192.0.2.20:11112",
		Sources: []string{"192.0.2.0/24"}, ExitClientID: p.exit.id, Target: p.echo.addr, Enabled: true}
	h.store.put(p.door)
	p.exit.allowExit(p.echo.addr, p.entry)
	return p
}

// open opens a connection through p's door from source, with the right key and target.
func (p *pair) open(source string) (*entryConn, error) {
	return p.entry.open(p.door.ID, source, p.exit.key.Fingerprint(), p.echo.addr)
}

// resultFirst is the channel during the setup: a Close of the setup's own failure waits until the result has been
// sent (as client/connect.go's).
type resultFirst struct {
	ssh.Channel
	done atomic.Bool
}

func (r *resultFirst) Close() error {
	if !r.done.Load() {
		return nil
	}
	return r.Channel.Close()
}

func tenantCtx() context.Context { return tenant.WithID(context.Background(), testTenant) }
