package doors

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/session"
)

type entryEnv struct {
	m        *Manager
	log      func() string
	conn     *fakeConn
	exit     *fakeExit
	echo     *echoTarget
	listen   string
	entryKey session.Key
	exitKey  session.Key
}

func newEntryEnv(t *testing.T, localSources ...string) *entryEnv {
	t.Helper()
	e := &entryEnv{echo: newEchoTarget(t), listen: freeAddr(t, "127.0.0.1"), entryKey: newKey(t), exitKey: newKey(t)}
	e.exit = newFakeExit(e.exitKey, e.echo.addr, e.entryKey.Fingerprint())
	cfg := clientconfig.DoorsConfig{Enabled: true, Entry: []clientconfig.DoorEntry{{
		Listen: e.listen, Target: e.echo.addr, ExitKey: e.exitKey.Fingerprint(), Sources: localSources}}}
	if len(localSources) == 0 {
		cfg.Entry[0].Sources = nil
	}
	e.m, e.log = newManager(t, cfg, e.entryKey)
	e.conn = newFakeConn(t, func(raw net.Conn) { e.exit.serve(raw) })
	return e
}

func (e *entryEnv) def(sources ...string) doors.Definition {
	if len(sources) == 0 {
		sources = []string{"127.0.0.1"}
	}
	return doors.Definition{ID: "d1", Name: "pacs", Listen: e.listen, Target: e.echo.addr, Sources: sources, ExitName: "pacs-gateway"}
}

func (e *entryEnv) put(t *testing.T, defs ...doors.Definition) doors.PutReply {
	t.Helper()
	r, err := e.m.PutOn(e.conn, doors.Put{Doors: defs})
	require.NoError(t, err)
	return r
}

func (e *entryEnv) start(t *testing.T) {
	t.Helper()
	e.m.Connected(e.conn, doors.Version)
	r := e.put(t, e.def())
	require.Equal(t, []doors.Status{{ID: "d1", State: doors.StateListening}}, r.Doors)
}

func TestEntryListensOnlyWhenConfigured(t *testing.T) {
	e := newEntryEnv(t)
	e.m.Connected(e.conn, doors.Version)
	other := freeAddr(t, "127.0.0.1")

	d := e.def()
	d.Listen = other
	r := e.put(t, d)
	require.Len(t, r.Doors, 1)
	assert.Equal(t, doors.StateNotConfigured, r.Doors[0].State)
	assert.Contains(t, r.Doors[0].Detail, "listen "+other)
	assert.True(t, lanClosed(t, other))
	assert.True(t, lanClosed(t, e.listen))

	d = e.def()
	d.Target = "127.0.0.1:9"
	r = e.put(t, d)
	assert.Equal(t, doors.StateNotConfigured, r.Doors[0].State)
	assert.Contains(t, r.Doors[0].Detail, "target 127.0.0.1:9")
	assert.True(t, lanClosed(t, e.listen))
	assert.Equal(t, 0, e.conn.openedCount())

	// the same address spelled otherwise is the same door
	d = e.def()
	d.Listen = "[::ffff:127.0.0.1]:" + portOf(t, e.listen)
	r = e.put(t, d)
	assert.Equal(t, doors.StateListening, r.Doors[0].State, r.Doors[0].Detail)
}

func portOf(t *testing.T, addr string) string {
	t.Helper()
	_, p, err := net.SplitHostPort(addr)
	require.NoError(t, err)
	return p
}

func TestEntryCarriesBytes(t *testing.T) {
	e := newEntryEnv(t)
	e.start(t)

	msg := bytes.Repeat([]byte("PATIENT^MARKER "), 10000)
	c, err := net.Dial("tcp", e.listen)
	require.NoError(t, err)
	defer c.Close()
	require.NoError(t, c.SetDeadline(time.Now().Add(10*time.Second)))
	go func() {
		_, _ = c.Write(msg)
		_ = c.(*net.TCPConn).CloseWrite()
	}()
	got, err := io.ReadAll(c)
	require.NoError(t, err)
	assert.Equal(t, msg, got)

	ch := e.conn.lastChannel(t)
	assert.Equal(t, session.Result{OK: true}, ch.result(t))
	e.conn.mu.Lock()
	opened := e.conn.opened[0]
	e.conn.mu.Unlock()
	local := c.LocalAddr().(*net.TCPAddr)
	assert.Equal(t, doors.EntryOpen{V: doors.Version, DoorID: "d1", SourceIP: "127.0.0.1", SourcePort: local.Port}, opened)
	assert.Equal(t, session.Hello{Target: e.echo.addr}, <-e.exit.hellos)
}

