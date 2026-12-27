package doors

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/session"
)

// managedEntry is an entry whose file has only lines (none by default), with from_server on.
func managedEntry(t *testing.T, lines ...clientconfig.DoorEntry) *entryEnv {
	t.Helper()
	e := &entryEnv{echo: newEchoTarget(t), listen: freeAddr(t, "127.0.0.1"), entryKey: newKey(t), exitKey: newKey(t)}
	e.exit = newFakeExit(e.exitKey, e.echo.addr, e.entryKey.Fingerprint())
	for i := range lines {
		if lines[i].Listen == "" {
			lines[i].Listen = e.listen
		}
	}
	e.m, e.log = newManager(t, clientconfig.DoorsConfig{FromServer: true, Enabled: len(lines) > 0, Entry: lines}, e.entryKey)
	e.conn = newFakeConn(t, func(raw net.Conn) { e.exit.serve(raw) })
	return e
}

func (e *entryEnv) managedDef(sources ...string) doors.Definition {
	d := e.def(sources...)
	d.Exits = []doors.Exit{{ID: "x1", Name: "erp-gateway", Key: e.exitKey.Fingerprint()}}
	return d
}

func TestManagedEntryNeedsNoLines(t *testing.T) {
	e := managedEntry(t)
	e.m.Connected(e.conn, doors.VersionManaged)
	r := e.put(t, e.managedDef())
	require.Equal(t, []doors.Status{{ID: "d1", State: doors.StateListening}}, r.Doors)
	assert.Equal(t, "INVOICE", string(lanEcho(t, e.listen, []byte("INVOICE"))))
	h := <-e.exit.hellos
	assert.Equal(t, e.echo.addr, h.Target)

	// taken away: nothing listens
	e.put(t)
	assert.True(t, lanClosed(t, e.listen))
}

// The key that the server names is the one the exit must prove.
func TestManagedEntryPinsTheServersKey(t *testing.T) {
	e := managedEntry(t)
	e.m.Connected(e.conn, doors.VersionManaged)
	d := e.managedDef()
	d.Exits[0].Key = newKey(t).Fingerprint()
	r := e.put(t, d)
	require.Equal(t, doors.StateListening, r.Doors[0].State)
	assert.Empty(t, lanEcho(t, e.listen, []byte("INVOICE")))
	assert.Equal(t, session.CodeWrongKey, e.conn.lastChannel(t).result(t).Code)
	assert.Equal(t, int32(0), e.echo.conns.Load())
}

// Without from_server, or with a server from before, only the file counts.
func TestEntryWithoutFromServer(t *testing.T) {
	e := managedEntry(t)
	e.m.Connected(e.conn, doors.VersionFailover)
	r := e.put(t, e.managedDef())
	assert.Equal(t, doors.StateNotConfigured, r.Doors[0].State)
	assert.True(t, lanClosed(t, e.listen))

	own := newEntryEnv(t)
	own.m.Connected(own.conn, doors.VersionManaged)
	d := own.managedDef()
	d.Listen = freeAddr(t, "127.0.0.1")
	r = own.put(t, d)
	assert.Equal(t, doors.StateNotConfigured, r.Doors[0].State)
	assert.True(t, lanClosed(t, d.Listen))
	d = own.managedDef()
	d.Exits[0].Key = newKey(t).Fingerprint()
	assert.Equal(t, doors.StateNotConfigured, own.put(t, d).Doors[0].State)
}

func TestManagedEntryRefuses(t *testing.T) {
	e := managedEntry(t)
	e.m.Connected(e.conn, doors.VersionManaged)
	for name, change := range map[string]func(*doors.Definition){
		"a name to listen on": func(d *doors.Definition) { d.Listen = "localhost:" + portOf(t, e.listen) },
		"no target":           func(d *doors.Definition) { d.Target = "" },
		"no source":           func(d *doors.Definition) { d.Sources = nil },
		"a source too wide":   func(d *doors.Definition) { d.Sources = []string{"0.0.0.0/0"} },
		"no exit":             func(d *doors.Definition) { d.Exits = nil },
		"no usable key":       func(d *doors.Definition) { d.Exits[0].Key = "SHA256:…" },
	} {
		d := e.managedDef()
		change(&d)
		r := e.put(t, d)
		assert.Equal(t, doors.StateError, r.Doors[0].State, name)
		assert.NotEmpty(t, r.Doors[0].Detail, name)
		assert.True(t, lanClosed(t, e.listen), name)
	}
}

