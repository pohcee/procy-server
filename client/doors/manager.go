package doors

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/session"
)

// Conn is the client's SSH connection to the server, as the manager uses it.
type Conn interface {
	OpenChannel(name string, data []byte) (ssh.Channel, <-chan *ssh.Request, error)
	SendRequest(name string, wantReply bool, payload []byte) (bool, []byte, error)
}

// ErrNotReady is the answer to a put_doors on a connection whose server didn't say DoorsVersion >= 1, or that isn't
// the current one.
var ErrNotReady = errors.New("tunnels between devices aren't ready on this connection")

// setupTimeout is from accept to connected, on the entry and on the exit.
const setupTimeout = 30 * time.Second

// Timings; tests shorten them.
var (
	exitDialTimeout = 10 * time.Second // the exit's dial of its target
	denialsEvery    = 60 * time.Second
)

// maxDenialKeys caps the refused connections counted one by one (door, source, minute) between two sends; the rest
// are counted together in the overflow.
const maxDenialKeys = 1024

// keepAlive is the TCP keepalive on both plain ends: the LAN connection on the entry, the target's on the exit.
const keepAlive = 60 * time.Second

// entryConf is a [[doors.entry]], normalized.
type entryConf struct {
	listen  doors.Address
	target  doors.Address
	keys    []string       // the exits' keys, exit_key first
	shared  bool           // shared_address
	sources []netip.Prefix // nil: only the server's list applies
}

// exitConf is a [[doors.exit]], normalized.
type exitConf struct {
	target doors.Address
	keys   map[string]bool
}

// Manager is a client's doors: the entry's listeners for the current connection, and the exit's channels. Put,
// Connected and Disconnected are serialized; a Disconnected of a connection that is no longer the current one
// changes nothing.
type Manager struct {
	log     *logger.Logger
	key     session.Key
	entries map[string]entryConf // by normalized listen address
	exits   map[string]exitConf  // by normalized target
	// fromServer is [doors] from_server: doors of a server with doors.VersionManaged need no lines
	fromServer bool
	// allowed checks a target the server names against tunnel_allowed and gives the addresses to dial; nil: every such
	// target is refused
	allowed func(target string) (addrs []string, ok bool, err error)
	links   session.Links // direct links to other devices; nil: none
	now     func() time.Time
	setup   time.Duration // setupTimeout; tests shorten it before the first connection
	grace   time.Duration // [doors] reconnect_grace; 0: listeners stop when the connection ends
	t       timings       // the package's timings when the manager was made

	mu          sync.Mutex
	conn        Conn                      // the current connection; nil when there is none
	gone        Conn                      // the last connection that ended: a late Connected of it is ignored
	ready       bool                      // the current connection's server has doors
	failover    bool                      // the current connection's server does failover (doors.VersionFailover)
	managed     bool                      // the current connection's server sets doors, and this client lets it
	wanted      map[string]bool           // the addresses of the last Put that aren't in the config; true: shared
	oldLogged   bool                      // the "server has no doors" line was logged for the current run of such servers
	listeners   map[string]*listener      // by normalized listen address
	denials     map[denialKey]int         // at most maxDenialKeys
	overflow    int                       // the refused connections counted beyond maxDenialKeys
	stopDenials chan struct{}             // ends the denials and the ping loop of the current connection
	answered    time.Time                 // the last time the current connection's server answered a ping
	lastRead    map[Conn]func() time.Time // Watch: when bytes last arrived on a connection
	silent      bool                      // the current connection was closed because nothing arrived (pingLoop)
	lostAt      time.Time                 // when the last connection ended; zero while connected
	lostSilent  bool                      // it ended because nothing arrived
	since       time.Time                 // when the current connection's doors became ready
}

type denialKey struct {
	door, source string
	minute       time.Time
	reason       string // doors.Denial.Reason
}

