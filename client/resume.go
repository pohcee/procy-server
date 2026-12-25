package chclient

import (
	"context"
	"encoding/json"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/session"
)

// Resumable connections of people (share/session/PROTOCOL.md, section 10): the client holds the connection to the
// target while the path to the person breaks for a moment, reports what it holds to the server, drops what the server
// names, watches its connection to the server closely while a resumable connection is attached, and connects again
// quickly while it holds some.

// resumeTimings are the timings of resuming; tests shorten them.
type resumeTimings struct {
	held        time.Duration // how often the held streams are reported to the server
	ping        time.Duration // how often something is sent to the server while a resumable stream is attached
	pingTimeout time.Duration // nothing from the server for this long while one is attached: connect again
	check       time.Duration // how often the liveness is checked between pings
	maxWait     time.Duration // the most the client waits before it connects again while it holds streams
	heldTimeout time.Duration // bounds the server's answer to a held request
}

var defaultResumeTimings = resumeTimings{
	held:        15 * time.Second,
	ping:        5 * time.Second,
	pingTimeout: 20 * time.Second,
	check:       time.Second,
	maxWait:     5 * time.Second,
	heldTimeout: 30 * time.Second,
}

// resumeHolder is what the client asks of the session.Holder (a fake in tests).
type resumeHolder interface {
	Held() []session.HeldStream
	Drop(connectionID, code string) bool
	Find(resumeOf string) (personKey, target string, ok bool)
	Ended(resumeOf string) bool
	Close()
}

// resume is the client's part of resuming. Its holder outlives every connection to the server.
type resume struct {
	holder  *session.Holder // given to session.Accept; nil when resuming is off
	streams resumeHolder    // the holder; nil when resuming is off

	kick chan struct{} // reports the held streams at once
	t    resumeTimings

	mu       sync.Mutex
	conn     ssh.Conn                   // the connection whose server said ResumeVersion >= 1; nil: none
	lastRead func() time.Time           // when bytes last arrived on conn (nil: unknown)
	gone     chan struct{}              // closed when conn ended
	watching ssh.Conn                   // the connection a liveness watch runs for; nil: none
	active   map[string]*session.Stream // resumable streams by their first connection's id
	// upstream is the address each resumable stream's target connection is connected to, by the stream's first
	// connection's id; noted at the dial, before the person can attach again.
	upstream map[string]string
	closed   sync.Once
}

// setupResume makes the holder when [connections] resume is on, this client has a usable key and accepts people.
// A setting that can't be used is logged, and its default used.
func (c *Client) setupResume() {
	c.resume.kick = make(chan struct{}, 1)
	c.resume.active = map[string]*session.Stream{}
	c.resume.upstream = map[string]string{}
	c.resume.t = defaultResumeTimings
	s, problems := c.configHolder.Connections.ResumeSettings()
	for _, p := range problems {
		c.Errorf("Resumable connections: %s", p)
	}
	switch {
	case !s.On:
		c.Infof("Resumable connections are off ([connections] resume = false)")
		return
	case !c.acceptsPeople() || c.deviceKey.Fingerprint() == "":
		return // no connections of people at all
	}
	c.resume.holder = session.NewHolder(session.HolderOptions{
		Hold:      s.Hold,
		MaxMemory: s.Memory,
		Logf: func(format string, a ...any) {
			c.Infof("Resumable connections: "+format, a...)
		},
	})
	c.resume.streams = c.resume.holder
}

// resumeVersion is ConnectionRequest.ResumeVersion: 0 unless the client holds streams, so that a client without it
// sends the request of before.
func (c *Client) resumeVersion(connectVersion int) int {
	if c.resume.streams == nil || connectVersion < session.Version {
		return 0
	}
	return session.ResumeVersion
}

// resumeConnected is a put_capabilities of the server on conn: resuming is used on it only when the server said so.
func (c *Client) resumeConnected(sc *sshClientConnection, resumeVersion int) {
	if c.resume.streams == nil {
		return
	}
	r := &c.resume
	r.mu.Lock()
	if r.conn != nil && (r.conn != sc.Connection || resumeVersion < session.ResumeVersion) {
		// the newest capabilities count
		close(r.gone)
		r.conn, r.lastRead, r.gone = nil, nil, nil
	}
	if resumeVersion < session.ResumeVersion {
		r.mu.Unlock()
		return
	}
	if r.conn == nil {
		r.conn, r.lastRead, r.gone = sc.Connection, sc.LastRead, make(chan struct{})
	}
	r.mu.Unlock()
	c.kickHeld() // what was held while the client was away
	c.watchResumeLiveness()
}

