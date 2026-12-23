package doors

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/session"
)

// shortTimings makes the failover's timings short for one test.
func shortTimings(t *testing.T) {
	t.Helper()
	old := []time.Duration{attemptTimeout, coolFirst, coolMax, roundFirst, roundMax, pingEvery, pingTimeout, slowAfter}
	attemptTimeout, coolFirst, coolMax, roundFirst, roundMax = 400*time.Millisecond, 300*time.Millisecond, time.Second,
		50*time.Millisecond, 200*time.Millisecond
	pingEvery, pingTimeout, slowAfter = 20*time.Millisecond, 150*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() {
		attemptTimeout, coolFirst, coolMax, roundFirst, roundMax, pingEvery, pingTimeout, slowAfter = old[0], old[1], old[2],
			old[3], old[4], old[5], old[6], old[7]
	})
}

// routedExit is one exit device behind a routeConn: offline (the server refuses), or a fakeExit.
type routedExit struct {
	id      string
	key     session.Key
	offline atomic.Bool  // the server answers exit_offline
	silent  atomic.Bool  // the server opens the channel, but nothing ever answers
	reject  atomic.Value // string: the server rejects with this code
	exit    *fakeExit    // the exit client
	target  *echoTarget  // its target
	opened  atomic.Int32 // channels opened to it
	written atomic.Int64 // bytes the entry wrote to its channels
}

// routeConn is a server with failover, as the entry sees it: it opens the exit an EntryOpen names.
type routeConn struct {
	t     *testing.T
	exits map[string]*routedExit
	first string // the exit of a v1 EntryOpen

	mu     sync.Mutex
	opened []doors.EntryOpen
	chans  []*fakeChannel
	pings  chan struct{} // when set, a ping waits for it
	closed atomic.Bool
}

func (c *routeConn) Close() error { c.closed.Store(true); return nil }

func (c *routeConn) OpenChannel(name string, data []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	if name != doors.ChannelEntry {
		return nil, nil, errors.New("not a door channel")
	}
	var o doors.EntryOpen
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&o); err != nil {
		return nil, nil, err
	}
	c.mu.Lock()
	c.opened = append(c.opened, o)
	c.mu.Unlock()
	id := o.ExitID
	if o.V == doors.Version {
		id = c.first
	}
	x := c.exits[id]
	switch {
	case x == nil:
		return nil, nil, &ssh.OpenChannelError{Reason: ssh.Prohibited, Message: doors.RejectExitUnknown}
	case x.offline.Load():
		return nil, nil, &ssh.OpenChannelError{Reason: ssh.ConnectionFailed, Message: doors.RejectExitOffline}
	}
	if code, _ := x.reject.Load().(string); code != "" {
		return nil, nil, &ssh.OpenChannelError{Reason: ssh.Prohibited, Message: code}
	}
	x.opened.Add(1)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	defer l.Close()
	a, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		return nil, nil, err
	}
	b, err := l.Accept()
	if err != nil {
		return nil, nil, err
	}
	ch := &fakeChannel{c: a, results: make(chan session.Result, 4), closed: make(chan struct{})}
	c.mu.Lock()
	c.chans = append(c.chans, ch)
	c.mu.Unlock()
	go func() {
		<-ch.closed
		x.written.Add(ch.written.Load())
	}()
	if x.silent.Load() {
		go func() { _, _ = io.Copy(io.Discard, b) }()
	} else {
		go x.exit.serve(b)
	}
	reqs := make(chan *ssh.Request)
	close(reqs)
	return ch, reqs, nil
}

func (c *routeConn) SendRequest(name string, _ bool, _ []byte) (bool, []byte, error) {
	c.mu.Lock()
	wait := c.pings
	c.mu.Unlock()
	if name == "ping" && wait != nil {
		<-wait
	}
	return true, nil, nil
}

func (c *routeConn) exitIDs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, 0, len(c.opened))
	for _, o := range c.opened {
		out = append(out, o.ExitID)
	}
	return out
}

func (c *routeConn) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.opened = nil
}

// failoverEnv is an entry with a door to two exits, A (first) and B, each with its own echo target.
type failoverEnv struct {
	m        *Manager
	log      func() string
	conn     *routeConn
	a, b     *routedExit
	listen   string
	target   string
	entryKey session.Key
}

func newFailoverEnv(t *testing.T) *failoverEnv {
	t.Helper()
	shortTimings(t)
	e := &failoverEnv{listen: freeAddr(t, "127.0.0.1"), entryKey: newKey(t)}
	// both exits dial "the" target: each its own echo target, to see where the bytes went
	e.target = "127.0.0.1:5432"
	mk := func(id string) *routedExit {
		x := &routedExit{id: id, key: newKey(t), target: newEchoTarget(t)}
		x.exit = newFakeExit(x.key, x.target.addr, e.entryKey.Fingerprint())
		return x
	}
	e.a, e.b = mk("exit-a"), mk("exit-b")
	cfg := clientconfig.DoorsConfig{Enabled: true, Entry: []clientconfig.DoorEntry{{
		Listen: e.listen, Target: e.target, ExitKey: e.a.key.Fingerprint(), ExitKeys: []string{e.b.key.Fingerprint()}}}}
	e.m, e.log = newManager(t, cfg, e.entryKey)
	e.conn = &routeConn{t: t, exits: map[string]*routedExit{"exit-a": e.a, "exit-b": e.b}, first: "exit-a"}
	return e
}

