package doors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/doors"
)

// HealthFile is the file in the client's data_dir in which a client with doors writes their health for a local
// check, such as keepalived's (rport --doors-health). It holds no secret.
const HealthFile = "doors-health.json"

// Timings of the health check and of the ping that notices a connection that died without closing; tests shorten
// them.
var (
	// pingEvery is how often the server is pinged while doors are ready.
	pingEvery = 5 * time.Second
	// pingTimeout is how long a ping may go unanswered before the connection is taken as dead and closed (the client
	// connects again). Also the most time since the last answer for the check to pass.
	pingTimeout = 15 * time.Second
	// healthEvery is how often HealthFile is written.
	healthEvery = 2 * time.Second
)

// HealthMaxAge is the oldest HealthFile that the check accepts: an older one means the client stopped or hangs.
const HealthMaxAge = 10 * time.Second

// LostGrace is how long after its connection to the server ended (closed, not gone silent) the check still passes,
// while the client holds its addresses: when Procy restarts, every entry loses it at once, and the address shouldn't
// move to whichever entry happens to be back first.
const LostGrace = 10 * time.Second

// maxHealthFile is the largest HealthFile the check reads.
const maxHealthFile = 64 << 10

// States of an entry in the health file besides doors.StateListening.
const (
	healthHeld           = "held"            // the address is kept, but the client has no connection to the server
	healthWaitingAddress = "waiting_address" // a shared address that isn't on this machine yet
	healthStopped        = "stopped"
	healthNotListening   = "not_listening" // the server didn't send the door, or the config and Procy differ
)

// Health is what HealthFile holds.
type Health struct {
	WrittenAt time.Time `json:"written_at"`
	// Connected: the client has a connection to a server that has doors.
	Connected bool `json:"connected"`
	// ServerAnsweredAt is the last time anything arrived from the server on that connection: a ping's answer or other
	// bytes.
	ServerAnsweredAt time.Time `json:"server_answered_at,omitzero"`
	// LostAt, while not connected, is when the connection to the server ended, unless it went silent first (the
	// client closed it); zero otherwise.
	LostAt  time.Time     `json:"lost_at,omitzero"`
	Entries []EntryHealth `json:"entries"`
}

// EntryHealth is one address: of a [[doors.entry]], or of a door that the server set.
type EntryHealth struct {
	Listen string `json:"listen"`
	Shared bool   `json:"shared_address,omitempty"`
	State  string `json:"state"` // doors.StateListening, or why not
}

// Health is the doors' health now.
func (m *Manager) Health() Health {
	m.mu.Lock()
	h := Health{WrittenAt: m.now().UTC(), Connected: m.conn != nil && m.ready, Entries: []EntryHealth{}}
	conn := m.conn
	if m.conn == nil && !m.lostAt.IsZero() && !m.lostSilent {
		h.LostAt = m.lostAt.UTC()
	}
	listeners := map[string]*listener{}
	for k, l := range m.listeners {
		listeners[k] = l
	}
	shared := map[string]bool{} // each address, whether it moves between entries
	for a, s := range m.wanted {
		shared[a] = s
	}
	for a, e := range m.entries {
		shared[a] = e.shared
		if l, ok := m.listeners[a]; ok && l.def().shared {
			shared[a] = true
		}
	}
	m.mu.Unlock()
	if h.Connected {
		h.ServerAnsweredAt = m.heard(conn).UTC()
	}
	addrs := make([]string, 0, len(shared))
	for a := range shared {
		addrs = append(addrs, a)
	}
	slices.Sort(addrs)
	for _, a := range addrs {
		e := EntryHealth{Listen: a, Shared: shared[a], State: healthNotListening}
		if l, ok := listeners[a]; ok {
			e.State = l.state()
		}
		h.Entries = append(h.Entries, e)
	}
	return h
}

