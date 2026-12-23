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
	// ServerAnsweredAt is the last time the server answered a ping on that connection.
	ServerAnsweredAt time.Time     `json:"server_answered_at,omitzero"`
	Entries          []EntryHealth `json:"entries"`
}

// EntryHealth is one [[doors.entry]].
type EntryHealth struct {
	Listen string `json:"listen"`
	Shared bool   `json:"shared_address,omitempty"`
	State  string `json:"state"` // doors.StateListening, or why not
}

// Health is the doors' health now.
func (m *Manager) Health() Health {
	m.mu.Lock()
	h := Health{WrittenAt: m.now().UTC(), Connected: m.conn != nil && m.ready, Entries: []EntryHealth{}}
	if h.Connected {
		h.ServerAnsweredAt = m.answered.UTC()
	}
	listeners := map[string]*listener{}
	for k, l := range m.listeners {
		listeners[k] = l
	}
	m.mu.Unlock()
	addrs := make([]string, 0, len(m.entries))
	for a := range m.entries {
		addrs = append(addrs, a)
	}
	slices.Sort(addrs)
	for _, a := range addrs {
		e := EntryHealth{Listen: a, Shared: m.entries[a].shared, State: healthNotListening}
		if l, ok := listeners[a]; ok {
			e.State = l.state()
		}
		h.Entries = append(h.Entries, e)
	}
	return h
}

// RunHealth writes HealthFile in dir every healthEvery until ctx ends, and removes it then.
func (m *Manager) RunHealth(ctx context.Context, dir string) {
	path := filepath.Join(dir, HealthFile)
	t := time.NewTicker(healthEvery)
	defer t.Stop()
	for {
		if err := writeHealth(path, m.Health()); err != nil {
			m.log.Errorf("Tunnels between devices: writing %s: %v", path, err)
		}
		select {
		case <-ctx.Done():
			_ = os.Remove(path)
			return
		case <-t.C:
		}
	}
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
	return os.Rename(tmp, path)
}

// CheckHealth reads HealthFile in dir: nil when the doors of this device can take connections now, else why not.
// It checks that the client writes the file (it runs and doesn't hang), is connected to a server with doors that
// answered within pingTimeout, and that its entries listen: those with shared_address, or all when none has it.
func CheckHealth(dir string, now time.Time) error {
	path := filepath.Join(dir, HealthFile)
	b, err := os.ReadFile(path)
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
	if age := now.Sub(h.WrittenAt); age > HealthMaxAge {
		return fmt.Errorf("the client last wrote %s %s ago: it stopped or hangs", HealthFile, age.Round(time.Second))
	}
	if !h.Connected {
		return errors.New("the client isn't connected to a Procy server with tunnels between devices")
	}
	if age := now.Sub(h.ServerAnsweredAt); age > pingTimeout {
		return fmt.Errorf("the Procy server last answered %s ago", age.Round(time.Second))
	}
	shared := slices.ContainsFunc(h.Entries, func(e EntryHealth) bool { return e.Shared })
	var bad []string
	for _, e := range h.Entries {
		if shared && !e.Shared {
			continue
		}
		if e.State != doors.StateListening && e.State != healthWaitingAddress {
			bad = append(bad, e.Listen+" "+e.State)
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("not listening: %s", strings.Join(bad, ", "))
	}
	return nil
}

// pingLoop pings the server of conn every pingEvery until stop is closed. A ping that has no answer within
// pingTimeout closes conn, so that the client connects again: without it, a connection that died without closing is
// noticed only by the client's keep_alive (by default after more than 3 minutes).
func (m *Manager) pingLoop(conn Conn, stop <-chan struct{}) {
	t := time.NewTicker(m.t.ping)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		done := make(chan error, 1)
		go func() {
			_, _, err := conn.SendRequest(comm.RequestTypePing, true, nil)
			done <- err
		}()
		select {
		case <-stop:
			return
		case err := <-done:
			if err != nil {
				continue // the connection ends; the client notices
			}
			m.mu.Lock()
			if m.conn == conn {
				m.answered = m.now()
			}
			m.mu.Unlock()
		case <-time.After(m.t.pingTimeout):
			m.log.Errorf("Tunnels between devices: the server didn't answer for %s; connecting again", m.t.pingTimeout)
			if c, ok := conn.(io.Closer); ok {
				_ = c.Close()
			}
			return
		}
	}
}