func (e *failoverEnv) def() doors.Definition {
	return doors.Definition{ID: "d1", Name: "database", Listen: e.listen, Target: e.target, Sources: []string{"127.0.0.1"},
		ExitName: "a", Exits: []doors.Exit{{ID: "exit-a", Name: "a", Key: e.a.key.Fingerprint()},
			{ID: "exit-b", Name: "b", Key: e.b.key.Fingerprint()}}}
}

func (e *failoverEnv) start(t *testing.T, conn Conn, version int) {
	t.Helper()
	e.m.Connected(conn, version)
	r, err := e.m.PutOn(conn, doors.Put{Doors: []doors.Definition{e.def()}})
	require.NoError(t, err)
	require.Equal(t, doors.StateListening, r.Doors[0].State, r.Doors[0].Detail)
}

func TestFailoverToTheNextExit(t *testing.T) {
	e := newFailoverEnv(t)
	e.start(t, e.conn, doors.VersionFailover)

	assert.Equal(t, []byte("one"), lanEcho(t, e.listen, []byte("one")))
	assert.Equal(t, []string{"exit-a"}, e.conn.exitIDs(), "the first exit first")
	e.conn.mu.Lock()
	assert.Equal(t, doors.VersionFailover, e.conn.opened[0].V)
	e.conn.mu.Unlock()

	// A goes away: the next connection tries it, then B
	e.a.offline.Store(true)
	e.conn.reset()
	assert.Equal(t, []byte("two"), lanEcho(t, e.listen, []byte("two")))
	assert.Equal(t, []string{"exit-a", "exit-b"}, e.conn.exitIDs())
	// while A cools down, B is tried first
	e.conn.reset()
	assert.Equal(t, []byte("three"), lanEcho(t, e.listen, []byte("three")))
	assert.Equal(t, []string{"exit-b"}, e.conn.exitIDs())
	assert.Equal(t, "twothree", e.b.target.got.String())

	// A is back: after its cooldown it is first again, and stays first
	e.a.offline.Store(false)
	time.Sleep(coolFirst + 50*time.Millisecond)
	e.conn.reset()
	assert.Equal(t, []byte("four"), lanEcho(t, e.listen, []byte("four")))
	assert.Equal(t, []byte("five"), lanEcho(t, e.listen, []byte("five")))
	assert.Equal(t, []string{"exit-a", "exit-a"}, e.conn.exitIDs())
	assert.Contains(t, e.log(), "the exit a works again")
}

// An exit whose target refuses, whose config lacks the key, or that is another device: the next one, at once.
func TestFailoverOnExitRefusals(t *testing.T) {
	for name, set := range map[string]func(e *failoverEnv){
		"target refuses":      func(e *failoverEnv) { e.a.exit.target = freeAddr(t, "127.0.0.1") },
		"not configured":      func(e *failoverEnv) { e.a.exit.entryKeys = nil },
		"another device":      func(e *failoverEnv) { e.a.exit.key = newKey(t) },
		"exit not ready":      func(e *failoverEnv) { e.a.reject.Store(doors.RejectExitNotReady) },
		"unknown to the door": func(e *failoverEnv) { delete(e.conn.exits, "exit-a") },
	} {
		t.Run(name, func(t *testing.T) {
			e := newFailoverEnv(t)
			set(e)
			e.start(t, e.conn, doors.VersionFailover)
			t0 := time.Now()
			assert.Equal(t, []byte("hello"), lanEcho(t, e.listen, []byte("hello")))
			assert.Less(t, time.Since(t0), attemptTimeout, "it waited for a timeout")
			assert.Equal(t, []string{"exit-a", "exit-b"}, e.conn.exitIDs())
			assert.Equal(t, int32(0), e.a.target.conns.Load())
		})
	}
}

