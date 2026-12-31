package doors

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/session"
)

// Failover timings (share/doors/PROTOCOL.md, section 7); tests shorten them.
var (
	// attemptTimeout bounds one attempt through one exit when the door has more than one: the exit's own dial of
	// its target gives up at 10 s, so its answer comes first when the target is silent.
	attemptTimeout = 12 * time.Second
	// coolFirst is how long an exit that failed is tried after the others; it doubles with each further failure
	// in a row, up to coolMax. One success ends it.
	coolFirst = 5 * time.Second
	coolMax   = 60 * time.Second
	// roundFirst is the wait before the exits are tried again when all failed for a reason that may pass (an exit
	// that is reconnecting); it doubles up to roundMax, within the setup time. The server takes an attempt within its
	// retryPause (6 s) of a failure as a retry of the same LAN connection: keep roundMax below it.
	roundFirst = 500 * time.Millisecond
	roundMax   = 4 * time.Second
	// slowAfter: an exit that hasn't answered an attempt for this long is tried after the others by new connections
	// (a target or a connection that went silent), until it answers or fails.
	slowAfter = 3 * time.Second
	// rebindEvery is how often a shared address that isn't on this machine yet is tried again (where IP_FREEBIND
	// isn't available).
	rebindEvery = 2 * time.Second
)

// timings are the failover's and the health check's timings as a manager uses them.
type timings struct {
	attempt, coolFirst, coolMax, roundFirst, roundMax, rebind, ping, pingTimeout, slow time.Duration
}

func currentTimings() timings {
	return timings{attempt: attemptTimeout, coolFirst: coolFirst, coolMax: coolMax, roundFirst: roundFirst,
		roundMax: roundMax, rebind: rebindEvery, ping: pingEvery, pingTimeout: pingTimeout, slow: slowAfter}
}

// Codes of an attempt that only the entry knows.
const (
	// codeNoAnswer: the server or the exit didn't answer within the attempt's time; the attempt's channel is closed
	// and no result is sent.
	codeNoAnswer = "no_answer"
	// codeLost: this client's own connection to the server failed during the attempt; no exit is blamed.
	codeLost = "connection_lost"
	// codeEnded: the LAN connection was ended meanwhile (the door changed, or the listener stopped).
	codeEnded = "ended"
)

// candidate is an exit the entry may try: one of the Definition's Exits whose key is in the entry's config, or, with
// a server without failover, the one exit that server reaches (id "") pinned to the config's first key.
type candidate struct {
	id, name, key string
}

func (x candidate) label() string {
	if x.name != "" {
		return x.name
	}
	return x.key
}

// activeDoor is a definition from the server that matches this client's config.
type activeDoor struct {
	doors.Definition
	target  doors.Address // Definition.Target, normalized
	shared  bool          // the address moves between entries
	sources []netip.Prefix
	exits   []candidate // in the server's order; at least one
}

// exitHealth is what the entry learned of one exit of a door: it failed `fails` times in a row, the first at `since`
// and the last at `last`, and is tried after the others until `until`.
type exitHealth struct {
	fails       int
	since, last time.Time
	until       time.Time
}

// listener is one door's address on the entry. It belongs to the current connection to the server; while that is
// gone it is held (conn nil) for the reconnect grace: it still accepts, and the connections wait until it is bound
// to the next connection.
type listener struct {
	m      *Manager
	conf   entryConf
	stopCh chan struct{} // closed by stop

	mu       sync.Mutex
	ln       net.Listener  // nil while a shared address isn't on this machine yet (rebindLoop)
	conn     Conn          // nil while held
	failover bool          // conn's server does failover
	bound    chan struct{} // closed while conn != nil
	held     *time.Timer   // ends the hold
	door     activeDoor
	conns    map[*entryConn]struct{}
	inSetup  int                                 // the connections in conns that wait for an exit (setup, or held)
	health   map[string]*exitHealth              // by exit key
	pending  map[string]map[*entryConn]time.Time // the attempts waiting for an answer, by exit key, since when
	stopped  bool
}

// entryConn is one LAN connection through a door.
type entryConn struct {
	id   string // EntryOpen.ConnID: the same for all its attempts
	lan  net.Conn
	src  netip.Addr
	done chan struct{} // closed by end

	mu    sync.Mutex
	ch    io.Closer // the channel of the current attempt, or of the connection once it is up
	ended bool
}