// resumeDisconnected is the end of conn.
func (c *Client) resumeDisconnected(conn ssh.Conn) {
	r := &c.resume
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.conn == conn && r.conn != nil {
		close(r.gone)
		r.conn, r.lastRead, r.gone = nil, nil, nil
	}
}

// resumeServer is the connection to a server that routes attachments, nil when there is none.
func (c *Client) resumeServer() ssh.Conn {
	c.resume.mu.Lock()
	defer c.resume.mu.Unlock()
	return c.resume.conn
}

// closeResume ends every resumable stream (and so its target's connection): the client stops.
func (c *Client) closeResume() {
	if c.resume.streams == nil {
		return
	}
	c.resume.closed.Do(c.resume.streams.Close)
}

// resumeStarted notes a stream that was made resumable (s) or attached again (s nil): the liveness watch starts if
// it isn't running.
func (c *Client) resumeStarted(id string, s *session.Stream) {
	if s != nil {
		c.resume.mu.Lock()
		c.resume.active[id] = s
		c.resume.mu.Unlock()
	}
	c.watchResumeLiveness()
}

// resumeEnded forgets a stream when it is done.
func (c *Client) resumeEnded(id string, s *session.Stream) {
	<-s.Done()
	c.forgetUpstream(id)
	c.resume.mu.Lock()
	if c.resume.active[id] == s {
		delete(c.resume.active, id)
	}
	c.resume.mu.Unlock()
}

// resumeAttached counts the resumable streams that are attached now.
func (c *Client) resumeAttached() int {
	c.resume.mu.Lock()
	defer c.resume.mu.Unlock()
	n := 0
	for _, s := range c.resume.active {
		select {
		case <-s.Detached():
		default:
			n++
		}
	}
	return n
}

// holdingStreams tells whether the client holds streams whose path broke.
func (c *Client) holdingStreams() bool {
	return c.resume.streams != nil && len(c.resume.streams.Held()) > 0
}

// holdingWait is how long to wait before connecting again: d, but at most 5 s (with jitter) while the client holds
// streams, so that they can be continued within their hold time.
func (c *Client) holdingWait(d time.Duration) time.Duration {
	maxWait := c.resume.t.maxWait
	if d <= maxWait || !c.holdingStreams() {
		return d
	}
	half := maxWait / 2
	return half + time.Duration(rand.Int63n(int64(half)+1)) //nolint:gosec // jitter
}

// kickHeld reports the held streams at once.
func (c *Client) kickHeld() {
	select {
	case c.resume.kick <- struct{}{}:
	default:
	}
}

// heldLoop reports the held streams every 15 s, and at once after a kick, until ctx ends.
func (c *Client) heldLoop(ctx context.Context) {
	t := time.NewTicker(c.resume.t.held)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-c.resume.kick:
		}
		c.reportHeld(ctx)
	}
}

// reportHeld sends the held streams to the server, if it routes attachments, and drops those it names. A server that
// doesn't answer, or answers false, drops nothing: the streams end at their hold time at the latest.
func (c *Client) reportHeld(ctx context.Context) {
	conn := c.resumeServer()
	if conn == nil || c.resume.streams == nil {
		return
	}
	held := c.resume.streams.Held()
	if len(held) == 0 {
		return
	}
	if len(held) > session.MaxDrops {
		held = held[:session.MaxDrops]
	}
	payload, err := json.Marshal(session.Held{Held: held})
	if err != nil {
		c.Errorf("Resumable connections: %v", err)
		return
	}
	ok, reply, err := comm.SendRequestWithTimeout(ctx, conn, session.HeldRequest, true, payload, c.resume.t.heldTimeout, c.Logger)
	if err != nil || !ok {
		c.Debugf("Resumable connections: the server didn't check the %d held: %v", len(held), err)
		return
	}
	var drops session.Drops
	if err := json.Unmarshal(reply, &drops); err != nil {
		c.Errorf("Resumable connections: the server's answer about the held connections can't be read: %v", err)
		return
	}
	c.drop(drops.Drops)
}