// An exit that never answers (its connection is dead, but nobody noticed yet): the next one after attemptTimeout,
// and the application's bytes, sent at once, reach only that one, once.
func TestFailoverSilentExitNeverTwice(t *testing.T) {
	e := newFailoverEnv(t)
	e.a.silent.Store(true)
	e.start(t, e.conn, doors.VersionFailover)

	msg := bytes.Repeat([]byte("INVOICE-MARKER "), 64<<10/15)
	t0 := time.Now()
	got := lanEcho(t, e.listen, msg)
	took := time.Since(t0)
	assert.Equal(t, msg, got)
	assert.GreaterOrEqual(t, took, attemptTimeout)
	assert.Less(t, took, 2*attemptTimeout)
	assert.Equal(t, []string{"exit-a", "exit-b"}, e.conn.exitIDs())
	require.Eventually(t, func() bool { return e.a.written.Load() > 0 }, time.Second, 10*time.Millisecond)
	assert.Less(t, e.a.written.Load(), int64(4<<10), "LAN bytes went to the silent exit")
	assert.Equal(t, msg, e.b.target.got.Bytes(), "the bytes reached B's target once")
	assert.Equal(t, int32(0), e.a.target.conns.Load())

	// the next connection goes to B at once
	e.conn.reset()
	t0 = time.Now()
	assert.Equal(t, []byte("x"), lanEcho(t, e.listen, []byte("x")))
	assert.Less(t, time.Since(t0), attemptTimeout/2)
	assert.Equal(t, []string{"exit-b"}, e.conn.exitIDs())
}

// While a connection waits for an exit that doesn't answer, new connections don't wait for it too: once it has been
// silent for slowAfter, they try the other exits first.
func TestSlowExitTriedLast(t *testing.T) {
	e := newFailoverEnv(t)
	e.a.silent.Store(true)
	e.start(t, e.conn, doors.VersionFailover)
	first := make(chan []byte)
	go func() { first <- lanEcho(t, e.listen, []byte("first")) }()
	require.Eventually(t, func() bool { return e.a.opened.Load() == 1 }, time.Second, 5*time.Millisecond)
	time.Sleep(slowAfter + 50*time.Millisecond)

	t0 := time.Now()
	assert.Equal(t, []byte("second"), lanEcho(t, e.listen, []byte("second")))
	assert.Less(t, time.Since(t0), attemptTimeout/2, "it didn't wait for A")
	assert.Equal(t, int32(1), e.a.opened.Load(), "A wasn't asked again while it doesn't answer")
	assert.Equal(t, []byte("first"), <-first, "the first one went on to B after its attempt's time")
}

// The exit answers after its target accepted, but the entry gave up before: the target saw a connection without
// data, and the bytes went to the other exit.
func TestFailoverLateAnswerCarriesNothing(t *testing.T) {
	e := newFailoverEnv(t)
	e.a.exit.hold = make(chan struct{})
	e.start(t, e.conn, doors.VersionFailover)
	late := attemptTimeout + 100*time.Millisecond // read here: the goroutine may outlive the test's timings
	go func() {
		<-e.a.exit.checked
		time.Sleep(late)
		close(e.a.exit.hold)
	}()
	msg := []byte("only once")
	assert.Equal(t, msg, lanEcho(t, e.listen, msg))
	time.Sleep(200 * time.Millisecond)
	e.a.target.mu.Lock()
	assert.Empty(t, e.a.target.got.Bytes())
	e.a.target.mu.Unlock()
	assert.Equal(t, msg, e.b.target.got.Bytes())
}

// The door's own refusals apply to every exit: one attempt, and the LAN connection ends.
func TestDoorRefusalNotRetried(t *testing.T) {
	for _, code := range []string{doors.RejectNotAllowed, doors.RejectLimit, doors.RejectTransferLimit} {
		t.Run(code, func(t *testing.T) {
			e := newFailoverEnv(t)
			e.a.reject.Store(code)
			e.start(t, e.conn, doors.VersionFailover)
			assert.True(t, lanClosed(t, e.listen))
			assert.Equal(t, []string{"exit-a"}, e.conn.exitIDs())
			assert.Equal(t, int32(0), e.b.opened.Load())
		})
	}
}

// One exit that is reconnecting (a node update, the daily reconnect): new connections wait for it within the setup
// time instead of failing.
func TestRetryRoundsWhileExitReconnects(t *testing.T) {
	e := newFailoverEnv(t)
	e.start(t, e.conn, doors.VersionFailover)
	e.a.offline.Store(true)
	e.b.offline.Store(true)
	go func() {
		time.Sleep(600 * time.Millisecond)
		e.b.offline.Store(false)
	}()
	t0 := time.Now()
	assert.Equal(t, []byte("waited"), lanEcho(t, e.listen, []byte("waited")))
	assert.GreaterOrEqual(t, time.Since(t0), 600*time.Millisecond)
	assert.Greater(t, len(e.conn.exitIDs()), 4)

	// targets that refuse aren't waited for
	e.a.offline.Store(false)
	e.a.exit.target = freeAddr(t, "127.0.0.1")
	e.b.exit.target = freeAddr(t, "127.0.0.1")
	e.conn.reset()
	t0 = time.Now()
	assert.True(t, lanClosed(t, e.listen))
	assert.Less(t, time.Since(t0), 2*time.Second)
}