// setChannel keeps ch, and is false when the connection ended meanwhile.
func (c *entryConn) setChannel(ch io.Closer) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended {
		return false
	}
	c.ch = ch
	return true
}

func (c *entryConn) end() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.ended {
		c.ended = true
		close(c.done)
	}
	_ = c.lan.Close()
	if c.ch != nil {
		_ = c.ch.Close()
	}
}

// listen opens ec's address for door on conn.
func (m *Manager) listen(conn Conn, failover bool, ec entryConf, door activeDoor) (*listener, error) {
	l := &listener{m: m, conf: ec, stopCh: make(chan struct{}), conn: conn, failover: failover,
		bound: make(chan struct{}), door: door, conns: map[*entryConn]struct{}{}, health: map[string]*exitHealth{},
		pending: map[string]map[*entryConn]time.Time{}}
	close(l.bound)
	ln, err := listenTCP(ec)
	if err != nil {
		if !ec.shared || !addrNotAvailable(err) {
			return nil, err
		}
		// a shared address that another entry device holds now: tried again until it is here
		m.log.Infof("Tunnel between devices %s: %s isn't on this machine now; listening as soon as it is", door.ID, ec.listen)
		go l.rebindLoop()
		return l, nil
	}
	l.ln = ln
	go l.acceptLoop(ln)
	return l, nil
}

func listenTCP(ec entryConf) (net.Listener, error) {
	lc := net.ListenConfig{KeepAlive: keepAlive}
	if ec.shared {
		lc.Control = freeBind
	}
	return lc.Listen(context.Background(), "tcp", ec.listen.String())
}

// rebindLoop tries the address again until it can listen on it, or the listener stops.
func (l *listener) rebindLoop() {
	t := time.NewTicker(l.m.t.rebind)
	defer t.Stop()
	for {
		select {
		case <-l.stopCh:
			return
		case <-t.C:
		}
		l.mu.Lock()
		if l.stopped {
			l.mu.Unlock()
			return
		}
		ln, err := listenTCP(l.conf)
		if err == nil {
			l.ln = ln
		}
		id := l.door.ID
		l.mu.Unlock()
		if err == nil {
			l.m.log.Infof("Tunnel between devices %s: listening on %s", id, l.conf.listen)
			l.acceptLoop(ln)
			return
		}
	}
}

func (l *listener) def() activeDoor {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.door
}

// state is the listener's state for the health check: listening, held (no connection to the server), or waiting
// for its shared address.
func (l *listener) state() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.stopped:
		return healthStopped
	case l.conn == nil:
		return healthHeld
	case l.ln == nil:
		return healthWaitingAddress
	default:
		return doors.StateListening
	}
}

// update takes a changed definition of the same address, and ends the connections it no longer allows.
func (l *listener) update(door activeDoor) {
	l.mu.Lock()
	defer l.mu.Unlock()
	old := l.door
	l.door = door
	for c := range l.conns {
		if door.ID != old.ID || door.target != old.target || !l.allowedLocked(c.src) {
			c.end()
		}
	}
}

// bind gives the listener the connection conn and the door: connections that wait for a connection go on.
func (l *listener) bind(conn Conn, failover bool, door activeDoor) {
	l.update(door)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held != nil {
		l.held.Stop()
		l.held = nil
	}
	l.failover = failover
	if l.conn == nil && !l.stopped {
		l.conn = conn
		close(l.bound)
	}
}

// hold keeps the address while there is no connection to the server; expire runs after grace unless it was bound
// again meanwhile.
func (l *listener) hold(grace time.Duration, expire func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped || l.conn == nil {
		return
	}
	l.conn = nil
	l.bound = make(chan struct{})
	l.held = time.AfterFunc(grace, expire)
}

// heldOrOf reports whether the listener is held, or bound to conn.
func (l *listener) heldOrOf(conn Conn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.stopped && (l.conn == nil || l.conn == conn)
}

func (l *listener) isHeld() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.stopped && l.conn == nil
}

func (l *listener) allowedLocked(ip netip.Addr) bool {
	return doors.SourceAllowed(l.door.sources, ip) && (l.conf.sources == nil || doors.SourceAllowed(l.conf.sources, ip))
}

// stop closes the address and ends its connections.
func (l *listener) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		return
	}
	l.stopped = true
	close(l.stopCh)
	if l.ln != nil {
		_ = l.ln.Close()
	}
	if l.held != nil {
		l.held.Stop()
		l.held = nil
	}
	for c := range l.conns {
		c.end()
	}
}

