// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// A direct connection (PROTOCOL.md, section 11): the two ends set up a session through the server as always, and in it
// tell each other how to reach each other without the server. The connection's bytes then go that way. The session through
// the server stays open without bytes: when it ends, the connection does, so whoever may end it at the server still can.

// Paths of a connection.
const (
	PathRelay       = "relay"        // through the Procy server, as always
	PathDirectFirst = "direct_first" // direct when that works, else through the server
	PathDirect      = "direct"       // direct, or not at all
)

// Codes of a NoDirectError.
const (
	CodeDirectUnsupported = "update_needed"        // the other end's Procy is from before direct connections
	CodeDirectRefused     = "refused_by_device"    // the other end's settings refuse them
	CodeDirectBusy        = "busy"                 // it has too many
	CodeNoDirect          = "no_direct_connection" // the two networks don't allow one
)

// Times that a new link may take (DialOptions.DirectWait). With PathDirectFirst a person waits for it before the first
// byte, so it is short; the next connections go direct when the link needed longer.
const (
	DefaultDirectWait     = 4 * time.Second
	DefaultDirectOnlyWait = 15 * time.Second
	// ShortDirectWait is for PathDirectFirst when a link isn't expected to come up. The attempt goes on after it, so one
	// that does come up is there for the next connection.
	ShortDirectWait = time.Second
	// acceptPathTimeout is how long the accepting side waits for the other's choice.
	acceptPathTimeout = 25 * time.Second
	maxSignal         = 256 << 10
	// finishTimeout bounds the wait for the last bytes of a connection that the other end closed.
	finishTimeout = 30 * time.Second
)

// NoDirectError says why there is no direct connection. It is Dial's error with PathDirect only.
type NoDirectError struct{ Code string }

// DirectCode is e.Code.
func (e *NoDirectError) DirectCode() string { return e.Code }

func (e *NoDirectError) Error() string {
	switch e.Code {
	case CodeDirectUnsupported:
		return "no direct connection: the Procy client on the other side needs an update"
	case CodeDirectRefused:
		return "no direct connection: the settings of the device on the other side refuse them"
	case CodeDirectBusy:
		return "no direct connection: the device on the other side has too many"
	}
	return "no direct connection: the two networks don't allow one"
}

// Links are the direct links of this process to others. A link carries many connections, each a stream of its own. peer
// is the fingerprint of the other end's key, as proven in the session; it only tells links apart.
type Links interface {
	// Link is the ID of a link to peer that is up and that this side made; "": none.
	Link(peer string) string
	// Busy says that waiting for a link to peer makes no sense now: another connection makes one already, or it failed a
	// short while ago.
	Busy(peer string) bool
	// Failed says that the last link to peer that was tried didn't come up, a while ago.
	Failed(peer string) bool
	// Offer starts a new link: its ID, for both ends, and what the other end needs to answer.
	Offer(ctx context.Context, peer string) (link string, offers []string, err error)
	// Connect finishes it with the answers. It returns when the link is up, or can't be. With an error from ctx alone it
	// goes on in the background, for the next connection.
	Connect(ctx context.Context, link string, answers []string) error
	// Open opens a stream on the link; the other end gets it as Take(ticket).
	Open(ctx context.Context, link, ticket string) (Conn, error)

	// Has says whether the link that peer made is up here.
	Has(peer, link string) bool
	// Answer takes a new link from peer. An error with a DirectCode() string says why not.
	Answer(ctx context.Context, peer, link string, offers []string) (answers []string, err error)
	// Expect announces a stream with the ticket. take waits for it; forget must be called in the end.
	Expect(ticket string) (take func(ctx context.Context) (Conn, error), forget func())
}

// DirectHello is the direct part of a hello: the sender would like a direct connection.
type DirectHello struct {
	Link string `json:"link,omitempty"` // of an earlier connection
}

// DirectAnswer is the direct part of an answer. Without one, the other end doesn't know direct connections.
type DirectAnswer struct {
	Code   string `json:"code,omitempty"`   // why not
	Ticket string `json:"ticket,omitempty"` // names the stream; a secret, so it proves who opens it
	Link   bool   `json:"link,omitempty"`   // the hello's link is up: nothing to signal
}

// signal is a message after the answer. The dialing side sends Offers, gets Answers, and says at last what it uses.
type signal struct {
	Offers  []string `json:"offers,omitempty"`
	Answers []string `json:"answers,omitempty"`
	Link    string   `json:"link,omitempty"` // with Offers
	Code    string   `json:"code,omitempty"`
	Path    string   `json:"path,omitempty"` // PathRelay or PathDirect
}

func writeSignal(w io.Writer, s signal) error {
	j, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if len(j) > maxSignal {
		return errors.New("session: the offers are too large")
	}
	_, err = w.Write(append(binary.BigEndian.AppendUint32(make([]byte, 0, 4+len(j)), uint32(len(j))), j...)) // #nosec G115 -- <= maxSignal
	return err
}