// NewManager reads cfg, which ParseAndValidate already checked. key may be zero (device.key can't be used): then
// nothing listens, every door's state is no_key and exit channels are refused.
func NewManager(cfg clientconfig.DoorsConfig, key session.Key, l *logger.Logger) (*Manager, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	m := &Manager{
		log:       l,
		key:       key,
		entries:   map[string]entryConf{},
		exits:     map[string]exitConf{},
		now:       time.Now,
		setup:     setupTimeout,
		grace:     cfg.Grace(),
		t:         currentTimings(),
		listeners: map[string]*listener{},
		denials:   map[denialKey]int{},
		lastRead:  map[Conn]func() time.Time{},
	}
	for _, e := range cfg.Entry {
		listen, _ := doors.ParseAddress(e.Listen)
		target, _ := doors.ParseAddress(e.Target)
		ec := entryConf{listen: listen, target: target, keys: e.Keys(), shared: e.SharedAddress}
		if e.Sources != nil {
			ec.sources, _ = doors.ParseSources(e.Sources)
		}
		m.entries[listen.String()] = ec
	}
	for _, x := range cfg.Exit {
		target, _ := doors.ParseAddress(x.Target)
		xc, ok := m.exits[target.String()] // another entry with this target: its keys too
		if !ok {
			xc = exitConf{target: target, keys: map[string]bool{}}
		}
		for _, k := range x.EntryKeys {
			xc.keys[k] = true
		}
		m.exits[target.String()] = xc
	}
	m.fromServer = cfg.FromServer
	return m, nil
}

// AllowTargets gives the check of the targets that the server names for this client as an exit ([client]
// tunnel_allowed): the addresses to dial, or false. The server reaches nothing through a door that it couldn't reach
// through a tunnel to this device. Call it before the first connection.
func (m *Manager) AllowTargets(check func(target string) (addrs []string, ok bool, err error)) {
	m.allowed = check
}

// UseLinks gives the direct links to other devices, for tunnels whose Definition.Path asks for one. Call it before the
// first connection.
func (m *Manager) UseLinks(l session.Links) { m.links = l }

// Connected starts a new connection to a server. Listeners of an earlier connection are held for the reconnect grace
// (or stop, without one) until a Put of this connection takes them. With serverDoorsVersion 0 nothing listens, and
// that is logged once for a run of such servers.
func (m *Manager) Connected(conn Conn, serverDoorsVersion int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if conn == nil || conn == m.gone {
		return
	}
	m.endConnLocked(serverDoorsVersion >= doors.Version)
	m.conn = conn
	m.ready = serverDoorsVersion >= doors.Version
	m.failover = serverDoorsVersion >= doors.VersionFailover
	m.managed = m.fromServer && serverDoorsVersion >= doors.VersionManaged
	if !m.ready {
		if !m.oldLogged && len(m.entries)+len(m.exits) > 0 {
			m.log.Infof("Tunnels between devices: the server doesn't support them, so this client doesn't listen for any. " +
				"Everything else works as before.")
			m.oldLogged = true
		}
		return
	}
	m.oldLogged = false
	m.answered, m.since = m.now(), m.now()
	m.silent, m.lostAt, m.lostSilent = false, time.Time{}, false
	stop := make(chan struct{})
	m.stopDenials = stop
	go m.denialsLoop(conn, stop)
	go m.pingLoop(conn, stop)
}

// Disconnected ends conn: its listeners are held for the reconnect grace, or stop without one; nothing new listens
// until the next Connected and Put. The denials counted so far are sent if conn can still take them. A conn that
// isn't the current one changes nothing.
func (m *Manager) Disconnected(conn Conn) {
	m.mu.Lock()
	if conn == nil || m.conn != conn {
		m.mu.Unlock()
		return
	}
	ready := m.ready
	m.endConnLocked(true)
	delete(m.lastRead, conn)
	if ready {
		m.lostAt, m.lostSilent = m.now(), m.silent
	}
	m.silent = false
	m.conn = nil
	m.gone = conn
	m.ready = false
	m.failover = false
	m.managed = false
	m.mu.Unlock()
	if ready {
		m.sendDenials(conn)
	}
}

// endConnLocked ends what belongs to the current connection: its loops, and its listeners, which are held for the
// reconnect grace when keep is set and there is one, else stopped.
func (m *Manager) endConnLocked(keep bool) {
	if m.stopDenials != nil {
		close(m.stopDenials)
		m.stopDenials = nil
	}
	for k, l := range m.listeners {
		if keep && m.grace > 0 {
			l.hold(m.grace, func() { m.expire(k, l) })
			continue
		}
		l.stop()
		delete(m.listeners, k)
	}
}

// expire stops l, held since its connection ended, unless a Put took it meanwhile.
func (m *Manager) expire(addr string, l *listener) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listeners[addr] == l && l.isHeld() {
		l.stop()
		delete(m.listeners, addr)
		m.log.Infof("Tunnel between devices %s: stopped listening on %s: no connection to the server for %s",
			l.def().ID, addr, m.grace)
	}
}

