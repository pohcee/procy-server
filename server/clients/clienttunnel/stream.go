package clienttunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/tunnelactivity"
)

// Errors of OpenStream and of the stream it returns. The dispatch package exports them.
var (
	// ErrTargetNotAllowed: the client's tunnel_allowed setting doesn't allow the target. A client that limits its
	// targets also answers so for a host name it can't resolve.
	ErrTargetNotAllowed = errors.New("the device doesn't allow connections to this address")
	// ErrTargetUnreachable: the device couldn't connect to the target, or the target closed the connection without
	// sending anything (a client doesn't tell the two apart).
	ErrTargetUnreachable = errors.New("the device can't reach this address, or it closed the connection")
	// ErrDeviceGone: the device's connection ended or doesn't answer.
	ErrDeviceGone = errors.New("the device doesn't answer")
	// ErrDeviceConnectionLost: the device's connection to the server ended while the stream ran. x/crypto/ssh ends
	// its channels with io.EOF then, as at the device's own end; a stream reports this instead, so that a cut isn't
	// taken for a normal end.
	ErrDeviceConnectionLost = fmt.Errorf("%w: its connection to the server ended", ErrDeviceGone)
)

// eofGrace is how long an EOF on a connection the server didn't register (Register; tests' stand-ins) waits for the
// connection to end, which tells a cut from the device's end: x/crypto/ssh ends the channels just before the
// connection. A registered connection's read clock tells at once.
const eofGrace = 100 * time.Millisecond

// connLost returns what tells whether conn ended under a stream that read io.EOF.
func connLost(conn ssh.Conn) func() bool {
	if v, ok := deviceConns.Load(conn); ok {
		if c := v.(deviceConn).clock; c != nil {
			return c.broken
		}
	}
	gone := connGone(conn)
	if gone == nil {
		return func() bool { return false }
	}
	return func() bool {
		t := time.NewTimer(eofGrace)
		defer t.Stop()
		select {
		case <-gone:
			return true
		case <-t.C:
			return false
		}
	}
}

// connEnds are the device connections streams watch: closed when the connection ended.
var connEnds sync.Map // ssh.Conn → chan struct{}

// connGone is closed when conn ended; one watcher per connection.
func connGone(conn ssh.Conn) <-chan struct{} {
	if conn == nil {
		return nil
	}
	if c, ok := connEnds.Load(conn); ok {
		return c.(chan struct{})
	}
	ch := make(chan struct{})
	c, loaded := connEnds.LoadOrStore(conn, ch)
	if !loaded {
		go func() {
			defer connEnds.Delete(conn)
			defer func() { _ = recover() }() // a stand-in connection without Wait (tests): never seen ending
			_ = conn.Wait()
			close(ch)
		}()
	}
	return c.(chan struct{})
}

const (
	// streamOpenTimeout bounds the device's answer to opening a channel.
	streamOpenTimeout = 20 * time.Second
	// streamFirstAnswer is how long OpenStream waits to learn whether the target could be reached. A client accepts
	// the channel before it connects to the target, and closes it again when it can't. A target that speaks first
	// (SSH) ends the wait with its first bytes; for one that waits for the user's (RDP) there is nothing to wait for.
	streamFirstAnswer = time.Second
	// streamChunk is the most bytes moved at once.
	streamChunk = 32 << 10
)

// StreamRequest asks for a connection to Host:Port as the device sees it.
type StreamRequest struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	// Scheme is what is spoken over the stream ("ssh" or "rdp"), for the activity log.
	Scheme string `json:"scheme"`
	// SourceIP and SourcePort are the user's address, for the activity log.
	SourceIP   string `json:"source_ip"`
	SourcePort int    `json:"source_port"`
	// Person is the signed-in user of a browser terminal or drive, for the activity log (recorded as readable on
	// the server). Optional in JSON: a node before it leaves it out, and ignores it.
	Person string `json:"person,omitempty"`
}

// source is the user's address; an unknown one is recorded as 0.0.0.0, so that the stream is always recorded.
func (r StreamRequest) source() (net.IP, int) {
	port := r.SourcePort
	if port < 0 || port > 65535 {
		port = 0
	}
	addr, err := netip.ParseAddr(r.SourceIP)
	if err != nil {
		return net.IPv4zero, port
	}
	return net.IP(addr.Unmap().WithZone("").AsSlice()), port
}

