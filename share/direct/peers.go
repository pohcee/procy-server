package direct

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

const (
	// PeerLabel is the label of a stream between two Procy programs. Its first message is a ticket.
	PeerLabel = "procy-peer"

	peerGather  = 1500 * time.Millisecond
	peerConnect = 20 * time.Second
	// peerIdle ends a link without streams.
	peerIdle = 10 * time.Minute
	// peerAgain is how long after a failure no other connection waits for a link to the same peer.
	peerAgain = 2 * time.Minute
	// maxPeers is how many links others may have here.
	maxPeers      = 256
	maxPerPeer    = 8
	ticketTimeout = 10 * time.Second
)

// Errors of Peers.
var (
	ErrPeersBusy error = busyError{}
	ErrNoLink          = errors.New("there is no such direct connection")
	ErrNoPath          = errors.New("the two networks allow no direct connection")
)

type busyError struct{}

func (busyError) Error() string      { return "too many direct connections" }
func (busyError) DirectCode() string { return CodeBusy }

// PeerStream is one end of a stream between two Procy programs.
type PeerStream = interface {
	io.ReadWriteCloser
	CloseWrite() error
}

// Peers are the direct links of this program to other Procy programs. The two ends exchange offers and answers inside a
// session in which each proved its key, so the fingerprints in them are the right ones, and nobody between can read or
// change what a link carries. They are the Links of share/session.
type Peers struct {
	net  *Net
	id   *Identity
	idle time.Duration

	mu      sync.Mutex
	closed  bool
	links   map[linkKey]*peerLink
	making  map[string]int
	failed  map[string]time.Time
	expects map[string]chan PeerStream
}

// linkKey: out are links that this side made.
type linkKey struct {
	peer, id string
	out      bool
}

type peerLink struct {
	key     linkKey
	pc      *webrtc.PeerConnection
	up      chan struct{} // closed when it is
	upOnce  sync.Once
	down    chan struct{}
	endOnce sync.Once

	// guarded by Peers.mu
	ready   bool
	streams int
	since   time.Time // without streams
}

// NewPeers makes them; n must outlive them.
func NewPeers(n *Net) (*Peers, error) {
	id, err := NewIdentity()
	if err != nil {
		return nil, err
	}
	p := &Peers{net: n, id: id, idle: peerIdle, links: map[linkKey]*peerLink{}, making: map[string]int{},
		failed: map[string]time.Time{}, expects: map[string]chan PeerStream{}}
	return p, nil
}

// add keeps a new link and watches it. The caller finishes it.
func (p *Peers) add(k linkKey) (*peerLink, error) {
	if k.id == "" || len(k.id) > 64 {
		return nil, ErrNoLink
	}
	pc, err := p.net.connection(p.net.peer, p.id)
	if err != nil {
		return nil, err
	}
	l := &peerLink{key: k, pc: pc, up: make(chan struct{}), down: make(chan struct{}), since: time.Now()}
	p.mu.Lock()
	mine, all := 0, 0
	for o := range p.links {
		if !o.out && !k.out {
			all++
			if o.peer == k.peer {
				mine++
			}
		}
	}
	switch {
	case p.closed, p.links[k] != nil:
		err = ErrNoLink
	case all >= maxPeers, mine >= maxPerPeer:
		err = ErrPeersBusy
	default:
		p.links[k] = l
	}
	p.mu.Unlock()
	if err != nil {
		_ = pc.Close()
		return nil, err
	}
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		if st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateClosed {
			go p.end(l)
		}
	})
	pc.OnDataChannel(func(dc *webrtc.DataChannel) { p.onChannel(l, dc) })
	go p.watch(l)
	return l, nil
}

// watch ends a link that doesn't come up, and one that nobody uses.
func (p *Peers) watch(l *peerLink) {
	t := time.NewTimer(peerConnect)
	defer t.Stop()
	select {
	case <-l.up:
	case <-l.down:
		return
	case <-t.C:
		p.end(l)
		return
	}
	p.net.log.Info("direct link made", "way", wayOf(l.pc))
	tick := time.NewTicker(p.idle/20 + time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-l.down:
			return
		case <-tick.C:
		}
		p.mu.Lock()
		idle := l.streams == 0 && time.Since(l.since) > p.idle
		if idle {
			delete(p.links, l.key) // no new streams
		}
		p.mu.Unlock()
		if idle {
			p.end(l)
			return
		}
	}
}