// handleDropRequest is the server's procy-connect-drop: these held streams end now.
func (c *Client) handleDropRequest(r *ssh.Request) {
	var drops session.Drops
	err := json.Unmarshal(r.Payload, &drops)
	if err != nil {
		c.Errorf("Resumable connections: a drop request can't be read: %v", err)
	} else {
		c.drop(drops.Drops)
	}
	if r.WantReply {
		_ = r.Reply(err == nil, nil)
	}
}

func (c *Client) drop(drops []session.Drop) {
	if len(drops) > session.MaxDrops {
		drops = drops[:session.MaxDrops]
	}
	for _, d := range drops {
		if c.resume.streams.Drop(d.ConnectionID, d.Code) {
			c.Infof("Connection %s ended by the server: %s", d.ConnectionID, d.Code)
		}
	}
}

// livenessConn is what the liveness watch uses of the connection to the server.
type livenessConn interface {
	SendRequest(name string, wantReply bool, payload []byte) (bool, []byte, error)
	Close() error
}

// watchResumeLiveness starts the liveness watch of the current connection while a resumable stream is attached,
// unless it runs or there is no such connection.
func (c *Client) watchResumeLiveness() {
	if c.resumeAttached() == 0 {
		return
	}
	r := &c.resume
	r.mu.Lock()
	conn, lastRead, gone := r.conn, r.lastRead, r.gone
	// one watch per connection; a watch of an earlier connection ends with it (gone)
	start := conn != nil && r.watching != conn
	if start {
		r.watching = conn
	}
	r.mu.Unlock()
	if !start {
		return
	}
	go func() {
		c.watchLiveness(conn, lastRead, gone, c.resumeAttached)
		r.mu.Lock()
		if r.watching == conn {
			r.watching = nil
		}
		r.mu.Unlock()
		c.watchResumeLiveness() // a stream attached as the watch ended
	}()
}

// watchLiveness sends the server something every 5 s while attached() > 0, and closes conn when nothing arrived
// from the server for 20 s: a ping's answer or any other bytes (lastRead). It returns when attached() is 0, gone is
// closed, or it closed conn.
//
// It sends whether or not the server is heard, and whether or not an earlier ping is answered: on a slow line with
// bulk data the other way, the answer waits behind the data, and the server needs to hear from this side. A ping
// that wants an answer goes when none is outstanding, else one without (x/crypto/ssh serializes only those that want
// one). At most one of each is on its way; a write that blocks holds no more back.
func (c *Client) watchLiveness(conn livenessConn, lastRead func() time.Time, gone <-chan struct{}, attached func() int) {
	timing := c.resume.t
	t := time.NewTicker(timing.check)
	defer t.Stop()
	var mu sync.Mutex
	answered := time.Now()
	var nextPing time.Time
	var awaiting, sending atomic.Bool
	for {
		if attached() == 0 {
			return
		}
		now := time.Now()
		if !now.Before(nextPing) {
			nextPing = now.Add(timing.ping)
			switch {
			case awaiting.CompareAndSwap(false, true):
				go func() {
					defer awaiting.Store(false)
					if _, _, err := conn.SendRequest(comm.RequestTypePing, true, nil); err == nil {
						mu.Lock()
						answered = time.Now()
						mu.Unlock()
					}
				}()
			case sending.CompareAndSwap(false, true):
				go func() {
					defer sending.Store(false)
					_, _, _ = conn.SendRequest(comm.RequestTypePing, false, nil)
				}()
			}
		}
		mu.Lock()
		heard := answered
		mu.Unlock()
		if lastRead != nil {
			if r := lastRead(); r.After(heard) {
				heard = r
			}
		}
		if now.Sub(heard) >= timing.pingTimeout {
			c.Errorf("Nothing arrived from the server for %s while a resumable connection is open; connecting again",
				timing.pingTimeout)
			_ = conn.Close()
			return
		}
		select {
		case <-gone:
			return
		case <-t.C:
		}
	}
}

// noteUpstream notes where the target connection of the stream id is connected.
func (c *Client) noteUpstream(id, addr string) {
	c.resume.mu.Lock()
	defer c.resume.mu.Unlock()
	c.resume.upstream[id] = addr
}

func (c *Client) forgetUpstream(id string) {
	c.resume.mu.Lock()
	defer c.resume.mu.Unlock()
	delete(c.resume.upstream, id)
}

func (c *Client) upstreamOf(id string) (string, bool) {
	c.resume.mu.Lock()
	defer c.resume.mu.Unlock()
	addr, ok := c.resume.upstream[id]
	return addr, ok
}