// A line that the file has for the address no longer decides the target or the key, but still narrows the sources.
func TestManagedEntryWithOldLine(t *testing.T) {
	old := newKey(t).Fingerprint()
	e := managedEntry(t, clientconfig.DoorEntry{Target: "127.0.0.1:9", ExitKey: old})
	e.m.Connected(e.conn, doors.VersionManaged)
	require.Equal(t, doors.StateListening, e.put(t, e.managedDef()).Doors[0].State)
	assert.Equal(t, "INVOICE", string(lanEcho(t, e.listen, []byte("INVOICE"))))

	e = managedEntry(t, clientconfig.DoorEntry{Target: "127.0.0.1:9", ExitKey: old, Sources: []string{"192.0.2.0/28"}})
	e.m.Connected(e.conn, doors.VersionManaged)
	require.Equal(t, doors.StateListening, e.put(t, e.managedDef()).Doors[0].State)
	assert.Empty(t, lanEcho(t, e.listen, []byte("INVOICE")))
	assert.Equal(t, 0, e.conn.openedCount())
}

// A changed target ends the connections to the old one, and new ones go to the new one.
func TestManagedEntryTargetChanged(t *testing.T) {
	e := managedEntry(t)
	e.m.Connected(e.conn, doors.VersionManaged)
	e.put(t, e.managedDef())
	c, err := net.Dial("tcp", e.listen)
	require.NoError(t, err)
	defer c.Close()
	_, err = c.Write([]byte("x"))
	require.NoError(t, err)
	require.NoError(t, c.SetReadDeadline(time.Now().Add(5*time.Second)))
	_, err = c.Read(make([]byte, 1))
	require.NoError(t, err)
	assert.Equal(t, e.echo.addr, (<-e.exit.hellos).Target)

	d := e.managedDef()
	d.Target = "127.0.0.1:9"
	require.Equal(t, doors.StateListening, e.put(t, d).Doors[0].State)
	_, err = c.Read(make([]byte, 1))
	assert.Error(t, err)
	var ne net.Error
	assert.False(t, assertAs(err, &ne) && ne.Timeout(), "the old connection was kept")
	lanEcho(t, e.listen, []byte("x"))
	assert.Equal(t, "127.0.0.1:9", (<-e.exit.hellos).Target)
}

func assertAs(err error, target *net.Error) bool {
	ne, ok := err.(net.Error) //nolint:errorlint // what Read returns
	if ok {
		*target = ne
	}
	return ok
}

// A client that has no doors writes no health file and doesn't ping; the entry of a server's door has one.
func TestManagedHealth(t *testing.T) {
	defer func(d time.Duration) { healthEvery = d }(healthEvery)
	healthEvery = 10 * time.Millisecond
	e := managedEntry(t)
	e.m.t.ping = 10 * time.Millisecond
	dir := t.TempDir()
	path := filepath.Join(dir, HealthFile)
	require.NoError(t, os.WriteFile(path, []byte("{}"), 0o600)) // left by an earlier run
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); e.m.RunHealth(ctx, dir) }()
	defer func() { cancel(); <-done }()

	e.m.Connected(e.conn, doors.VersionManaged)
	e.put(t)
	require.Eventually(t, func() bool { _, err := os.Stat(path); return os.IsNotExist(err) }, 5*time.Second, 5*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	e.conn.mu.Lock()
	assert.Empty(t, e.conn.requests, "no ping without doors")
	e.conn.mu.Unlock()

	d := e.managedDef()
	d.Shared = true
	e.put(t, d)
	require.Eventually(t, func() bool { return CheckHealth(dir, time.Now()) == nil }, 5*time.Second, 5*time.Millisecond)
	h := e.m.Health()
	assert.Equal(t, []EntryHealth{{Listen: e.listen, Shared: true, State: doors.StateListening}}, h.Entries)
	assert.True(t, e.m.hasFailoverTunnel())
}