func (l *listener) acceptLoop(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			l.mu.Lock()
			stopped := l.stopped
			l.mu.Unlock()
			if stopped {
				return
			}
			l.m.log.Errorf("Tunnels between devices: accept on %s: %v", l.conf.listen, err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go l.handle(c)
	}
}

// handle is one LAN connection: the source is checked, then the exits are tried (connect), and only after one of
// them answered ok are bytes read from the LAN.
func (l *listener) handle(lan net.Conn) {
	ap, err := netip.ParseAddrPort(lan.RemoteAddr().String())
	if err != nil {
		_ = lan.Close()
		return
	}
	src := ap.Addr().Unmap().WithZone("")
	ec := &entryConn{id: newConnID(), lan: lan, src: src, done: make(chan struct{})}
	l.mu.Lock()
	door := l.door
	switch {
	case l.stopped:
		l.mu.Unlock()
		_ = lan.Close()
		return
	case !l.allowedLocked(src):
		l.mu.Unlock()
		_ = lan.Close()
		l.m.deny(door.ID, src)
		l.m.log.Debugf("Tunnel between devices %s: refused %s, which isn't an allowed source", door.ID, src)
		return
	}
	if most := door.MaxConnections; (most > 0 && l.inSetup >= most) || (most <= 0 && l.inSetup >= doors.DefaultMaxConnections) {
		l.mu.Unlock()
		_ = lan.Close()
		l.m.denyBecause(door.ID, src, doors.DenialBusy)
		l.m.log.Debugf("Tunnel between devices %s: refused %s: too many connections wait for an exit device", door.ID, src)
		return
	}
	l.conns[ec] = struct{}{}
	l.inSetup++
	l.mu.Unlock()
	stillWaiting := true
	doneWaiting := func() {
		l.mu.Lock()
		if stillWaiting {
			stillWaiting = false
			l.inSetup--
		}
		l.mu.Unlock()
	}
	defer func() {
		doneWaiting()
		l.mu.Lock()
		delete(l.conns, ec)
		l.mu.Unlock()
		ec.end()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), l.m.setup)
	defer cancel()
	go func() {
		select {
		case <-ec.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	inner, x, ok := l.connect(ctx, ec, src, int(ap.Port()))
	doneWaiting()
	if !ok {
		return
	}
	lanConn, isConn := lan.(session.Conn)
	if !isConn {
		lanConn = closeWriteless{lan}
	}
	l.m.log.Debugf("Tunnel between devices %s: %s connected to %s through %s, encrypted to the exit, %s", door.ID, src,
		door.target, x.label(), wayName(inner))
	sent, received := session.Relay(lanConn, inner)
	l.m.log.Debugf("Tunnel between devices %s: the connection from %s ended (%d bytes sent, %d received)", door.ID, src, sent, received)
}

// current waits until the listener has a connection to the server, and returns it with the door; false when the
// listener stopped or ctx ended first.
func (l *listener) current(ctx context.Context) (Conn, bool, activeDoor, bool) {
	for {
		l.mu.Lock()
		stopped, conn, failover, door, bound := l.stopped, l.conn, l.failover, l.door, l.bound
		l.mu.Unlock()
		if stopped {
			return nil, false, activeDoor{}, false
		}
		if conn != nil {
			return conn, failover, door, true
		}
		select {
		case <-bound:
		case <-l.stopCh:
		case <-ctx.Done():
			return nil, false, activeDoor{}, false
		}
	}
}

// connect tries the door's exits until one answers ok, within ctx (the setup time): in order, those that failed
// lately last. A failure of the door itself ends it; when all exits failed and one of the failures may pass by
// itself, they are tried again after a wait. Nothing is read from the LAN connection here, so the application's bytes
// go only to the exit that answered ok, once.
func (l *listener) connect(ctx context.Context, ec *entryConn, src netip.Addr, port int) (session.Conn, candidate, bool) {
	wait := l.m.t.roundFirst
	for {
		conn, failover, door, ok := l.current(ctx)
		if !ok {
			return nil, candidate{}, false
		}
		again := false
		for _, x := range l.order(door.exits) {
			budget := time.Until(deadline(ctx))
			if len(door.exits) > 1 {
				budget = min(budget, l.m.t.attempt)
			}
			started := l.m.now()
			l.waiting(x, ec, true)
			inner, code := l.attempt(ctx, conn, failover, door, x, ec, src, port, budget)
			l.waiting(x, ec, false)
			if code == "" {
				l.succeeded(x)
				return inner, x, true
			}
			if code == codeLost { // our own connection to the server: wait for the next one
				again = true
				break
			}
			if code == codeEnded || ctx.Err() != nil {
				return nil, candidate{}, false
			}
			l.failed(x, code, started)
			if !doors.Retryable(code) {
				return nil, candidate{}, false
			}
			// tried again only while the outage is young: an exit down for longer than the reconnect grace gets one
			// try per connection, as before failover
			again = again || (passing(code) && l.young(x))
		}
		if !again {
			return nil, candidate{}, false
		}
		t := time.NewTimer(min(wait, time.Until(deadline(ctx))))
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, candidate{}, false
		case <-t.C:
		}
		wait = min(2*wait, l.m.t.roundMax)
	}
}