func (p *Peers) end(l *peerLink) {
	l.endOnce.Do(func() {
		p.mu.Lock()
		if p.links[l.key] == l {
			delete(p.links, l.key)
		}
		if l.key.out && !l.ready {
			p.madeLocked(l.key.peer, false)
		}
		p.mu.Unlock()
		close(l.down)
		_ = l.pc.Close()
	})
}

func (p *Peers) isUp(l *peerLink) {
	l.upOnce.Do(func() {
		p.mu.Lock()
		l.ready = true
		l.since = time.Now()
		if l.key.out {
			p.madeLocked(l.key.peer, true)
		}
		p.mu.Unlock()
		close(l.up)
	})
}

// Link is a link to peer that this side made and that is up; "": none.
func (p *Peers) Link(peer string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	best := (*peerLink)(nil)
	for k, l := range p.links {
		if k.out && k.peer == peer && l.ready && (best == nil || l.streams < best.streams) {
			best = l
		}
	}
	if best == nil {
		return ""
	}
	best.since = time.Now() // it is about to be used
	return best.key.id
}

// Busy says that a link to peer is being made, or failed a short while ago.
func (p *Peers) Busy(peer string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.making[peer] > 0 || time.Since(p.failed[peer]) < peerAgain
}

// Offer starts a link to peer.
func (p *Peers) Offer(ctx context.Context, peer string) (string, []string, error) {
	p.mu.Lock()
	p.making[peer]++
	p.mu.Unlock()
	l, err := p.add(linkKey{peer: peer, id: newID(), out: true})
	if err != nil {
		p.mu.Lock()
		p.madeLocked(peer, false)
		p.mu.Unlock()
		return "", nil, err
	}
	dc, err := l.pc.CreateDataChannel(ControlLabel, nil)
	if err != nil {
		p.end(l)
		return "", nil, err
	}
	dc.OnOpen(func() { p.isUp(l) })
	o, err := l.pc.CreateOffer(nil)
	if err == nil {
		var sdp string
		if sdp, err = p.net.describe(ctx, l.pc, o, peerGather); err == nil {
			return l.key.id, []string{sdp}, nil
		}
	}
	p.end(l)
	return "", nil, err
}

// madeLocked ends what Offer began.
func (p *Peers) madeLocked(peer string, ok bool) {
	if p.making[peer]--; p.making[peer] <= 0 {
		delete(p.making, peer)
	}
	if ok {
		delete(p.failed, peer)
		return
	}
	for k, at := range p.failed {
		if time.Since(at) > peerAgain {
			delete(p.failed, k)
		}
	}
	p.failed[peer] = time.Now()
}

func (p *Peers) byID(id string, out bool) *peerLink {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, l := range p.links {
		if k.id == id && k.out == out {
			return l
		}
	}
	return nil
}

