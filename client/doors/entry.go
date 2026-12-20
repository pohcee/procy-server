package doors

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/session"
)

// CodeSetupFailed is the entry's result when the session to the exit couldn't be set up for another reason than a
// refusal with a code (the TLS handshake failed, or the channel ended).
const CodeSetupFailed = "setup_failed"

// activeDoor is a definition from the server that matches this client's config.
type activeDoor struct {
	doors.Definition
	sources []netip.Prefix
}

// listener is one door's address on the entry, for one connection to the server.
type listener struct {
	m    *Manager
	conn Conn
	conf entryConf
	ln   net.Listener

	mu      sync.Mutex
	door    activeDoor
	conns   map[*entryConn]struct{}
	stopped bool
}

// entryConn is one LAN connection through a door.
type entryConn struct {
	lan net.Conn
	src netip.Addr

	mu    sync.Mutex
	ch    io.Closer // the channel, once open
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
	c.ended = true
	_ = c.lan.Close()
	if c.ch != nil {
		_ = c.ch.Close()
	}
}

func (m *Manager) listen(conn Conn, ec entryConf, door activeDoor) (*listener, error) {
	lc := net.ListenConfig{KeepAlive: keepAlive}
	ln, err := lc.Listen(context.Background(), "tcp", ec.listen.String())
	if err != nil {
		return nil, err
	}
	l := &listener{m: m, conn: conn, conf: ec, ln: ln, door: door, conns: map[*entryConn]struct{}{}}
	go l.acceptLoop()
	return l, nil
}

func (l *listener) def() activeDoor {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.door
}

// update takes a changed definition of the same address and target, and ends the connections it no longer allows.
func (l *listener) update(door activeDoor) {
	l.mu.Lock()
	defer l.mu.Unlock()
	old := l.door
	l.door = door
	for c := range l.conns {
		if door.ID != old.ID || !l.allowedLocked(c.src) {
			c.end()
		}
	}
}

func (l *listener) allowedLocked(ip netip.Addr) bool {
	return doors.SourceAllowed(l.door.sources, ip) && (l.conf.sources == nil || doors.SourceAllowed(l.conf.sources, ip))
}

// stop closes the address and ends its connections.
func (l *listener) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stopped = true
	_ = l.ln.Close()
	for c := range l.conns {
		c.end()
	}
}

func (l *listener) acceptLoop() {
	for {
		c, err := l.ln.Accept()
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
			l.m.log.Errorf("Local doors: accept on %s: %v", l.conf.listen, err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go l.handle(c)
	}
}

// handle is one LAN connection: the source is checked, a procy-door channel opened with the door ID and the source,
// the session to the exit set up with the config's key and target, and only then are bytes read from the LAN.
func (l *listener) handle(lan net.Conn) {
	ap, err := netip.ParseAddrPort(lan.RemoteAddr().String())
	if err != nil {
		_ = lan.Close()
		return
	}
	src := ap.Addr().Unmap().WithZone("")
	ec := &entryConn{lan: lan, src: src}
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
		l.m.log.Debugf("Local door %s: refused %s, which isn't an allowed source", door.ID, src)
		return
	}
	l.conns[ec] = struct{}{}
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		delete(l.conns, ec)
		l.mu.Unlock()
		ec.end()
	}()

	data, _ := json.Marshal(doors.EntryOpen{V: doors.Version, DoorID: door.ID, SourceIP: src.String(), SourcePort: int(ap.Port())})
	ch, reqs, err := l.conn.OpenChannel(doors.ChannelEntry, data)
	if err != nil {
		l.m.log.Errorf("Local door %s: the server refused the connection from %s: %v", door.ID, src, err)
		return
	}
	go ssh.DiscardRequests(reqs)
	if !ec.setChannel(ch) {
		_ = ch.Close()
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	raw := &resultFirst{Channel: ch, setup: ctx}
	inner, err := session.Dial(ctx, raw, session.DialOptions{
		Key:     l.m.key,
		PeerKey: l.conf.exitKey,
		ALPN:    session.ALPNDoor,
		Hello:   session.Hello{Target: l.conf.target.String()},
	})
	raw.setupDone.Store(true)
	timedOut := ctx.Err() != nil
	cancel()
	res := session.Result{OK: err == nil}
	if err != nil {
		var refused *session.Refused
		if errors.As(err, &refused) {
			res.Code = refused.Code
		} else {
			res.Code = CodeSetupFailed
		}
		l.m.log.Errorf("Local door %s: the connection from %s to %s failed: %v", door.ID, src, l.conf.target, err)
	}
	if !timedOut {
		payload, _ := json.Marshal(res)
		if _, err := ch.SendRequest(doors.ResultRequest, false, payload); err != nil {
			l.m.log.Debugf("Local door %s: could not send the result: %v", door.ID, err)
		}
	}
	if !res.OK {
		return
	}
	lanConn, ok := lan.(session.Conn)
	if !ok {
		lanConn = closeWriteless{lan}
	}
	l.m.log.Debugf("Local door %s: %s connected to %s, encrypted to the exit", door.ID, src, l.conf.target)
	sent, received := session.Relay(lanConn, inner)
	l.m.log.Debugf("Local door %s: the connection from %s ended (%d bytes sent, %d received)", door.ID, src, sent, received)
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