// stopAllLocked stops every listener and its connections, and the loops of the current connection.
func (m *Manager) stopAllLocked() {
	m.endConnLocked(false)
}

// Put is PutOn for the current connection.
func (m *Manager) Put(req doors.Put) doors.PutReply {
	m.mu.Lock()
	conn := m.conn
	m.mu.Unlock()
	reply, err := m.PutOn(conn, req)
	if err != nil {
		return doors.PutReply{}
	}
	return reply
}

// PutOn takes the full list of the entry's doors from the server of conn: it starts, changes and stops listeners,
// and answers the state of each door. Unless the server sets this client's doors (from_server), a door is used only when
// its listen address and target equal those of an entry of this client's config, after normalization. ErrNotReady when conn isn't current or its server has no
// doors.
func (m *Manager) PutOn(conn Conn, req doors.Put) (doors.PutReply, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if conn == nil || conn != m.conn || !m.ready {
		return doors.PutReply{}, ErrNotReady
	}
	reply := doors.PutReply{Doors: make([]doors.Status, 0, len(req.Doors))}
	keep := map[string]bool{}
	m.wanted = map[string]bool{}
	for _, d := range req.Doors {
		st := m.putOneLocked(conn, d, keep)
		reply.Doors = append(reply.Doors, st)
		if st.State != doors.StateListening {
			m.log.Errorf("Tunnel between devices %q (%s): %s: %s", d.Name, d.ID, st.State, st.Detail)
		}
	}
	for k, l := range m.listeners {
		if !keep[k] {
			l.stop()
			delete(m.listeners, k)
			m.log.Infof("Tunnel between devices %s: stopped listening on %s", l.def().ID, k)
		}
	}
	return reply, nil
}

// putOneLocked checks d against the config and listens for it; keep collects the addresses in use.
func (m *Manager) putOneLocked(conn Conn, d doors.Definition, keep map[string]bool) doors.Status {
	st := doors.Status{ID: d.ID}
	fail := func(state, format string, args ...any) doors.Status {
		st.State, st.Detail = state, fmt.Sprintf(format, args...)
		return st
	}
	if m.key.Fingerprint() == "" {
		return fail(doors.StateNoKey, "this device's key (device.key) can't be used; see the client's log")
	}
	listen, err := doors.ParseAddress(d.Listen)
	if err != nil {
		return fail(doors.StateNotConfigured, "listen %q isn't an address: %v", d.Listen, err)
	}
	target, targetErr := doors.ParseAddress(d.Target)
	ec, ok := m.entries[listen.String()]
	switch {
	case m.managed:
		if _, isIP := listen.IP(); !isIP || targetErr != nil {
			return fail(doors.StateError, "listen %q or target %q can't be used", d.Listen, d.Target)
		}
		// the server's target and keys; what the file says about the address may still narrow the sources, and make
		// it a shared one
		ec.listen, ec.target, ec.shared = listen, target, ec.shared || d.Shared
		if !ok {
			m.wanted[listen.String()] = ec.shared
		}
	case !ok:
		return fail(doors.StateNotConfigured, "listen %s isn't in this client's config", listen)
	case targetErr != nil || target != ec.target:
		return fail(doors.StateNotConfigured, "target %s differs from this client's config for listen %s (%s)",
			d.Target, listen, ec.target)
	}
	sources, err := doors.ParseSources(d.Sources)
	if err != nil {
		return fail(doors.StateError, "sources: %v", err)
	}
	if keep[listen.String()] {
		return fail(doors.StateError, "another tunnel listens on %s", listen)
	}
	def := activeDoor{Definition: d, sources: sources, target: target, shared: ec.shared}
	if def.exits, err = m.candidates(ec, d); err != nil {
		if m.managed { // nothing is missing in the config: Procy sends the door again when it knows a key
			return fail(doors.StateError, "%v", err)
		}
		return fail(doors.StateNotConfigured, "%v", err)
	}
	if l, ok := m.listeners[listen.String()]; ok && l.heldOrOf(conn) {
		l.bind(conn, m.failover, def)
		keep[listen.String()] = true
		st.State = doors.StateListening
		return st
	}
	l, err := m.listen(conn, m.failover, ec, def)
	if err != nil {
		if addrInUse(err) {
			return fail(doors.StateAddressInUse, "%s is in use by another program", listen)
		}
		return fail(doors.StateError, "can't listen on %s: %v", listen, err)
	}
	m.listeners[listen.String()] = l
	keep[listen.String()] = true
	m.log.Infof("Tunnel between devices %q (%s): listening on %s for %s via %s", d.Name, d.ID, listen, ec.target, d.ExitName)
	st.State = doors.StateListening
	return st
}