// Connect finishes a link of Offer. When ctx ends first, it goes on for the next connection.
func (p *Peers) Connect(ctx context.Context, link string, answers []string) error {
	l := p.byID(link, true)
	if l == nil || len(answers) != 1 {
		return ErrNoLink
	}
	if err := l.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: withoutRelays(answers[0])}); err != nil {
		p.end(l)
		return err
	}
	select {
	case <-l.up:
		return nil
	case <-l.down:
		return ErrNoPath
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Has says whether peer's link is up here.
func (p *Peers) Has(peer, link string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.links[linkKey{peer: peer, id: link}]
	if l == nil || !l.ready {
		return false
	}
	l.since = time.Now()
	return true
}

// Answer takes peer's new link.
func (p *Peers) Answer(ctx context.Context, peer, link string, offers []string) ([]string, error) {
	if len(offers) != 1 {
		return nil, ErrNoLink
	}
	l, err := p.add(linkKey{peer: peer, id: link})
	if err != nil {
		return nil, err
	}
	sdp, err := p.net.answer(ctx, l.pc, offers[0], peerGather)
	if err != nil {
		p.end(l)
		return nil, err
	}
	return []string{sdp}, nil
}

// testPeer is the peer of links that only show whether one can be made. No fingerprint is like it.
const testPeer = "test"

// AnswerTest answers an offer whose connection only shows whether one can be made. It carries nothing, and is over after a
// short while.
func (p *Peers) AnswerTest(ctx context.Context, offers []string) (string, []string, error) {
	id := newID()
	answers, err := p.Answer(ctx, testPeer, id, offers)
	if err != nil {
		return "", nil, err
	}
	time.AfterFunc(testLife, func() {
		if l := p.byID(id, false); l != nil {
			p.end(l)
		}
	})
	return id, answers, nil
}

// use counts a stream on the link until its channel is gone.
func (p *Peers) use(l *peerLink, c *dataConn) {
	p.mu.Lock()
	l.streams++
	p.mu.Unlock()
	go func() {
		select {
		case <-c.gone:
		case <-l.down:
			c.end()
		}
		p.mu.Lock()
		l.streams--
		l.since = time.Now()
		p.mu.Unlock()
	}()
}

type ticketMessage struct {
	Ticket string `json:"ticket"`
}

// Open opens a stream on a link that this side made. The other end gets it as the one that it Expects with the ticket.
func (p *Peers) Open(ctx context.Context, link, ticket string) (PeerStream, error) {
	l := p.byID(link, true)
	if l == nil {
		return nil, ErrNoLink
	}
	dc, err := l.pc.CreateDataChannel(PeerLabel, nil)
	if err != nil {
		return nil, err
	}
	c := newDataConn(dc, true)
	open := make(chan struct{})
	dc.OnOpen(func() { close(open) })
	select {
	case <-open:
	case <-l.down:
		c.drop()
		return nil, ErrNoLink
	case <-ctx.Done():
		c.drop()
		return nil, ctx.Err()
	}
	p.use(l, c)
	b, _ := json.Marshal(ticketMessage{ticket})
	if err := dc.SendText(string(b)); err != nil {
		c.drop()
		return nil, err
	}
	return c, nil
}

func (p *Peers) onChannel(l *peerLink, dc *webrtc.DataChannel) {
	switch dc.Label() {
	case ControlLabel:
		dc.OnOpen(func() { p.isUp(l) })
	case PeerLabel:
		if l.key.out { // only the side that made a link opens streams
			_ = dc.Close()
			return
		}
		c := newDataConn(dc, false)
		took := make(chan struct{})
		dc.OnMessage(func(m webrtc.DataChannelMessage) { // the first; c has the others
			dc.OnMessage(c.onMessage)
			close(took)
			var t ticketMessage
			if !m.IsString || json.Unmarshal(m.Data, &t) != nil {
				go c.drop()
				return
			}
			p.mu.Lock()
			ch := p.expects[t.Ticket]
			delete(p.expects, t.Ticket)
			p.mu.Unlock()
			if ch == nil {
				go c.drop()
				return
			}
			p.use(l, c)
			ch <- c // has room
		})
		time.AfterFunc(ticketTimeout, func() {
			select {
			case <-took:
			default:
				c.drop()
			}
		})
	default:
		_ = dc.Close()
	}
}

// Expect announces a stream. take waits for it; forget must be called in the end, and closes a stream that nobody took.
func (p *Peers) Expect(ticket string) (take func(ctx context.Context) (PeerStream, error), forget func()) {
	ch := make(chan PeerStream, 1)
	p.mu.Lock()
	p.expects[ticket] = ch
	p.mu.Unlock()
	return func(ctx context.Context) (PeerStream, error) {
			select {
			case c := <-ch:
				return c, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}, func() {
			p.mu.Lock()
			delete(p.expects, ticket)
			p.mu.Unlock()
			select {
			case c := <-ch:
				_ = c.Close()
			default:
			}
		}
}

// Count is how many links there are, and how many streams on them.
func (p *Peers) Count() (links, streams int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, l := range p.links {
		if l.ready {
			links++
			streams += l.streams
		}
	}
	return links, streams
}

// Close ends every link.
func (p *Peers) Close() {
	p.mu.Lock()
	p.closed = true
	all := make([]*peerLink, 0, len(p.links))
	for _, l := range p.links {
		all = append(all, l)
	}
	p.mu.Unlock()
	for _, l := range all {
		p.end(l)
	}
}