func readSignal(r io.Reader) (signal, error) {
	var s signal
	var n [4]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return s, err
	}
	l := binary.BigEndian.Uint32(n[:])
	if l > maxSignal {
		return s, errors.New("session: a signal that is too large")
	}
	b := make([]byte, l)
	if _, err := io.ReadFull(r, b); err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}

// helloDirect is the hello's direct part; nil when the connection isn't to be direct.
func (o DialOptions) helloDirect() *DirectHello {
	if o.Links == nil || (o.Path != PathDirect && o.Path != PathDirectFirst) {
		return nil
	}
	if o.Path == PathDirectFirst && o.Links.Busy(o.PeerKey) {
		return nil // it would only wait
	}
	return &DirectHello{Link: o.Links.Link(o.PeerKey)}
}

// dialPath decides the path after the answer, and returns what carries the connection.
func (o DialOptions) dialPath(ctx context.Context, tc *tls.Conn, raw io.Closer, hello *DirectHello, a *DirectAnswer) (Conn, error) {
	relay := &tlsConn{Conn: tc, raw: raw}
	through := func(why string) (Conn, error) {
		if o.Path == PathDirect {
			return nil, &NoDirectError{why}
		}
		if o.Report != nil && o.Path == PathDirectFirst {
			o.Report(PathReport{Path: PathRelay, Why: why})
		}
		return relay, nil
	}
	if hello == nil {
		return through(CodeNoDirect)
	}
	if a == nil || a.Code != "" || a.Ticket == "" {
		if a == nil {
			return through(CodeDirectUnsupported)
		}
		return through(a.Code)
	}
	wait := o.DirectWait
	if wait <= 0 {
		wait = DefaultDirectWait
		if o.Path == PathDirect {
			wait = DefaultDirectOnlyWait
		}
	}
	if o.Path == PathDirectFirst && o.Links.Failed(o.PeerKey) {
		wait = min(wait, ShortDirectWait)
	}
	dctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	link := ""
	if a.Link {
		link = hello.Link
	}
	data, code, err := o.dialDirect(dctx, tc, link, a.Ticket)
	if err != nil {
		return nil, err
	}
	if data != nil {
		if err := writeSignal(tc, signal{Path: PathDirect}); err != nil {
			_ = data.Close()
			return nil, err
		}
		return newDirectConn(data, relay, o.Report), nil
	}
	if err := writeSignal(tc, signal{Path: PathRelay, Code: code}); err != nil {
		return nil, err
	}
	return through(code)
}

// dialDirect opens the stream, over a new link if link is "". Without one there is a code; err is an error of the
// session itself.
func (o DialOptions) dialDirect(ctx context.Context, tc *tls.Conn, link, ticket string) (data Conn, code string, err error) {
	if link == "" {
		var offers []string
		if link, offers, err = o.Links.Offer(ctx, o.PeerKey); err != nil {
			offers = nil
		}
		// also without offers: the other end waits for this message
		if err = writeSignal(tc, signal{Offers: offers, Link: link}); err != nil {
			return nil, "", err
		}
		s, err := readSignal(tc)
		if err != nil {
			return nil, "", err
		}
		if len(s.Answers) == 0 {
			if s.Code == "" {
				s.Code = CodeNoDirect
			}
			return nil, s.Code, nil
		}
		if o.Links.Connect(ctx, link, s.Answers) != nil {
			return nil, CodeNoDirect, nil
		}
	}
	if data, err = o.Links.Open(ctx, link, ticket); err != nil {
		return nil, CodeNoDirect, nil
	}
	return data, "", nil
}

// answerDirect is the answer's direct part to the hello of peer, and what then runs acceptPath.
func (o AcceptOptions) answerDirect(peer string, h *DirectHello) (*DirectAnswer, *expected) {
	switch {
	case h == nil:
		return nil, nil
	case o.Links == nil:
		return &DirectAnswer{Code: CodeDirectRefused}, nil
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	e := &expected{links: o.Links, report: o.Report, peer: peer, linked: h.Link != "" && o.Links.Has(peer, h.Link)}
	ticket := base64.RawURLEncoding.EncodeToString(b)
	e.take, e.forget = o.Links.Expect(ticket)
	return &DirectAnswer{Ticket: ticket, Link: e.linked}, e
}

// expected is a stream that may come for a connection.
type expected struct {
	links  Links
	report func(PathReport)
	peer   string
	linked bool
	take   func(ctx context.Context) (Conn, error)
	forget func()
}

func (e *expected) done() {
	if e != nil {
		e.forget()
	}
}

// acceptPath is the accepting side of dialPath, after the answer. e is nil for a connection that isn't direct.
func (e *expected) acceptPath(ctx context.Context, relay *tlsConn) (Conn, error) {
	if e == nil {
		return relay, nil
	}
	defer e.forget()
	ctx, cancel := context.WithTimeout(ctx, acceptPathTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = relay.raw.Close() })
	defer stop()
	if !e.linked {
		s, err := readSignal(relay.Conn)
		if err != nil {
			return nil, err
		}
		reply := signal{Code: CodeNoDirect}
		if len(s.Offers) > 0 {
			if answers, aerr := e.links.Answer(ctx, e.peer, s.Link, s.Offers); aerr == nil {
				reply = signal{Answers: answers}
			} else if nd := (interface{ DirectCode() string })(nil); errors.As(aerr, &nd) {
				reply.Code = nd.DirectCode()
			}
		}
		if err := writeSignal(relay.Conn, reply); err != nil {
			return nil, err
		}
	}
	s, err := readSignal(relay.Conn)
	if err != nil {
		return nil, err
	}
	switch s.Path {
	case PathRelay:
		if e.report != nil {
			e.report(PathReport{Path: PathRelay, Why: s.Code})
		}
		return relay, nil
	case PathDirect:
		data, err := e.take(ctx)
		if err != nil {
			return nil, fmt.Errorf("the direct stream didn't come: %w", err)
		}
		return newDirectConn(data, relay, e.report), nil
	}
	return nil, errors.New("session: an unknown path")
}