// RunHealth writes HealthFile in dir every healthEvery until ctx ends, and removes it then. A client that only might
// get doors from the server has no file until it is the entry of one.
func (m *Manager) RunHealth(ctx context.Context, dir string) {
	path := filepath.Join(dir, HealthFile)
	t := time.NewTicker(healthEvery)
	defer t.Stop()
	written := true // one that an earlier run left
	for {
		if m.hasOwn() || m.isEntry() {
			if err := writeHealth(path, m.Health()); err != nil {
				m.log.Errorf("Tunnels between devices: writing %s: %v", path, err)
			}
			written = true
		} else if written {
			_ = os.Remove(path)
			written = false
		}
		select {
		case <-ctx.Done():
			_ = os.Remove(path)
			return
		case <-t.C:
		}
	}
}

// hasOwn reports whether the config has doors of its own.
func (m *Manager) hasOwn() bool { return len(m.entries)+len(m.exits) > 0 || !m.fromServer }

// isEntry reports whether the server set a door whose entry this client is.
func (m *Manager) isEntry() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.wanted) > 0
}

// writeHealth replaces path with h, never leaving a half-written file.
func writeHealth(path string, h Health) error {
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil { //nolint:gosec // read by the health check of another user; no secret
		return err
	}
	// On Windows the replacement fails while a check has the file open (Go opens files without FILE_SHARE_DELETE);
	// the check holds it only for a moment.
	for try := 1; ; try++ {
		err := healthRename(tmp, path)
		if err == nil || try == healthRenameTries {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// healthRename replaces the health file (tests); healthRenameTries is how often writeHealth tries before it gives up
// until the next write.
var healthRename = os.Rename

const healthRenameTries = 5

// CheckHealth reads HealthFile in dir: nil when the doors of this device can take connections now, else why not.
// It checks that the client writes the file (it runs and doesn't hang), is connected to a server with doors from which
// something arrived within pingTimeout, and that its entries listen: those with shared_address, or all when none has
// it. For LostGrace after the connection ended (closed, not gone silent), held entries pass too. Times are compared
// either way, so that a clock set back doesn't make an old file look new.
func CheckHealth(dir string, now time.Time) error {
	path := filepath.Join(dir, HealthFile)
	b, err := readHealthFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s doesn't exist: the client doesn't run, or has no tunnels between devices", path)
	}
	if err != nil {
		return err
	}
	var h Health
	if err := json.Unmarshal(b, &h); err != nil {
		return fmt.Errorf("%s can't be read: %v", path, err)
	}
	if age := since(now, h.WrittenAt); age > HealthMaxAge {
		return fmt.Errorf("the client last wrote %s %s ago (or ahead): it stopped or hangs, or the clock changed",
			HealthFile, age.Round(time.Second))
	}
	held := false
	switch {
	case h.Connected:
		if age := since(now, h.ServerAnsweredAt); age > pingTimeout {
			return fmt.Errorf("nothing arrived from the Procy server for %s", age.Round(time.Second))
		}
	case !h.LostAt.IsZero() && since(now, h.LostAt) <= LostGrace:
		held = true // it holds its addresses while it connects again
	default:
		return errors.New("the client isn't connected to a Procy server with tunnels between devices")
	}
	shared := slices.ContainsFunc(h.Entries, func(e EntryHealth) bool { return e.Shared })
	var bad []string
	for _, e := range h.Entries {
		if shared && !e.Shared {
			continue
		}
		if e.State != doors.StateListening && e.State != healthWaitingAddress && (!held || e.State != healthHeld) {
			bad = append(bad, e.Listen+" "+e.State)
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("not listening: %s", strings.Join(bad, ", "))
	}
	return nil
}

// since is how far t is from now, either way.
func since(now, t time.Time) time.Duration {
	d := now.Sub(t)
	if d < 0 {
		return -d
	}
	return d
}

// readHealthFile reads path, a regular file and not a link, of at most maxHealthFile bytes.
func readHealthFile(path string) ([]byte, error) {
	b, err := readHealthFileOnce(path)
	if errors.Is(err, errHealthFileChanged) { // the client replaced it meanwhile, as it does every healthEvery
		b, err = readHealthFileOnce(path)
	}
	return b, err
}

var errHealthFileChanged = errors.New("changed while it was opened")

// healthFileOpening runs between the look at the health file and its opening (tests).
var healthFileOpening = func() {}

func readHealthFileOnce(path string) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%s isn't a regular file", path)
	}
	// On Windows, Lstat's FileInfo reads the file's identity only when SameFile first needs it, by its path: later, it
	// would be the identity of whatever file is there then, and a replacement would go unnoticed. Read it now.
	_ = os.SameFile(before, before)
	healthFileOpening()
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(before, after) {
		return nil, fmt.Errorf("%s %w", path, errHealthFileChanged)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxHealthFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxHealthFile {
		return nil, fmt.Errorf("%s is larger than %d bytes", path, maxHealthFile)
	}
	return b, nil
}

// pingLoop pings the server of conn every pingEvery until stop is closed. When nothing at all arrived from the
// server for pingTimeout since a ping was sent (no answer, and no other bytes: a busy, slow link delays the answer,
// not the data) and the device has a failover tunnel, the connection is taken as dead and closed: the client connects
// again. A device without one keeps the client's own keepalive timing.
func (m *Manager) pingLoop(conn Conn, stop <-chan struct{}) {
	t := time.NewTicker(m.t.ping)
	defer t.Stop()
	check := max(m.t.pingTimeout/10, time.Millisecond)
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		if !m.hasOwn() && !m.isEntry() {
			continue // no doors here: the client's own keepalive is enough
		}
		sent := m.now()
		done := make(chan error, 1)
		go func() {
			_, _, err := conn.SendRequest(comm.RequestTypePing, true, nil)
			done <- err
		}()
		waiting := time.NewTicker(check)
	wait:
		for {
			select {
			case <-stop:
				waiting.Stop()
				return
			case err := <-done:
				if err == nil {
					m.mu.Lock()
					if m.conn == conn {
						m.answered = m.now()
					}
					m.mu.Unlock()
				}
				break wait // an error: the connection ends; the client notices
			case <-waiting.C:
				heard := m.heard(conn)
				if heard.Before(sent) {
					heard = sent
				}
				if m.now().Sub(heard) < m.t.pingTimeout || !m.hasFailoverTunnel() {
					continue
				}
				waiting.Stop()
				m.log.Errorf("Tunnels between devices: nothing arrived from the server for %s; connecting again", m.t.pingTimeout)
				m.mu.Lock()
				if m.conn == conn {
					m.silent = true
				}
				m.mu.Unlock()
				if c, ok := conn.(io.Closer); ok {
					_ = c.Close()
				}
				return
			}
		}
		waiting.Stop()
	}
}

// Watch gives the time of the last bytes that arrived on conn: a sign of life of its server besides a ping's answer.
func (m *Manager) Watch(conn Conn, lastRead func() time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.lastRead) // one connection at a time: what an earlier one left goes
	m.lastRead[conn] = lastRead
}

// heard is the last sign of life of conn's server: a ping's answer, or any bytes.
func (m *Manager) heard(conn Conn) time.Time {
	m.mu.Lock()
	at := time.Time{}
	if m.conn == conn {
		at = m.answered
	}
	f := m.lastRead[conn]
	m.mu.Unlock()
	if f != nil {
		if r := f(); r.After(at) {
			at = r
		}
	}
	return at
}

// hasFailoverTunnel reports whether this device is the entry of a door with several exits, or of one with a shared
// address: only then does the doors' ping end a connection that went silent.
func (m *Manager) hasFailoverTunnel() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, l := range m.listeners {
		if d := l.def(); len(d.exits) > 1 || d.shared {
			return true
		}
	}
	return false
}