// The attempts of one LAN connection share a conn_id; another connection has another.
func TestAttemptsShareTheConnID(t *testing.T) {
	e := newFailoverEnv(t)
	e.start(t, e.conn, doors.VersionFailover)
	e.a.offline.Store(true)
	assert.Equal(t, []byte("one"), lanEcho(t, e.listen, []byte("one")))
	assert.Equal(t, []byte("two"), lanEcho(t, e.listen, []byte("two")))
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	require.Len(t, e.conn.opened, 3) // A, B; then B (A cools down)
	assert.NotEmpty(t, e.conn.opened[0].ConnID)
	assert.LessOrEqual(t, len(e.conn.opened[0].ConnID), doors.MaxConnID)
	assert.Equal(t, e.conn.opened[0].ConnID, e.conn.opened[1].ConnID)
	assert.NotEqual(t, e.conn.opened[0].ConnID, e.conn.opened[2].ConnID)
}

// An outage longer than the reconnect grace isn't waited for: each connection tries each exit once and closes, as
// before failover. With reconnect_grace = 0 that is so from the start (#41 M1).
func TestLongOutageNotWaitedFor(t *testing.T) {
	e := newFailoverEnv(t)
	e.m.grace = 300 * time.Millisecond
	e.start(t, e.conn, doors.VersionFailover)
	e.a.offline.Store(true)
	e.b.offline.Store(true)
	t0 := time.Now()
	assert.True(t, lanClosed(t, e.listen))
	assert.GreaterOrEqual(t, time.Since(t0), 250*time.Millisecond, "a young outage is waited for")

	time.Sleep(100 * time.Millisecond) // now older than the grace
	e.conn.reset()
	t0 = time.Now()
	assert.True(t, lanClosed(t, e.listen))
	assert.Less(t, time.Since(t0), 150*time.Millisecond)
	assert.Len(t, e.conn.exitIDs(), 2, "each exit once")

	// a success ends the outage: the next one is young again
	e.b.offline.Store(false)
	assert.Equal(t, []byte("ok"), lanEcho(t, e.listen, []byte("ok")))
	e.b.offline.Store(true)
	e.conn.reset()
	t0 = time.Now()
	assert.True(t, lanClosed(t, e.listen))
	assert.GreaterOrEqual(t, time.Since(t0), 250*time.Millisecond)
}

func TestNoGraceNoWait(t *testing.T) {
	e := newFailoverEnv(t)
	e.m.grace = 0
	e.start(t, e.conn, doors.VersionFailover)
	e.a.offline.Store(true)
	e.b.offline.Store(true)
	t0 := time.Now()
	assert.True(t, lanClosed(t, e.listen))
	assert.Less(t, time.Since(t0), 150*time.Millisecond)
	assert.Len(t, e.conn.exitIDs(), 2)
}

// Only the exits whose keys the entry's own config has are used, whatever the server lists.
func TestOnlyConfiguredExits(t *testing.T) {
	e := newFailoverEnv(t)
	stranger := &routedExit{id: "exit-x", key: newKey(t), target: newEchoTarget(t)}
	stranger.exit = newFakeExit(stranger.key, stranger.target.addr, e.entryKey.Fingerprint())
	e.conn.exits["exit-x"] = stranger
	e.m.Connected(e.conn, doors.VersionFailover)
	d := e.def()
	d.Exits = append([]doors.Exit{{ID: "exit-x", Name: "x", Key: stranger.key.Fingerprint()}}, d.Exits...)
	r, err := e.m.PutOn(e.conn, doors.Put{Doors: []doors.Definition{d}})
	require.NoError(t, err)
	require.Equal(t, doors.StateListening, r.Doors[0].State)
	e.a.offline.Store(true)
	assert.Equal(t, []byte("hi"), lanEcho(t, e.listen, []byte("hi")))
	assert.Equal(t, []string{"exit-a", "exit-b"}, e.conn.exitIDs())
	assert.Equal(t, int32(0), stranger.opened.Load())

	// the server names the key of a configured exit for another device: the pin fails, nothing is dialed
	d = e.def()
	d.Exits = []doors.Exit{{ID: "exit-x", Name: "x", Key: e.a.key.Fingerprint()}}
	e.a.offline.Store(false)
	_, err = e.m.PutOn(e.conn, doors.Put{Doors: []doors.Definition{d}})
	require.NoError(t, err)
	assert.True(t, lanClosed(t, e.listen))
	assert.Equal(t, int32(0), stranger.target.conns.Load())

	// none of the keys: not configured, nothing listens
	d.Exits = []doors.Exit{{ID: "exit-x", Name: "x", Key: stranger.key.Fingerprint()}}
	r, err = e.m.PutOn(e.conn, doors.Put{Doors: []doors.Definition{d}})
	require.NoError(t, err)
	assert.Equal(t, doors.StateNotConfigured, r.Doors[0].State)
	assert.Contains(t, r.Doors[0].Detail, "x ("+stranger.key.Fingerprint()+")")
	_, err = net.DialTimeout("tcp", e.listen, time.Second)
	assert.Error(t, err)
}