// newConnID is a random EntryOpen.ConnID.
func newConnID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func deadline(ctx context.Context) time.Time {
	d, _ := ctx.Deadline()
	return d
}

// passing reports whether a failure may pass by itself within the setup time: an exit that is reconnecting, or a
// path that broke. A target's or a config's refusal doesn't, and is answered at once.
func passing(code string) bool {
	switch code {
	case doors.RejectExitOffline, doors.CodeSetupFailed, codeNoAnswer:
		return true
	}
	return false
}

// order is exits, those that failed lately last, else in the server's order.
func (l *listener) order(exits []candidate) []candidate {
	now := l.m.now()
	cooling := map[string]bool{}
	l.mu.Lock()
	for _, x := range exits {
		if h := l.health[x.key]; h != nil && now.Before(h.until) {
			cooling[x.key] = true
		}
		for _, since := range l.pending[x.key] {
			if now.Sub(since) >= l.m.t.slow {
				cooling[x.key] = true
			}
		}
	}
	l.mu.Unlock()
	out := append([]candidate(nil), exits...)
	sort.SliceStable(out, func(i, j int) bool { return !cooling[out[i].key] && cooling[out[j].key] })
	return out
}

// waiting notes that ec's attempt through x waits for an answer (on), or no longer does.
func (l *listener) waiting(x candidate, ec *entryConn, on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if on {
		if l.pending[x.key] == nil {
			l.pending[x.key] = map[*entryConn]time.Time{}
		}
		l.pending[x.key][ec] = l.m.now()
		return
	}
	delete(l.pending[x.key], ec)
	if len(l.pending[x.key]) == 0 {
		delete(l.pending, x.key)
	}
}

// failed lets x cool down after a failure that is its own (not the door's), of an attempt that started at started.
// Attempts that were under way when an earlier failure was noted count with it, once.
func (l *listener) failed(x candidate, code string, started time.Time) {
	if !doors.Retryable(code) {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.m.now()
	h := l.health[x.key]
	if h == nil {
		h = &exitHealth{since: now}
		l.health[x.key] = h
	} else if started.Before(h.last) {
		return
	}
	h.last = now
	h.fails++
	cool := l.m.t.coolFirst
	for i := 1; i < h.fails && cool < l.m.t.coolMax; i++ {
		cool *= 2
	}
	cool = min(cool, l.m.t.coolMax)
	h.until = now.Add(cool)
	if len(l.door.exits) > 1 {
		l.m.log.Infof("Tunnel between devices %s: the exit %s failed (%s); the other exits are tried first for %s",
			l.door.ID, x.label(), code, cool)
	}
}

// young reports whether x is working, or failing for less than the reconnect grace.
func (l *listener) young(x candidate) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	h := l.health[x.key]
	return h == nil || l.m.now().Sub(h.since) < l.m.grace
}

func (l *listener) succeeded(x candidate) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.health[x.key]; ok {
		delete(l.health, x.key)
		if len(l.door.exits) > 1 {
			l.m.log.Infof("Tunnel between devices %s: the exit %s works again", l.door.ID, x.label())
		}
	}
}