// StreamOptions account for a stream as for a tunnel's connection.
type StreamOptions struct {
	Bytes    *metering.TunnelBytes  // nil: not metered; OpenStream and the stream close it
	Rate     RateFunc               // nil: not limited
	Activity *tunnelactivity.Tunnel // nil: not recorded

	// tests; 0: the constants above
	openTimeout, firstAnswer time.Duration

	// sessions (OpenSession)
	activityKey   string                // the activity record's key; "": made by the recorder
	noFirstAnswer bool                  // return at once, without waiting to learn whether the target was reached
	outcome       func() (string, bool) // the device's result: a failure's code, and whether it failed
	reason        func(deviceEOF bool) string
	onEnd         func() // called once when the stream ended; nil: nothing
	// reason is the record's reason of a session that didn't fail, by whether the device ended its channel; nil: ""
}

// stream is a connection to a target through a device. Reads and writes of the SSH channel run in two goroutines,
// so that closing the stream frees its users at once, also when the device doesn't answer anymore.
type stream struct {
	ch        io.ReadWriter // limited and counted
	raw       ssh.Channel
	halfClose bool                  // see streamChannel
	wroteEOF  atomic.Bool           // closeWrite was called: an end without an answer is an end, not an unreachable target
	outcome   func() (string, bool) // nil: none
	reason    func(deviceEOF bool) string
	deviceEOF atomic.Bool // the device ended its direction of the channel
	lost      func() bool // after io.EOF: the device's connection ended (connLost)
	rec       *tunnelactivity.Conn
	bytes     *metering.TunnelBytes
	cancel    context.CancelFunc // of the limits' waits

	stopWatch func() bool // releases the hook on the caller's context
	onEnd     func()      // nil: nothing

	reads   chan chunk
	readMu  sync.Mutex // guards rest and readErr
	rest    []byte
	readErr error

	writeMu sync.Mutex // guards wbuf until the stream ends
	wbuf    []byte
	writes  chan []byte
	written chan writeResult

	closeOnce sync.Once
	closed    chan struct{} // the user closed the stream, or the context ended
	closeErr  error         // set before closed is closed
	endOnce   sync.Once
	ended     chan struct{} // closed, or the device's end is over
}

type chunk struct {
	b   []byte
	err error
}

type writeResult struct {
	n   int
	err error
}

// OpenStream connects to req's target through the device's SSH connection, as a tunnel's connection does, but for the
// caller instead of a listening port. The stream ends when the caller closes it, ctx ends, or the device's end is
// over; then its counting and its activity record end too. What the target sent before it closed can still be read.
// The caller must close the stream, or end ctx.
//
// When the device's connection to the target takes longer than streamFirstAnswer, and for RDP, the stream is returned before the
// outcome is known; its Read then returns ErrTargetUnreachable.
func OpenStream(ctx context.Context, conn ssh.Conn, req StreamRequest, o StreamOptions) (io.ReadWriteCloser, error) {
	s, err := openPlain(ctx, conn, req, o)
	if err != nil {
		return nil, err // not a nil *stream in the interface
	}
	return s, nil
}

// openPlain is OpenStream, returning the stream itself.
func openPlain(ctx context.Context, conn ssh.Conn, req StreamRequest, o StreamOptions) (*stream, error) {
	s, err := openStream(ctx, conn, req, o, streamChannel{kind: "rport", data: []byte(net.JoinHostPort(req.Host, strconv.Itoa(req.Port)))})
	if err != nil {
		return nil, err
	}
	if req.Scheme == "rdp" || o.noFirstAnswer {
		return s, nil
	}
	if o.firstAnswer == 0 {
		o.firstAnswer = streamFirstAnswer
	}
	wait := time.NewTimer(o.firstAnswer)
	defer wait.Stop()
	select {
	case c := <-s.reads:
		if errors.Is(c.err, ErrTargetUnreachable) {
			s.Close()
			return nil, c.err
		}
		s.rest, s.readErr = c.b, c.err
	case <-wait.C:
	case <-s.closed:
		return nil, s.closeErr
	}
	return s, nil
}

// streamChannel is the channel a stream is opened on.
type streamChannel struct {
	kind string // "rport", or session.ChannelType
	data []byte
	// halfClose: the device passes on the end of one direction (a procy-connect channel). Then the device's end of its
	// direction doesn't end the stream, and the stream can be half-closed. A client before procy-connect closes both
	// directions at the end of either, so an rport channel never gets a half-close.
	halfClose bool
	// requests gets the channel's requests (the device's result); nil: discarded
	requests func(<-chan *ssh.Request)
}