// A server without failover reaches the door's one exit: the entry pins its first key and sends EntryOpen v1.
func TestServerWithoutFailover(t *testing.T) {
	e := newFailoverEnv(t)
	e.start(t, e.conn, doors.Version)
	assert.Equal(t, []byte("v1"), lanEcho(t, e.listen, []byte("v1")))
	e.conn.mu.Lock()
	assert.Equal(t, doors.EntryOpen{V: doors.Version, DoorID: "d1", SourceIP: "127.0.0.1",
		SourcePort: e.conn.opened[0].SourcePort}, e.conn.opened[0])
	e.conn.mu.Unlock()
}

// A server with failover sends no list of exits for a door with one exit: the client opens it as before, version 1,
// pinned to the first key of its config.
// With a server that does failover, the entry uses only keys that the door's exits have. When the first key of the
// config is that of an exit that was removed from the door, the connection goes to the exit that remains (#41 H1).
func TestRemovedFirstExitIsNotPinned(t *testing.T) {
	e := newFailoverEnv(t)
	e.m.Connected(e.conn, doors.VersionFailover)
	d := e.def()
	d.Exits = d.Exits[1:] // exit-a, the config's exit_key, is no longer an exit of the door
	d.ExitName = "b"
	r, err := e.m.PutOn(e.conn, doors.Put{Doors: []doors.Definition{d}})
	require.NoError(t, err)
	require.Equal(t, doors.StateListening, r.Doors[0].State, r.Doors[0].Detail)
	assert.Equal(t, []byte("one"), lanEcho(t, e.listen, []byte("one")))
	assert.Equal(t, []string{"exit-b"}, e.conn.exitIDs())
	assert.Equal(t, "one", e.b.target.got.String())
}

// A server that does failover and sends no exits doesn't know the key of any: the entry doesn't guess one from its
// config, and says so.
func TestNoExitsWithFailoverServer(t *testing.T) {
	e := newFailoverEnv(t)
	e.m.Connected(e.conn, doors.VersionFailover)
	d := e.def()
	d.Exits = nil
	r, err := e.m.PutOn(e.conn, doors.Put{Doors: []doors.Definition{d}})
	require.NoError(t, err)
	assert.Equal(t, doors.StateNotConfigured, r.Doors[0].State)
	assert.Contains(t, r.Doors[0].Detail, "doesn't know the key of any exit device")
}

// A server before failover: the door's one exit, pinned to the first key of the config, as before.
func TestOneExitWithOldServer(t *testing.T) {
	e := newFailoverEnv(t)
	e.m.Connected(e.conn, doors.Version)
	d := e.def()
	d.Exits = nil
	r, err := e.m.PutOn(e.conn, doors.Put{Doors: []doors.Definition{d}})
	require.NoError(t, err)
	require.Equal(t, doors.StateListening, r.Doors[0].State, r.Doors[0].Detail)
	assert.Equal(t, []byte("one"), lanEcho(t, e.listen, []byte("one")))
	e.conn.mu.Lock()
	assert.Equal(t, doors.Version, e.conn.opened[0].V)
	assert.Empty(t, e.conn.opened[0].ExitID)
	e.conn.mu.Unlock()
	assert.Equal(t, "one", e.a.target.got.String())
}

// While the connection to the server is gone, the address stays: a connection made meanwhile waits, nothing read,
// and goes on through the next connection.
func TestHeldWhileReconnecting(t *testing.T) {
	e := newFailoverEnv(t)
	e.start(t, e.conn, doors.VersionFailover)
	old := e.conn
	e.m.Disconnected(old)

	c, err := net.DialTimeout("tcp", e.listen, time.Second)
	require.NoError(t, err, "the address was closed")
	defer c.Close()
	_, err = c.Write([]byte("held"))
	require.NoError(t, err)
	require.NoError(t, c.(*net.TCPConn).CloseWrite())
	time.Sleep(200 * time.Millisecond)
	assert.Empty(t, old.exitIDs())
	assert.Equal(t, healthHeld, e.m.Health().Entries[0].State)

	e.conn = &routeConn{t: t, exits: old.exits, first: "exit-a"}
	e.start(t, e.conn, doors.VersionFailover)
	require.NoError(t, c.SetReadDeadline(time.Now().Add(5*time.Second)))
	got, err := io.ReadAll(c)
	require.NoError(t, err)
	assert.Equal(t, []byte("held"), got)
	assert.Equal(t, []string{"exit-a"}, e.conn.exitIDs())
}