func TestEntryUsesConfiguredKey(t *testing.T) {
	e := newEntryEnv(t)
	// the server routes the door to another client: the TLS pin fails
	e.exit.key = newKey(t)
	e.start(t)

	c, err := net.Dial("tcp", e.listen)
	require.NoError(t, err)
	defer c.Close()
	payload := bytes.Repeat([]byte("PATIENT^MARKER "), 64<<10/15)
	go func() { _, _ = c.Write(payload) }()
	ch := e.conn.lastChannel(t)
	assert.Equal(t, session.Result{OK: false, Code: session.CodeWrongKey}, ch.result(t))
	require.NoError(t, c.SetReadDeadline(time.Now().Add(5*time.Second)))
	_, err = c.Read(make([]byte, 1))
	assert.Error(t, err, "the LAN connection stays open")
	assert.Less(t, ch.written.Load(), int64(16<<10), "LAN bytes were written to the channel")
	assert.Equal(t, int32(0), e.echo.conns.Load())
}

func TestEntryNoDataBeforeAnswer(t *testing.T) {
	e := newEntryEnv(t)
	e.exit.hold = make(chan struct{})
	e.start(t)

	c, err := net.Dial("tcp", e.listen)
	require.NoError(t, err)
	defer c.Close()
	msg := bytes.Repeat([]byte("PATIENT^MARKER "), 64<<10/15)
	go func() {
		_, _ = c.Write(msg)
		_ = c.(*net.TCPConn).CloseWrite()
	}()
	select {
	case <-e.exit.checked:
	case <-time.After(5 * time.Second):
		t.Fatal("no hello at the exit")
	}
	ch := e.conn.lastChannel(t)
	time.Sleep(300 * time.Millisecond)
	assert.Less(t, ch.written.Load(), int64(16<<10), "LAN bytes were written before the exit's answer")
	close(e.exit.hold)
	require.NoError(t, c.SetReadDeadline(time.Now().Add(10*time.Second)))
	got, err := io.ReadAll(c)
	require.NoError(t, err)
	assert.Equal(t, msg, got)
}

func TestEntrySources(t *testing.T) {
	t.Run("outside the definition", func(t *testing.T) {
		e := newEntryEnv(t)
		e.m.Connected(e.conn, doors.Version)
		r := e.put(t, e.def("192.0.2.0/24"))
		require.Equal(t, doors.StateListening, r.Doors[0].State)
		minute := time.Date(2026, 12, 20, 10, 31, 0, 0, time.UTC)
		e.m.mu.Lock()
		e.m.now = func() time.Time { return minute.Add(17 * time.Second) }
		e.m.mu.Unlock()
		for range 50 {
			assert.True(t, lanClosed(t, e.listen))
		}
		assert.Equal(t, 0, e.conn.openedCount())
		require.Eventually(t, func() bool {
			e.m.mu.Lock()
			defer e.m.mu.Unlock()
			return len(e.m.denials) == 1 && e.m.denials[denialKey{"d1", "127.0.0.1", minute, ""}] == 50
		}, 5*time.Second, 10*time.Millisecond)
		e.m.sendDenials(e.conn)
		e.conn.mu.Lock()
		defer e.conn.mu.Unlock()
		require.Len(t, e.conn.requests, 1)
		assert.Equal(t, doors.DenialsType, e.conn.requests[0].name)
		var d doors.Denials
		require.NoError(t, json.Unmarshal(e.conn.requests[0].payload, &d))
		assert.Equal(t, doors.Denials{Items: []doors.Denial{{DoorID: "d1", SourceIP: "127.0.0.1", Minute: minute, Attempts: 50}}}, d)
	})
	t.Run("outside the local sources", func(t *testing.T) {
		e := newEntryEnv(t, "192.0.2.31")
		e.m.Connected(e.conn, doors.Version)
		r := e.put(t, e.def("127.0.0.1", "192.0.2.31"))
		require.Equal(t, doors.StateListening, r.Doors[0].State)
		assert.True(t, lanClosed(t, e.listen))
		assert.Equal(t, 0, e.conn.openedCount())
	})
}