// candidates are the exits of d that ec may use: with a server that sets this client's doors, those of d.Exits; with
// one that does failover, those of d.Exits whose key is in
// ec's own config, in the server's order (none when it sends no exits); with one that doesn't, the one exit it
// reaches, pinned to ec's first key.
func (m *Manager) candidates(ec entryConf, d doors.Definition) ([]candidate, error) {
	if !m.failover {
		// a server before failover: the door's one exit, pinned to the first key of the config, as before
		return []candidate{{name: d.ExitName, key: ec.keys[0]}}, nil
	}
	if len(d.Exits) == 0 {
		// never a key of the config that the door doesn't name: it may be that of an exit that was removed
		return nil, fmt.Errorf("Procy doesn't know the key of any exit device of this tunnel yet: an exit device that "+
			"never connected to it; it is tried again when Procy sends the tunnel next (listen %s)", ec.listen)
	}
	var out []candidate
	for _, x := range d.Exits {
		if (m.managed && validKey(x.Key) || !m.managed && slices.Contains(ec.keys, x.Key)) && x.ID != "" && !slices.ContainsFunc(out, func(c candidate) bool { return c.id == x.ID }) {
			out = append(out, candidate{id: x.ID, name: x.Name, key: x.Key})
		}
	}
	if len(out) == 0 {
		names := make([]string, 0, len(d.Exits))
		for _, x := range d.Exits {
			names = append(names, fmt.Sprintf("%s (%s)", x.Name, x.Key))
		}
		return nil, fmt.Errorf("exit_key: none of the exit devices' keys is in this client's config for listen %s: %s",
			ec.listen, strings.Join(names, ", "))
	}
	return out, nil
}

func validKey(k string) bool {
	_, err := session.ParseFingerprint(k)
	return err == nil
}

// deny counts a connection refused because of its source.
func (m *Manager) deny(doorID string, src netip.Addr) { m.denyBecause(doorID, src, "") }

// denyBecause counts a refused connection, with the reason (doors.Denial.Reason).
func (m *Manager) denyBecause(doorID string, src netip.Addr, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if reason != "" && !m.failover {
		return // a server before failover would take it for a refused source
	}
	k := denialKey{door: doorID, source: src.String(), minute: m.now().UTC().Truncate(time.Minute), reason: reason}
	if _, ok := m.denials[k]; ok || len(m.denials) < maxDenialKeys {
		m.denials[k]++
		return
	}
	m.overflow++
}

func (m *Manager) denialsLoop(conn Conn, stop <-chan struct{}) {
	t := time.NewTicker(denialsEvery)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			m.sendDenials(conn)
		}
	}
}

// sendDenials sends what was counted since the last time, at most doors.MaxDenials items; the rest, and the overflow
// of the counting, are counted in a last item with DoorID and SourceIP "".
func (m *Manager) sendDenials(conn Conn) {
	m.mu.Lock()
	if len(m.denials) == 0 && m.overflow == 0 {
		m.mu.Unlock()
		return
	}
	var msg doors.Denials
	for k, n := range m.denials {
		msg.Items = append(msg.Items, doors.Denial{DoorID: k.door, SourceIP: k.source, Minute: k.minute, Attempts: n,
			Reason: k.reason})
	}
	if m.overflow > 0 || len(msg.Items) > doors.MaxDenials {
		cut := min(len(msg.Items), doors.MaxDenials-1)
		rest := doors.Denial{Minute: m.now().UTC().Truncate(time.Minute), Attempts: m.overflow}
		for _, d := range msg.Items[cut:] {
			rest.Attempts += d.Attempts
		}
		msg.Items = append(msg.Items[:cut], rest)
	}
	m.denials = map[denialKey]int{}
	m.overflow = 0
	m.mu.Unlock()
	payload, _ := json.Marshal(msg)
	if _, _, err := conn.SendRequest(doors.DenialsType, false, payload); err != nil {
		m.log.Debugf("Tunnels between devices: could not send %d refused connections: %v", len(msg.Items), err)
	}
}