// A hold ends after the grace: the address closes and waiting connections end. A Put without the door ends it too.
func TestHoldEnds(t *testing.T) {
	e := newFailoverEnv(t)
	e.m.grace = 200 * time.Millisecond
	e.start(t, e.conn, doors.VersionFailover)
	e.m.Disconnected(e.conn)
	c, err := net.DialTimeout("tcp", e.listen, time.Second)
	require.NoError(t, err)
	defer c.Close()
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err = c.Read(make([]byte, 1))
	assert.ErrorIs(t, err, io.EOF)
	// The line is written last, after the grace is read: only then may the test change it.
	require.Eventually(t, func() bool {
		return strings.Contains(e.log(), "no connection to the server for 200ms")
	}, 2*time.Second, 10*time.Millisecond)
	_, err = net.DialTimeout("tcp", e.listen, time.Second)
	assert.Error(t, err)

	e.m.grace = time.Minute
	e.conn = &routeConn{t: t, exits: e.conn.exits, first: "exit-a"}
	e.start(t, e.conn, doors.VersionFailover)
	next := &routeConn{t: t, exits: e.conn.exits, first: "exit-a"}
	e.m.Connected(next, doors.VersionFailover)
	_, err = e.m.PutOn(next, doors.Put{Doors: []doors.Definition{}})
	require.NoError(t, err)
	_, err = net.DialTimeout("tcp", e.listen, time.Second)
	assert.Error(t, err)
}

// A connection that doesn't answer pings is closed, so that the client connects again.
func TestPingClosesDeadConnection(t *testing.T) {
	e := newFailoverEnv(t)
	wait := make(chan struct{})
	defer close(wait)
	e.start(t, e.conn, doors.VersionFailover)
	time.Sleep(3 * pingEvery)
	assert.False(t, e.conn.closed.Load())
	assert.NoError(t, healthOf(t, e))
	e.conn.mu.Lock()
	e.conn.pings = wait
	e.conn.mu.Unlock()
	require.Eventually(t, e.conn.closed.Load, 2*time.Second, 10*time.Millisecond)
	assert.Contains(t, e.log(), "nothing arrived from the server")
	assert.Error(t, healthOf(t, e), "closed because it went silent: no grace")
}

// A busy, slow link: the ping's answer waits behind the data, but data keeps arriving, so the connection isn't cut.
// When nothing arrives at all, it is (#41 M3).
func TestBusySlowLinkNotCut(t *testing.T) {
	e := newFailoverEnv(t)
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	e.m.Watch(e.conn, func() time.Time { return time.Unix(0, last.Load()) })
	wait := make(chan struct{})
	defer close(wait)
	e.start(t, e.conn, doors.VersionFailover)
	e.conn.mu.Lock()
	e.conn.pings = wait
	e.conn.mu.Unlock()
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
				last.Store(time.Now().UnixNano())
			}
		}
	}()
	time.Sleep(4 * pingTimeout)
	assert.False(t, e.conn.closed.Load(), "data arrives")
	assert.NoError(t, healthOf(t, e))
	close(stop)
	require.Eventually(t, e.conn.closed.Load, 2*time.Second, 10*time.Millisecond, "nothing arrives")
}

// A device without a failover tunnel (one exit, no shared address) keeps the timing it had before failover: the
// doors' ping doesn't end its connection to the server.
func TestNoFailoverTunnelNotCut(t *testing.T) {
	e := newFailoverEnv(t)
	wait := make(chan struct{})
	defer close(wait)
	e.m.Connected(e.conn, doors.VersionFailover)
	d := e.def()
	d.Exits = d.Exits[:1]
	r, err := e.m.PutOn(e.conn, doors.Put{Doors: []doors.Definition{d}})
	require.NoError(t, err)
	require.Equal(t, doors.StateListening, r.Doors[0].State)
	e.conn.mu.Lock()
	e.conn.pings = wait
	e.conn.mu.Unlock()
	time.Sleep(4 * pingTimeout)
	assert.False(t, e.conn.closed.Load())
}

func healthOf(t *testing.T, e *failoverEnv) error {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, writeHealth(filepath.Join(dir, HealthFile), e.m.Health()))
	return CheckHealth(dir, time.Now())
}