// Connections refused because too many wait are sent with their reason, to a server that knows it (failover); an
// older one would record them as refused sources.
func TestBusyDenialsOnlyToFailoverServers(t *testing.T) {
	for _, v := range []int{doors.Version, doors.VersionFailover} {
		e := newEntryEnv(t)
		e.m.Connected(e.conn, v)
		e.m.denyBecause("d1", netipAddr(t, 1), doors.DenialBusy)
		e.m.sendDenials(e.conn)
		e.conn.mu.Lock()
		if v == doors.Version {
			assert.Empty(t, e.conn.requests)
		} else {
			require.Len(t, e.conn.requests, 1)
			var d doors.Denials
			require.NoError(t, json.Unmarshal(e.conn.requests[0].payload, &d))
			require.Len(t, d.Items, 1)
			assert.Equal(t, doors.DenialBusy, d.Items[0].Reason)
		}
		e.conn.mu.Unlock()
	}
}

func TestDenialsCapped(t *testing.T) {
	e := newEntryEnv(t)
	e.m.Connected(e.conn, doors.Version)
	for i := range doors.MaxDenials + 10 {
		e.m.deny("d1", netipAddr(t, i))
	}
	e.m.sendDenials(e.conn)
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	var d doors.Denials
	require.NoError(t, json.Unmarshal(e.conn.requests[0].payload, &d))
	require.Len(t, d.Items, doors.MaxDenials)
	last := d.Items[len(d.Items)-1]
	assert.Equal(t, "", last.SourceIP)
	assert.Equal(t, 11, last.Attempts)
}

// A source list wider than a server may send is refused, so a compromised server can't open a door to the world.
func TestPutRefusesWideSources(t *testing.T) {
	e := newEntryEnv(t)
	e.m.Connected(e.conn, doors.Version)
	r := e.put(t, e.def("0.0.0.0/1", "128.0.0.0/1"))
	require.Len(t, r.Doors, 1)
	assert.Equal(t, doors.StateError, r.Doors[0].State)
	assert.Contains(t, r.Doors[0].Detail, "too wide")
	_, err := net.DialTimeout("tcp", e.listen, time.Second)
	assert.Error(t, err, "nothing listens")
}

// The refused connections counted between two sends take at most maxDenialKeys keys; the rest are still counted,
// and sent as the last item without a source.
func TestDenialsMapCapped(t *testing.T) {
	e := newEntryEnv(t)
	e.m.Connected(e.conn, doors.Version)
	const n = 3 * maxDenialKeys
	for i := range n {
		e.m.deny("d1", netipAddr(t, i))
		e.m.deny("d1", netipAddr(t, i))
	}
	e.m.mu.Lock()
	keys := len(e.m.denials)
	e.m.mu.Unlock()
	assert.LessOrEqual(t, keys, maxDenialKeys, "the map is capped")

	e.m.sendDenials(e.conn)
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	require.Len(t, e.conn.requests, 1)
	var d doors.Denials
	require.NoError(t, json.Unmarshal(e.conn.requests[0].payload, &d))
	require.Len(t, d.Items, doors.MaxDenials)
	total := 0
	for _, it := range d.Items {
		total += it.Attempts
	}
	assert.Equal(t, 2*n, total, "every refused connection is counted")
	last := d.Items[len(d.Items)-1]
	assert.Equal(t, "", last.SourceIP)
	assert.Equal(t, "", last.DoorID)
}

func TestPutRemovesDoor(t *testing.T) {
	e := newEntryEnv(t)
	e.start(t)
	c, err := net.Dial("tcp", e.listen)
	require.NoError(t, err)
	defer c.Close()
	_, err = c.Write([]byte("ping"))
	require.NoError(t, err)
	require.NoError(t, c.SetReadDeadline(time.Now().Add(5*time.Second)))
	_, err = io.ReadFull(c, make([]byte, 4))
	require.NoError(t, err)

	assert.Empty(t, e.put(t).Doors)
	assert.True(t, lanClosed(t, e.listen))
	_, err = c.Read(make([]byte, 1))
	assert.Error(t, err, "the open connection stays")
}