func openStream(ctx context.Context, conn ssh.Conn, req StreamRequest, o StreamOptions, sc streamChannel) (*stream, error) {
	if o.openTimeout == 0 {
		o.openTimeout = streamOpenTimeout
	}
	if o.Bytes == nil {
		o.Bytes = &metering.TunnelBytes{} // belongs to no Meter: only the totals for the activity record
	}
	ip, port := req.source()
	rec := o.Activity.OpenKey(ip, port, o.activityKey)

	ch, err := openStreamChannel(ctx, conn, sc, o.openTimeout)
	if err != nil {
		rec.Fail("could not reach the target: " + err.Error())
		o.Bytes.Close()
		if o.onEnd != nil {
			o.onEnd()
		}
		return nil, err
	}

	limitCtx, cancel := context.WithCancel(ctx)
	s := &stream{
		ch:        newThrottledChannel(limitCtx, &countingChannel{ReadWriteCloser: ch, bytes: o.Bytes}, o.Rate),
		raw:       ch,
		halfClose: sc.halfClose,
		rec:       rec,
		bytes:     o.Bytes,
		cancel:    cancel,
		outcome:   o.outcome,
		reason:    o.reason,
		reads:     make(chan chunk),
		writes:    make(chan []byte),
		written:   make(chan writeResult, 1),
		closed:    make(chan struct{}),
		ended:     make(chan struct{}),
		lost:      connLost(conn),
		onEnd:     o.onEnd,
	}
	s.stopWatch = context.AfterFunc(ctx, func() { s.closeWith(ctx.Err()) })
	go s.pumpReads()
	go s.pumpWrites()
	return s, nil
}