func TestHealthCheck(t *testing.T) {
	shortTimings(t)
	dir := t.TempDir()
	assert.ErrorContains(t, CheckHealth(dir, time.Now()), "doesn't exist")
	now := time.Now()
	write := func(h Health) {
		require.NoError(t, writeHealth(filepath.Join(dir, HealthFile), h))
	}
	listening := []EntryHealth{{Listen: "192.0.2.20:104", Shared: true, State: doors.StateListening},
		{Listen: "127.0.0.1:104", State: healthNotListening}}
	write(Health{WrittenAt: now, Connected: true, ServerAnsweredAt: now, Entries: listening})
	assert.NoError(t, CheckHealth(dir, now), "only the shared addresses count when there are some")

	write(Health{WrittenAt: now.Add(-HealthMaxAge - time.Second), Connected: true, ServerAnsweredAt: now, Entries: listening})
	assert.ErrorContains(t, CheckHealth(dir, now), "stopped or hangs")
	write(Health{WrittenAt: now, Entries: listening})
	assert.ErrorContains(t, CheckHealth(dir, now), "isn't connected")
	write(Health{WrittenAt: now, Connected: true, ServerAnsweredAt: now, Entries: []EntryHealth{
		{Listen: "192.0.2.20:104", Shared: true, State: healthHeld}}})
	assert.ErrorContains(t, CheckHealth(dir, now), "192.0.2.20:104 held")
	write(Health{WrittenAt: now, Connected: true, ServerAnsweredAt: now, Entries: []EntryHealth{
		{Listen: "192.0.2.20:104", State: healthNotListening}}})
	assert.ErrorContains(t, CheckHealth(dir, now), "not listening: 192.0.2.20:104 not_listening")
	write(Health{WrittenAt: now, Connected: true, ServerAnsweredAt: now, Entries: []EntryHealth{
		{Listen: "192.0.2.20:104", Shared: true, State: healthWaitingAddress}}})
	assert.NoError(t, CheckHealth(dir, now), "a standby waits for the address")
	require.NoError(t, os.WriteFile(filepath.Join(dir, HealthFile), []byte("{"), 0o600))
	assert.ErrorContains(t, CheckHealth(dir, now), "can't be read")

	// the connection was closed lately (Procy restarts): held addresses pass for LostGrace (#41)
	heldOnly := []EntryHealth{{Listen: "192.0.2.20:104", Shared: true, State: healthHeld}}
	write(Health{WrittenAt: now, LostAt: now.Add(-LostGrace + time.Second), Entries: heldOnly})
	assert.NoError(t, CheckHealth(dir, now))
	write(Health{WrittenAt: now, LostAt: now.Add(-LostGrace - time.Second), Entries: heldOnly})
	assert.ErrorContains(t, CheckHealth(dir, now), "isn't connected")
	write(Health{WrittenAt: now, LostAt: now, Entries: []EntryHealth{{Listen: "192.0.2.20:104", Shared: true, State: healthStopped}}})
	assert.ErrorContains(t, CheckHealth(dir, now), "not listening")

	// a clock set back: a file from "the future" is as old as one from the past (#41 L1)
	write(Health{WrittenAt: now.Add(time.Hour), Connected: true, ServerAnsweredAt: now.Add(time.Hour), Entries: listening})
	assert.ErrorContains(t, CheckHealth(dir, now), "stopped or hangs")

	// only a regular file, not a link, of at most 64 KiB (#41 L1)
	write(Health{WrittenAt: now, Connected: true, ServerAnsweredAt: now, Entries: listening})
	other := t.TempDir()
	require.NoError(t, os.Symlink(filepath.Join(dir, HealthFile), filepath.Join(other, HealthFile)))
	assert.ErrorContains(t, CheckHealth(other, now), "isn't a regular file")
	big := append([]byte(`{"pad":"`), bytes.Repeat([]byte("x"), 70<<10)...)
	require.NoError(t, os.WriteFile(filepath.Join(dir, HealthFile), append(big, `"}`...), 0o600))
	assert.ErrorContains(t, CheckHealth(dir, now), "larger than")
	require.NoError(t, os.Remove(filepath.Join(dir, HealthFile)))
	require.NoError(t, os.Mkdir(filepath.Join(dir, HealthFile), 0o700))
	assert.ErrorContains(t, CheckHealth(dir, now), "isn't a regular file")
}

// A connection that closes leaves LostAt in the health; one the client closed because it went silent doesn't.
func TestHealthAfterTheConnectionEnds(t *testing.T) {
	e := newFailoverEnv(t)
	e.start(t, e.conn, doors.VersionFailover)
	e.m.Disconnected(e.conn)
	h := e.m.Health()
	assert.False(t, h.Connected)
	assert.False(t, h.LostAt.IsZero())
	assert.NoError(t, healthOf(t, e), "held, lately lost")

	e.conn = &routeConn{t: t, exits: e.conn.exits, first: "exit-a"}
	e.start(t, e.conn, doors.VersionFailover)
	assert.True(t, e.m.Health().LostAt.IsZero())
	wait := make(chan struct{})
	defer close(wait)
	e.conn.mu.Lock()
	e.conn.pings = wait
	e.conn.mu.Unlock()
	require.Eventually(t, e.conn.closed.Load, 2*time.Second, 10*time.Millisecond)
	e.m.Disconnected(e.conn)
	assert.True(t, e.m.Health().LostAt.IsZero(), "it went silent")
	assert.Error(t, healthOf(t, e))
}