func TestPutSourcesOnly(t *testing.T) {
	e := newEntryEnv(t)
	e.start(t)
	c, err := net.Dial("tcp", e.listen)
	require.NoError(t, err)
	defer c.Close()
	_, err = c.Write([]byte("ping"))
	require.NoError(t, err)
	require.NoError(t, c.SetReadDeadline(time.Now().Add(5*time.Second)))
	_, err = io.ReadFull(c, make([]byte, 4))
	require.NoError(t, err)

	// a change that still allows it keeps it
	r := e.put(t, e.def("127.0.0.1", "192.0.2.0/24"))
	require.Equal(t, doors.StateListening, r.Doors[0].State)
	_, err = c.Write([]byte("pong"))
	require.NoError(t, err)
	_, err = io.ReadFull(c, make([]byte, 4))
	require.NoError(t, err)

	// one that doesn't ends it, and the address stays
	r = e.put(t, e.def("192.0.2.0/24"))
	require.Equal(t, doors.StateListening, r.Doors[0].State)
	_, err = c.Read(make([]byte, 1))
	assert.Error(t, err)
	assert.True(t, lanClosed(t, e.listen))
	nc, err := net.Dial("tcp", e.listen)
	require.NoError(t, err, "the listener stopped")
	nc.Close()
}

// With reconnect_grace = 0, as before 0.36, the entry stops listening as soon as its connection ends.
func TestDisconnectedStopsListening(t *testing.T) {
	e := newEntryEnv(t)
	e.m.grace = 0
	e.start(t)
	old := e.conn
	e.m.Disconnected(old)
	_, err := net.DialTimeout("tcp", e.listen, time.Second)
	assert.Error(t, err)
	_, err = e.m.PutOn(old, doors.Put{Doors: []doors.Definition{e.def()}})
	assert.ErrorIs(t, err, ErrNotReady)
	e.m.Connected(old, doors.Version) // late, from the ended connection
	_, err = e.m.PutOn(old, doors.Put{Doors: []doors.Definition{e.def()}})
	assert.ErrorIs(t, err, ErrNotReady)

	e.conn = newFakeConn(t, func(raw net.Conn) { e.exit.serve(raw) })
	t0 := time.Now()
	e.start(t)
	assert.Less(t, time.Since(t0), 100*time.Millisecond)
	e.m.Disconnected(old)
	assert.Equal(t, []byte("hello"), lanEcho(t, e.listen, []byte("hello")))
	assert.Equal(t, 0, old.openedCount())
}

// A new connection stops the listeners of the one before, also without its Disconnected.
func TestConnectedReplacesConnection(t *testing.T) {
	e := newEntryEnv(t)
	e.start(t)
	old := e.conn
	e.conn = newFakeConn(t, func(raw net.Conn) { e.exit.serve(raw) })
	e.start(t)
	assert.Equal(t, []byte("hello"), lanEcho(t, e.listen, []byte("hello")))
	assert.Equal(t, 0, old.openedCount())
	assert.Equal(t, 1, e.conn.openedCount())
}

func TestOldServer(t *testing.T) {
	e := newEntryEnv(t)
	e.m.Connected(e.conn, 0)
	_, err := e.m.PutOn(e.conn, doors.Put{Doors: []doors.Definition{e.def()}})
	assert.ErrorIs(t, err, ErrNotReady)
	assert.Empty(t, e.m.Put(doors.Put{Doors: []doors.Definition{e.def()}}).Doors)
	_, err = net.DialTimeout("tcp", e.listen, time.Second)
	assert.Error(t, err)
	e.m.Disconnected(e.conn)
	e.conn = newFakeConn(t, func(raw net.Conn) { e.exit.serve(raw) })
	e.m.Connected(e.conn, 0)
	assert.Equal(t, 1, logLines(e.log(), "doesn't support them"), e.log())
	assert.Equal(t, 0, e.conn.openedCount())
}

func TestAddressInUse(t *testing.T) {
	e := newEntryEnv(t)
	busy, err := net.Listen("tcp", e.listen)
	require.NoError(t, err)
	e.m.Connected(e.conn, doors.Version)
	r := e.put(t, e.def())
	assert.Equal(t, doors.StateAddressInUse, r.Doors[0].State)
	require.NoError(t, busy.Close())
	r = e.put(t, e.def())
	assert.Equal(t, doors.StateListening, r.Doors[0].State)
	assert.Equal(t, []byte("hello"), lanEcho(t, e.listen, []byte("hello")))
}

func TestNoKeyEntry(t *testing.T) {
	e := newEntryEnv(t)
	e.m.key = session.Key{}
	e.m.Connected(e.conn, doors.Version)
	r := e.put(t, e.def())
	assert.Equal(t, doors.StateNoKey, r.Doors[0].State)
	assert.True(t, lanClosed(t, e.listen))
}

func TestTwoDefinitionsOneAddress(t *testing.T) {
	e := newEntryEnv(t)
	e.m.Connected(e.conn, doors.Version)
	d2 := e.def()
	d2.ID = "d2"
	r := e.put(t, e.def(), d2)
	assert.Equal(t, doors.StateListening, r.Doors[0].State)
	assert.Equal(t, doors.StateError, r.Doors[1].State)
}