// managedExit is an exit without lines, with from_server on; every target of allowed may be dialed (nil: any).
func managedExit(t *testing.T, fromServer bool, allowed func(string) ([]string, bool, error)) *exitEnv {
	t.Helper()
	e := newExitEnv(t, "")
	e.m, _ = newManager(t, clientconfig.DoorsConfig{FromServer: fromServer}, e.exitKey)
	if allowed == nil {
		allowed = func(a string) ([]string, bool, error) { return []string{a}, true, nil }
	}
	e.m.AllowTargets(allowed)
	return e
}

func (e *exitEnv) doorWith(t *testing.T, open doors.ExitOpen, key session.Key, target string) (session.Conn, error) {
	t.Helper()
	open.V, open.DoorID, open.EntryName, open.ConnectionID = doors.Version, "d1", "warehouse-gateway", "c1"
	b, err := json.Marshal(open)
	require.NoError(t, err)
	ch, reqs, err := e.server.OpenChannel(doors.ChannelExit, b)
	require.NoError(t, err)
	go ssh.DiscardRequests(reqs)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return session.Dial(ctx, ch, session.DialOptions{Key: key, PeerKey: e.exitKey.Fingerprint(), ALPN: session.ALPNDoor,
		Hello: session.Hello{Target: target}})
}

func TestManagedExitNeedsNoLines(t *testing.T) {
	e := managedExit(t, true, nil)
	c, err := e.doorWith(t, doors.ExitOpen{Target: e.echo.addr, EntryKey: e.entryKey.Fingerprint()}, e.entryKey, e.echo.addr)
	require.NoError(t, err)
	roundTrip(t, c)
}

// What the entry proves and asks for must be what the server gave, and tunnel_allowed must allow it.
func TestManagedExitRefuses(t *testing.T) {
	e := managedExit(t, true, nil)
	key, other := e.entryKey.Fingerprint(), newEchoTarget(t)
	for name, tc := range map[string]struct {
		open   doors.ExitOpen
		target string
	}{
		"nothing given":   {doors.ExitOpen{}, e.echo.addr},
		"no key given":    {doors.ExitOpen{Target: e.echo.addr}, e.echo.addr},
		"no target given": {doors.ExitOpen{EntryKey: key}, e.echo.addr},
		"another key":     {doors.ExitOpen{Target: e.echo.addr, EntryKey: newKey(t).Fingerprint()}, e.echo.addr},
		"another target":  {doors.ExitOpen{Target: e.echo.addr, EntryKey: key}, other.addr},
	} {
		_, err := e.doorWith(t, tc.open, e.entryKey, tc.target)
		assert.Equal(t, doors.CodeNotConfigured, refusedCode(t, err), name)
	}
	good := doors.ExitOpen{Target: e.echo.addr, EntryKey: key}

	blocked := managedExit(t, true, func(string) ([]string, bool, error) { return nil, false, nil })
	_, err := blocked.doorWith(t, doors.ExitOpen{Target: e.echo.addr, EntryKey: blocked.entryKey.Fingerprint()}, blocked.entryKey, e.echo.addr)
	assert.Equal(t, doors.CodeNotConfigured, refusedCode(t, err), "tunnel_allowed")

	e.m, _ = newManager(t, clientconfig.DoorsConfig{FromServer: true}, e.exitKey)
	_, err = e.doorWith(t, good, e.entryKey, e.echo.addr)
	assert.Equal(t, doors.CodeNotConfigured, refusedCode(t, err), "no check of tunnel_allowed")

	own := managedExit(t, false, nil)
	_, err = own.doorWith(t, doors.ExitOpen{Target: e.echo.addr, EntryKey: own.entryKey.Fingerprint()}, own.entryKey, e.echo.addr)
	assert.Equal(t, doors.CodeNotConfigured, refusedCode(t, err), "from_server = false")

	assert.Equal(t, int32(0), e.echo.conns.Load())
	assert.Equal(t, int32(0), other.conns.Load())
}

// Only the addresses that tunnel_allowed was checked for are dialed, not what the name resolves to later.
func TestManagedExitDialsCheckedAddresses(t *testing.T) {
	var e *exitEnv
	e = managedExit(t, true, func(string) ([]string, bool, error) { return []string{e.echo.addr}, true, nil })
	c, err := e.doorWith(t, doors.ExitOpen{Target: "erp.invalid:1", EntryKey: e.entryKey.Fingerprint()}, e.entryKey, "erp.invalid:1")
	require.NoError(t, err)
	roundTrip(t, c)
}