// bye is what a side sends on the session through the server before it closes the connection: what it wrote may still be on
// its way. Without it the session was ended from outside.
const bye = 1

const byeWait = time.Second

// directConn is a connection whose bytes go directly. The session through the server is open beside it.
type directConn struct {
	data    Conn
	control *tlsConn
	once    sync.Once
	done    chan struct{}

	report    func(PathReport) // or nil
	reporting sync.Mutex
	reported  bool // the last report

	sent, received atomic.Int64
}

func newDirectConn(data Conn, control *tlsConn, report func(PathReport)) *directConn {
	c := &directConn{data: data, control: control, done: make(chan struct{}), report: report}
	go c.watch()
	if report != nil {
		c.tell(false)
		go func() {
			t := time.NewTicker(PathEvery)
			defer t.Stop()
			for {
				select {
				case <-c.done:
					return
				case <-t.C:
					c.tell(false)
				}
			}
		}()
	}
	return c
}

// tell sends a report; none after the last.
func (c *directConn) tell(last bool) {
	if c.report == nil {
		return
	}
	c.reporting.Lock()
	defer c.reporting.Unlock()
	if !c.reported {
		c.reported = last
		c.report(PathReport{Path: PathDirect, Sent: c.sent.Load(), Received: c.received.Load()})
	}
}

// watch ends the connection with its session.
func (c *directConn) watch() {
	b := make([]byte, 1)
	n, _ := io.ReadFull(c.control.Conn, b)
	if n == 1 && b[0] == bye {
		t := time.NewTimer(finishTimeout)
		defer t.Stop()
		select {
		case <-c.done:
		case <-t.C:
		}
	}
	_ = c.data.Close()
	c.tell(true)
	_ = c.control.Close()
	c.once.Do(func() { close(c.done) })
}

func (c *directConn) Read(p []byte) (int, error) {
	n, err := c.data.Read(p)
	c.received.Add(int64(n))
	return n, err
}

func (c *directConn) Write(p []byte) (int, error) {
	n, err := c.data.Write(p)
	c.sent.Add(int64(n))
	return n, err
}

func (c *directConn) CloseWrite() error { return c.data.CloseWrite() }

// Close waits a moment until the other end was told: whoever carries the session may close it right after.
func (c *directConn) Close() error {
	c.once.Do(func() {
		close(c.done)
		_ = c.data.Close()
		told := make(chan struct{})
		go func() {
			defer close(told)
			t := time.AfterFunc(abortWait, func() { _ = c.control.raw.Close() })
			defer t.Stop()
			c.tell(true)
			_, _ = c.control.Conn.Write([]byte{bye})
			_ = c.control.Close()
		}()
		t := time.NewTimer(byeWait)
		defer t.Stop()
		select {
		case <-told:
		case <-t.C:
		}
	})
	return nil
}

// Traffic is how a connection's bytes go now (PathRelay or PathDirect), and how many went directly, to and from the other
// end.
type Traffic struct {
	Path           string
	Sent, Received int64
}

// TrafficOf is c's.
func TrafficOf(c Conn) Traffic {
	switch c := c.(type) {
	case *directConn:
		return Traffic{Path: PathDirect, Sent: c.sent.Load(), Received: c.received.Load()}
	case *Stream:
		return c.traffic()
	}
	return Traffic{Path: PathRelay}
}

// PathRequest is the channel request (want_reply false, payload PathReport) with which a device tells the Procy server how a
// connection's bytes go, on the connection's channel (DialOptions.Report, AcceptOptions.Report).
const PathRequest = "procy-path"

// PathEvery is how often there is a PathReport while a connection is direct.
const PathEvery = 30 * time.Second

// PathReport is the payload of PathRequest. The bytes are all that went directly so far, not through the server.
type PathReport struct {
	Path     string `json:"path"`
	Sent     int64  `json:"sent"`     // by the device that reports
	Received int64  `json:"received"` // by it
	// Why is the code of the NoDirectError, with PathRelay.
	Why string `json:"why,omitempty"`
}