func TestSilentProbe(t *testing.T) {
	e := newEntryEnv(t)
	e.m.setup = 300 * time.Millisecond
	// an exit that never answers
	e.conn.exit = func(raw net.Conn) { _, _ = io.Copy(io.Discard, raw) }
	e.start(t)

	silent, err := net.Dial("tcp", e.listen)
	require.NoError(t, err)
	defer silent.Close()
	e.conn.lastChannel(t).waitClosed(t, 2*time.Second)

	leaving, err := net.Dial("tcp", e.listen)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return e.conn.openedCount() == 2 }, 2*time.Second, 5*time.Millisecond)
	leaving.Close()
	e.conn.lastChannel(t).waitClosed(t, 2*time.Second)

	require.Eventually(t, func() bool {
		e.m.mu.Lock()
		l := e.m.listeners[e.listen]
		e.m.mu.Unlock()
		l.mu.Lock()
		defer l.mu.Unlock()
		return len(l.conns) == 0
	}, 2*time.Second, 10*time.Millisecond, "the slots weren't freed")
}

func TestLoopbackListen(t *testing.T) {
	for _, tc := range []struct{ host, source string }{{"127.0.0.1", "127.0.0.0/8"}, {"::1", "::1/128"}} {
		t.Run(tc.host, func(t *testing.T) {
			l, err := net.Listen("tcp", net.JoinHostPort(tc.host, "0"))
			if err != nil {
				t.Skipf("no %s here: %v", tc.host, err)
			}
			listen := l.Addr().String()
			require.NoError(t, l.Close())
			e := newEntryEnv(t)
			e.listen = listen
			cfg := clientconfig.DoorsConfig{Enabled: true, Entry: []clientconfig.DoorEntry{{
				Listen: listen, Target: e.echo.addr, ExitKey: e.exitKey.Fingerprint()}}}
			e.m, _ = newManager(t, cfg, e.entryKey)
			e.m.Connected(e.conn, doors.Version)
			r := e.put(t, e.def(tc.source))
			require.Equal(t, doors.StateListening, r.Doors[0].State, r.Doors[0].Detail)
			assert.Equal(t, []byte("hello"), lanEcho(t, listen, []byte("hello")))
		})
	}
}

// The exit's certificate has the dates 2001–2002: the pin is what counts.
func TestWrongClockEntry(t *testing.T) {
	e := newEntryEnv(t)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "old"},
		NotBefore: time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2002, 1, 1, 0, 0, 0, 0, time.UTC)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, priv.Public(), priv)
	require.NoError(t, err)
	leaf, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	exitFP := session.FingerprintOf(leaf)
	cfg := clientconfig.DoorsConfig{Enabled: true, Entry: []clientconfig.DoorEntry{{
		Listen: e.listen, Target: e.echo.addr, ExitKey: exitFP}}}
	e.m, _ = newManager(t, cfg, e.entryKey)
	e.conn.exit = func(raw net.Conn) {
		defer raw.Close()
		tc := tls.Server(raw, &tls.Config{MinVersion: tls.VersionTLS13, NextProtos: []string{session.ALPNDoor},
			Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv, Leaf: leaf}},
			ClientAuth:   tls.RequireAnyClientCert})
		if tc.Handshake() != nil {
			return
		}
		var n [2]byte
		if _, err := io.ReadFull(tc, n[:]); err != nil {
			return
		}
		if _, err := io.ReadFull(tc, make([]byte, binary.BigEndian.Uint16(n[:]))); err != nil {
			return
		}
		ok := []byte(`{"ok":true}`)
		_, _ = tc.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(ok))), ok...)) // #nosec G115 -- a short constant
		_, _ = io.Copy(tc, tc)
	}
	e.start(t)
	c, err := net.Dial("tcp", e.listen)
	require.NoError(t, err)
	defer c.Close()
	_, err = c.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, c.SetReadDeadline(time.Now().Add(5*time.Second)))
	got := make([]byte, 5)
	_, err = io.ReadFull(c, got)
	require.NoError(t, err)
	assert.Equal(t, "hello", string(got))
}

func netipAddr(t *testing.T, i int) netip.Addr {
	t.Helper()
	return netip.AddrFrom4([4]byte{10, 0, byte(i / 256), byte(i % 256)}) // #nosec G115 -- i < 65536
}