// attempt opens a procy-door channel for exit x and sets up the session to it, pinned to x's key from this client's
// config, within budget. It returns the session, or the code of the failure.
func (l *listener) attempt(ctx context.Context, conn Conn, failover bool, door activeDoor, x candidate, ec *entryConn,
	src netip.Addr, port int, budget time.Duration) (session.Conn, string) {
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	open := doors.EntryOpen{V: doors.Version, DoorID: door.ID, SourceIP: src.String(), SourcePort: port}
	if failover && x.id != "" {
		open.V, open.ExitID, open.ConnID = doors.VersionFailover, x.id, ec.id
	}
	data, _ := json.Marshal(open)
	ch, code := openWithin(ctx, conn, data)
	if ch == nil {
		if code != codeLost && code != codeNoAnswer {
			l.m.log.Infof("Tunnel between devices %s: the server refused the connection from %s through %s: %s", door.ID,
				src, x.label(), code)
		}
		return nil, code
	}
	if !ec.setChannel(ch) {
		_ = ch.Close()
		return nil, codeEnded
	}

	raw := &resultFirst{Channel: ch, setup: ctx}
	inner, err := session.Dial(ctx, raw, session.DialOptions{
		Key:     l.m.key,
		PeerKey: x.key,
		ALPN:    session.ALPNDoor,
		Hello:   session.Hello{Target: door.target.String()},
		Path:    door.Path,
		Links:   l.m.links,
		// what remains of an attempt after the wait is for the way through the server
		DirectWait: directWait(door.Path, budget),
		Report: func(r session.PathReport) {
			payload, _ := json.Marshal(r)
			_, _ = ch.SendRequest(session.PathRequest, false, payload)
		},
	})
	raw.setupDone.Store(true)
	timedOut := ctx.Err() != nil
	res := session.Result{OK: err == nil}
	if err != nil {
		var refused *session.Refused
		var nd *session.NoDirectError
		switch {
		case errors.As(err, &refused):
			res.Code = refused.Code
		case errors.As(err, &nd):
			res.Code = nd.Code
		case timedOut:
			res.Code = codeNoAnswer
		default:
			res.Code = doors.CodeSetupFailed
		}
		l.m.log.Errorf("Tunnel between devices %s: the connection from %s to %s through %s failed: %v", door.ID, src,
			door.target, x.label(), err)
	}
	if !timedOut {
		payload, _ := json.Marshal(res)
		if _, err := ch.SendRequest(doors.ResultRequest, false, payload); err != nil {
			l.m.log.Debugf("Tunnel between devices %s: could not send the result: %v", door.ID, err)
		}
	}
	if !res.OK {
		_ = ch.Close()
		return nil, res.Code
	}
	return inner, ""
}

// directWait is how long an attempt within budget may wait for a direct link.
func directWait(path string, budget time.Duration) time.Duration {
	if path == session.PathDirect {
		return min(session.DefaultDirectOnlyWait, budget*3/4)
	}
	return min(session.DefaultDirectWait, budget/3)
}

// openWithin opens a procy-door channel, waiting at most until ctx ends: no answer is codeNoAnswer, a rejection its
// reason, a failure of the connection codeLost.
func openWithin(ctx context.Context, conn Conn, data []byte) (ssh.Channel, string) {
	type opened struct {
		ch  ssh.Channel
		err error
	}
	done := make(chan opened, 1)
	go func() {
		ch, reqs, err := conn.OpenChannel(doors.ChannelEntry, data)
		if err == nil {
			go ssh.DiscardRequests(reqs)
		}
		done <- opened{ch, err}
	}()
	select {
	case r := <-done:
		if r.err == nil {
			return r.ch, ""
		}
		var rejected *ssh.OpenChannelError
		if errors.As(r.err, &rejected) {
			if rejected.Message == "" {
				return nil, doors.RejectExitRefused
			}
			return nil, rejected.Message
		}
		return nil, codeLost
	case <-ctx.Done():
		go func() { // it may still open: close it
			if r := <-done; r.err == nil {
				_ = r.ch.Close()
			}
		}()
		return nil, codeNoAnswer
	}
}

// resultFirst is the channel during the setup: a Close of the setup's own failure waits until the result has been
// sent; a Close because the setup ran out of time, or after the setup, is done at once.
type resultFirst struct {
	ssh.Channel
	setup     context.Context
	setupDone atomic.Bool
}

func (r *resultFirst) Close() error {
	if r.setup.Err() == nil && !r.setupDone.Load() {
		return nil
	}
	return r.Channel.Close()
}

// closeWriteless is a net.Conn without CloseWrite: ending its writing ends it.
type closeWriteless struct{ net.Conn }

func (c closeWriteless) CloseWrite() error { return c.Close() }