// openStreamChannel opens a channel to remote; the caller gets an answer when ctx ends or after timeout, also from a
// device that gives none.
func openStreamChannel(ctx context.Context, conn ssh.Conn, sc streamChannel, timeout time.Duration) (ssh.Channel, error) {
	type opened struct {
		ch  ssh.Channel
		err error
	}
	res := make(chan opened, 1)
	go func() {
		ch, reqs, err := conn.OpenChannel(sc.kind, sc.data)
		if err == nil {
			if sc.requests != nil {
				go sc.requests(reqs)
			} else {
				go ssh.DiscardRequests(reqs)
			}
		}
		res <- opened{ch, err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	abandon := func() {
		if r := <-res; r.err == nil {
			_ = r.ch.Close()
		}
	}
	select {
	case r := <-res:
		var refused *ssh.OpenChannelError
		switch {
		case r.err == nil:
			return r.ch, nil
		case errors.As(r.err, &refused) && strings.HasPrefix(refused.Message, resumeRejectedPrefix):
			return nil, fmt.Errorf("%w: %s", ErrResumeUnknown, refused.Message)
		case errors.As(r.err, &refused) && refused.Reason == ssh.Prohibited:
			if err := deviceRejection(refused.Message); err != nil { // [connections] of the device
				return nil, err
			}
			return nil, fmt.Errorf("%w: %s", ErrTargetNotAllowed, refused.Message)
		case errors.As(r.err, &refused):
			return nil, fmt.Errorf("%w: %w", ErrTargetUnreachable, r.err)
		default:
			return nil, fmt.Errorf("%w: %w", ErrDeviceGone, r.err)
		}
	case <-ctx.Done():
		go abandon()
		return nil, ctx.Err()
	case <-timer.C:
		go abandon()
		return nil, fmt.Errorf("%w within %s", ErrDeviceGone, timeout)
	}
}

// pumpReads hands what the device sends to Read. It alternates between two buffers: the reader is done with one when
// it takes the other.
func (s *stream) pumpReads() {
	bufs := [2][]byte{make([]byte, streamChunk), make([]byte, streamChunk)}
	answered := false
	for i := 0; ; i++ {
		buf := bufs[i%2]
		n, err := s.ch.Read(buf)
		answered = answered || n > 0
		if errors.Is(err, io.EOF) && s.lostConnection() {
			err = ErrDeviceConnectionLost
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				s.deviceEOF.Store(true)
			}
			if errors.Is(err, io.EOF) && !answered && !s.halfClose && !s.wroteEOF.Load() {
				err = ErrTargetUnreachable
			}
			if !s.halfClose || !errors.Is(err, io.EOF) {
				s.end(err)
			}
		}
		select {
		case s.reads <- chunk{buf[:n], err}:
		case <-s.closed:
			return
		}
		if err != nil {
			return
		}
	}
}

// lostConnection tells whether the device's connection ended (after io.EOF).
func (s *stream) lostConnection() bool { return s.lost != nil && s.lost() }

func (s *stream) pumpWrites() {
	for {
		select {
		case b := <-s.writes:
			n, err := s.ch.Write(b)
			s.written <- writeResult{n, err}
		case <-s.ended:
			return
		}
	}
}

func (s *stream) Read(p []byte) (int, error) {
	s.readMu.Lock()
	defer s.readMu.Unlock()
	if len(p) == 0 {
		return 0, nil
	}
	for {
		select {
		case <-s.closed:
			return 0, s.closeErr
		default:
		}
		if len(s.rest) > 0 {
			n := copy(p, s.rest)
			s.rest = s.rest[n:]
			return n, nil
		}
		if s.readErr != nil {
			return 0, s.readErr
		}
		select {
		case c := <-s.reads:
			s.rest, s.readErr = c.b, c.err
		case <-s.closed:
		}
	}
}

// Write returns once p is handed to the device's connection, or the stream has ended.
func (s *stream) Write(p []byte) (int, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	done := 0
	for done < len(p) {
		select {
		case <-s.ended: // checked first: the pump may still hold wbuf
			return done, s.writeErr()
		default:
		}
		s.wbuf = append(s.wbuf[:0], p[done:min(len(p), done+streamChunk)]...)
		select {
		case s.writes <- s.wbuf:
		case <-s.ended:
			return done, s.writeErr()
		}
		select {
		case r := <-s.written:
			done += r.n
			if errors.Is(r.err, io.EOF) {
				return done, io.ErrClosedPipe // the device closed the channel
			}
			if r.err != nil {
				return done, r.err
			}
		case <-s.ended:
			return done, s.writeErr()
		}
	}
	return done, nil
}

// CloseWrite ends the direction to the device with the channel's EOF; what was written before is still sent. Sessions
// have it, through halfCloser: a procy-connect channel passes the end on; a client ends an rport channel both ways at
// its EOF, and the stream then ends as at an end.
func (s *stream) closeWrite() error {
	s.writeMu.Lock() // writes are handed over one by one: none is pending while this is held
	defer s.writeMu.Unlock()
	select {
	case <-s.ended:
		return s.writeErr()
	default:
	}
	s.wroteEOF.Store(true)
	return s.raw.CloseWrite()
}

// writeErr is the error of writes after the stream ended.
func (s *stream) writeErr() error {
	select {
	case <-s.closed:
		return s.closeErr
	default:
		return io.ErrClosedPipe
	}
}

// Close ends the stream in both directions; what was written before is still sent.
func (s *stream) Close() error {
	s.stopWatch()
	s.closeWith(io.ErrClosedPipe)
	return nil
}

func (s *stream) closeWith(err error) {
	s.closeOnce.Do(func() {
		s.closeErr = err
		close(s.closed)
		s.end(err)
	})
}

// end closes the device's end and ends the accounting.
func (s *stream) end(err error) {
	s.endOnce.Do(func() {
		close(s.ended)
		s.cancel()
		if s.onEnd != nil {
			s.onEnd()
		}
		toUser, toDevice := s.bytes.Totals()
		s.bytes.Close()
		deviceEOF := s.deviceEOF.Load() // before the close below, which ends reading too
		record := func() {
			switch code, failed := s.deviceOutcome(); {
			case errors.Is(err, ErrTargetUnreachable):
				s.rec.Fail("the target could not be reached, or closed the connection without answering")
			case failed:
				s.rec.Fail(code)
			case s.reason != nil:
				s.rec.CloseBecause(time.Time{}, s.reason(deviceEOF), toDevice, toUser)
			default:
				s.rec.Close(toDevice, toUser)
			}
		}
		if s.outcome == nil {
			record()
		}
		// it waits for the device's connection, which may be stuck
		go func() {
			_ = s.raw.Close()
			if s.outcome != nil { // the device's result may come just before the channel's end
				record()
			}
		}()
	})
}

// deviceOutcome is the device's own result of a session: a failure's code, and whether it failed. It may wait a
// little for the device's result after the channel was closed.
func (s *stream) deviceOutcome() (string, bool) {
	if s.outcome == nil {
		return "", false
	}
	return s.outcome()
}