func TestRunHealthWritesFile(t *testing.T) {
	e := newFailoverEnv(t)
	old := healthEvery
	healthEvery = 20 * time.Millisecond
	t.Cleanup(func() { healthEvery = old })
	dir := t.TempDir()
	ctx, cancel := contextWithCancel()
	done := make(chan struct{})
	go func() { e.m.RunHealth(ctx, dir); close(done) }()
	require.Eventually(t, func() bool {
		_, err := os.Stat(filepath.Join(dir, HealthFile))
		return err == nil
	}, time.Second, 10*time.Millisecond)
	assert.ErrorContains(t, CheckHealth(dir, time.Now()), "isn't connected")
	e.start(t, e.conn, doors.VersionFailover)
	require.Eventually(t, func() bool { return CheckHealth(dir, time.Now()) == nil }, time.Second, 10*time.Millisecond)
	fi, err := os.Stat(filepath.Join(dir, HealthFile))
	require.NoError(t, err)
	if runtime.GOOS != "windows" { // there the data directory's ACL, inherited, says who reads it; Perm is 0666
		assert.Equal(t, os.FileMode(0o644), fi.Mode().Perm())
	}
	cancel()
	<-done
	_, err = os.Stat(filepath.Join(dir, HealthFile))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func contextWithCancel() (context.Context, context.CancelFunc) {
	return context.WithCancel(context.Background())
}

// A shared address that isn't on this machine (the other entry device holds it): on Linux the standby listens on it
// anyway (IP_FREEBIND); without shared_address it can't.
func TestSharedAddressListensBeforeItIsHere(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("IP_FREEBIND is Linux's")
	}
	e := newFailoverEnv(t)
	addr := "192.0.2.77:" + portOf(t, e.listen) // TEST-NET-1: not on this machine
	for _, shared := range []bool{true, false} {
		cfg := clientconfig.DoorsConfig{Enabled: true, Entry: []clientconfig.DoorEntry{{Listen: addr, Target: e.target,
			ExitKey: e.a.key.Fingerprint(), SharedAddress: shared}}}
		m, _ := newManager(t, cfg, e.entryKey)
		m.Connected(e.conn, doors.VersionFailover)
		d := e.def()
		d.Listen = addr
		r, err := m.PutOn(e.conn, doors.Put{Doors: []doors.Definition{d}})
		require.NoError(t, err)
		if shared {
			assert.Equal(t, doors.StateListening, r.Doors[0].State, r.Doors[0].Detail)
			assert.Equal(t, doors.StateListening, m.Health().Entries[0].State)
		} else {
			assert.Equal(t, doors.StateError, r.Doors[0].State)
			assert.Contains(t, r.Doors[0].Detail, "assign requested address")
		}
	}
}

// Attempts under way when an exit's failure was noted fail with it: they count once, and don't make its cooldown
// longer (#41 L2).
func TestFailuresInFlightCountOnce(t *testing.T) {
	e := newFailoverEnv(t)
	e.start(t, e.conn, doors.VersionFailover)
	e.m.mu.Lock()
	l := e.m.listeners[e.listen]
	e.m.mu.Unlock()
	require.NotNil(t, l)
	x := l.def().exits[0]
	started := e.m.now()
	time.Sleep(time.Millisecond)
	l.failed(x, doors.RejectExitOffline, started)
	l.failed(x, doors.RejectExitOffline, started)
	l.failed(x, doors.RejectExitOffline, started)
	l.mu.Lock()
	assert.Equal(t, 1, l.health[x.key].fails)
	l.mu.Unlock()
	time.Sleep(time.Millisecond)
	l.failed(x, doors.RejectExitOffline, e.m.now())
	l.mu.Lock()
	assert.Equal(t, 2, l.health[x.key].fails, "an attempt that began after it")
	l.mu.Unlock()
}

// Connections that wait for an exit (in setup, or held while reconnecting) are at most the door's max_connections; one
// more is closed at once and counted (#41 M2).
func TestWaitingConnectionsCapped(t *testing.T) {
	e := newFailoverEnv(t)
	e.m.Connected(e.conn, doors.VersionFailover)
	d := e.def()
	d.MaxConnections = 3
	r, err := e.m.PutOn(e.conn, doors.Put{Doors: []doors.Definition{d}})
	require.NoError(t, err)
	require.Equal(t, doors.StateListening, r.Doors[0].State)
	e.a.silent.Store(true)
	e.b.silent.Store(true)
	var waiting []net.Conn
	for range 3 {
		c, err := net.DialTimeout("tcp", e.listen, time.Second)
		require.NoError(t, err)
		defer c.Close()
		waiting = append(waiting, c)
	}
	require.Eventually(t, func() bool { return len(e.conn.exitIDs()) >= 3 }, 2*time.Second, 10*time.Millisecond)
	t0 := time.Now()
	assert.True(t, lanClosed(t, e.listen), "the fourth")
	assert.Less(t, time.Since(t0), 500*time.Millisecond)
	for _, c := range waiting {
		_ = c.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
		_, err := c.Read(make([]byte, 1))
		var ne net.Error
		assert.True(t, errors.As(err, &ne) && ne.Timeout(), "still waiting: %v", err)
	}
	e.m.mu.Lock()
	n := 0
	for k, v := range e.m.denials {
		if k.reason == doors.DenialBusy {
			n += v
		}
	}
	e.m.mu.Unlock()
	assert.Equal(t, 1, n)
}
