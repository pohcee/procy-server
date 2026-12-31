// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// Limits of resumable streams (PROTOCOL.md, section 10).
const (
	// DefaultWindow is the most credit a receiver gives ahead of what its application has read, and the most a
	// sender keeps unacknowledged.
	DefaultWindow = 4 << 20
	// InitialWindow is the first limit, given in the hello and the answer.
	InitialWindow = 256 << 10
	// MinWindow is what each direction of a stream may always use; a new connection for which this doesn't fit in
	// the budget isn't resumable.
	MinWindow = 64 << 10
	// DefaultHold is how long a device holds a detached stream.
	DefaultHold = 90 * time.Second
	// DefaultHolderMemory is a Holder's budget.
	DefaultHolderMemory = 64 << 20
	// DefaultDialMemory is the budget of the streams that Dial makes, when DialOptions.Budget is nil.
	DefaultDialMemory = 256 << 20
	// DefaultMaxStreams is the most streams a Holder holds, attached or not.
	DefaultMaxStreams = 256
)

var (
	// ErrAborted is a stream that the peer ended by intent (ABORT).
	ErrAborted = errors.New("session: the peer ended the connection")
	// ErrExpired is a stream that wasn't continued within the hold time.
	ErrExpired = errors.New("session: not continued within the hold time")
	// ErrProtocol is a stream that ended because the peer broke the protocol.
	ErrProtocol = errors.New("session: protocol error")
)

var (
	errWriteClosed = errors.New("session: write after CloseWrite")
	errEnded       = errors.New("session: the stream has ended")
)

// abortWait bounds the write of an ABORT to a peer that doesn't read.
var abortWait = 5 * time.Second

// Stream is one end of a resumable connection. It implements Conn: Read, Write, CloseWrite, and Close, which ends
// the stream gracefully when the application has ended both directions and sends ABORT otherwise. Read and Write
// block while the stream is detached.
//
// On the person's side nothing ends a detached stream by itself: the device holds it, but the person's end has no
// timer. Whoever Dials with Resume needs a keeper that watches Detached, calls Reattach, and calls Abort in the end
// (when it gives up, or the application is gone); without one, a detached stream keeps its memory and blocks Read
// and Write for ever. The device's streams end by themselves when the hold expires.
type Stream struct {
	mu   sync.Mutex
	cond *sync.Cond

	attachMu sync.Mutex // one attachment at a time is being set up (Reattach, AcceptAttach)

	budget   *Budget
	maxAhead uint64        // the most credit given, the most kept
	hold     time.Duration // device: hold after a drop; person: the device's hold, for Hold
	holdsOn  bool          // the hold timer runs (device)
	person   bool          // the person's side: a clean end needs the device's end too (peerEnded)
	id       string        // the secret
	target   string

	// sending
	kept      chunks // from base: written by the application, not acknowledged
	base      uint64 // the peer's application has read everything before
	next      uint64 // the next offset to send on the current attachment
	high      uint64 // the highest offset ever sent, for Resent
	peerLimit uint64 // DATA may go up to this offset
	sendHeld  int64  // taken from the budget for kept; >= MinWindow
	wclosed   bool
	finSent   bool // on the current attachment
	finEver   bool
	finAcked  bool

	// receiving
	rbuf     chunks
	recv     uint64 // what arrived, FIN counted
	consumed uint64 // what the application read, FIN counted once it read io.EOF
	limit    uint64 // the peer may send DATA up to this offset; never goes down
	recvHeld int64  // taken from the budget for limit - consumed; >= MinWindow
	curWin   uint64 // the credit given ahead of consumed now; grows to maxAhead
	ackedOff uint64 // the last ACK sent
	ackDue   bool
	bulk     bool // the ACK is due because ackEvery bytes were read: the application keeps reading
	ackTimer *time.Timer
	peerFin  bool
	readEOF  bool
	// peerEnded: the device ended the stream cleanly (its END frame, or resume_closed).
	peerEnded bool

	att       *attachment
	epoch     uint64
	detached  chan struct{}
	holdTimer *time.Timer
	dropped   time.Time // when the last attachment ended

	ended    bool
	err      error
	done     chan struct{}
	onEnd    func(s *Stream) // called once, without s.mu, when the stream ended; set before the first attachment
	endOnce  sync.Once
	released bool

	direct []*directConn // the attachments that were direct, for TrafficOf

	st StreamStats
}

// StreamStats counts what a Stream did.
type StreamStats struct {
	Attachments  int
	Sent, Resent uint64 // bytes of DATA written to attachments; of them, written more than once
	Received     uint64 // bytes of DATA taken from attachments
	Kept         int    // bytes kept unacknowledged now
	MaxKept      int    // the most bytes kept unacknowledged at once
}

type attachment struct {
	rw   io.ReadWriteCloser
	once sync.Once
	// draining: ABORT went out; the reader discards what comes until the peer closes (closing at once could reset
	// the transport and lose the ABORT), at most abortWait.
	draining atomic.Bool
	drainEnd *time.Timer
}

func (a *attachment) close() { a.once.Do(func() { _ = a.rw.Close() }) }

// streamConfig makes a stream whose budget is already reserved (reserve).
type streamConfig struct {
	budget    *Budget
	maxAhead  int
	hold      time.Duration
	holdsOn   bool
	person    bool
	id        string
	target    string
	recvInit  int64  // the first limit given to the peer (reserved)
	peerLimit uint64 // the first limit the peer gave
}

// reserve takes what a new stream always needs, MinWindow each way, and up to InitialWindow for its first limit. ok
// is false when even the minimum doesn't fit.
func reserve(b *Budget, maxAhead int) (recvInit int64, ok bool) {
	if !b.take(2 * MinWindow) {
		return 0, false
	}
	return MinWindow + b.takeUpTo(int64(min(InitialWindow, maxAhead))-MinWindow), true
}

func normWindow(w int) int {
	if w <= 0 {
		return DefaultWindow
	}
	return max(w, MinWindow)
}

func newStream(c streamConfig) *Stream {
	s := &Stream{
		budget: c.budget, maxAhead: uint64(normWindow(c.maxAhead)), // #nosec G115 -- > 0
		hold: c.hold, holdsOn: c.holdsOn, person: c.person, id: c.id,
		target: c.target, peerLimit: c.peerLimit, sendHeld: MinWindow,
		limit: uint64(c.recvInit), recvHeld: c.recvInit, curWin: uint64(c.recvInit), // #nosec G115 -- > 0
		detached: make(chan struct{}), done: make(chan struct{}),
	}
	s.cond = sync.NewCond(&s.mu)
	close(s.detached)
	return s
}

// Read implements io.Reader; io.EOF after the peer's FIN.
func (s *Stream) Read(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.err == nil && s.rbuf.Len() == 0 && !s.peerFin {
		s.cond.Wait()
	}
	if s.err != nil {
		return 0, s.err
	}
	if s.rbuf.Len() > 0 {
		if len(p) == 0 {
			return 0, nil
		}
		n := s.rbuf.ReadInto(p)
		s.consumed += uint64(n) // #nosec G115 -- n >= 0
		s.noteConsumedLocked()
		return n, nil
	}
	if !s.readEOF {
		s.readEOF = true
		s.consumed = s.recv // the FIN counts once it was read
		s.ackDue = true
		s.cond.Broadcast()
		s.checkDoneLocked()
	}
	return 0, io.EOF
}

// Write implements io.Writer: p is kept until the peer's application has read it. It blocks while the peer's credit
// or the budget is used up.
func (s *Stream) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for len(p) > 0 {
		var room int
		for {
			if s.err != nil {
				return n, s.err
			}
			if s.wclosed || s.ended {
				return n, errWriteClosed
			}
			if room = s.sendRoomLocked(len(p)); room > 0 {
				break
			}
			s.cond.Wait()
		}
		s.kept.Append(p[:room])
		s.st.MaxKept = max(s.st.MaxKept, s.kept.Len())
		p = p[room:]
		n += room
		s.cond.Broadcast()
	}
	return n, nil
}

// sendRoomLocked is how many of want bytes may be kept now: within the peer's credit, maxAhead and the budget.
func (s *Stream) sendRoomLocked(want int) int {
	kept := uint64(s.kept.Len()) // #nosec G115
	end := s.base + kept
	if s.peerLimit <= end || kept >= s.maxAhead {
		return 0
	}
	r := min(uint64(want), s.peerLimit-end, s.maxAhead-kept) // #nosec G115
	if need := int64(kept+r) - s.sendHeld; need > 0 {        // #nosec G115 -- <= maxAhead
		s.sendHeld += s.budget.takeUpTo(need)
		r = min(r, uint64(s.sendHeld)-kept) // #nosec G115 -- sendHeld >= kept
	}
	return int(r) // #nosec G115 -- <= want
}

// CloseWrite sends FIN after the last byte.
func (s *Stream) CloseWrite() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.wclosed = true
	s.cond.Broadcast()
	return nil
}

// Close ends the stream: gracefully if the application ended both directions (CloseWrite was called and Read
// returned io.EOF), else at once with ABORT. A graceful stream finishes in the background (its last ACKs, perhaps
// after a cut); Abort ends it at once.
func (s *Stream) Close() error {
	s.mu.Lock()
	if s.ended || (s.wclosed && s.readEOF) {
		s.mu.Unlock()
		return nil
	}
	s.failLocked(net.ErrClosed, true)
	s.mu.Unlock()
	s.runOnEnd()
	return nil
}

// Abort ends the stream at once, even one that Close is finishing gracefully: ABORT is sent if attached, Read and
// Write return net.ErrClosed. For a person who gives up (Ctrl-C, no attachment within the hold time).
func (s *Stream) Abort() {
	s.mu.Lock()
	s.failLocked(net.ErrClosed, true)
	s.mu.Unlock()
	s.runOnEnd()
}

// Detached is closed when the current attachment ends (a new channel is returned after an attachment), and when
// the stream isn't attached.
func (s *Stream) Detached() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.detached
}

// Done is closed when the stream ended: cleanly (Err is nil) or not.
func (s *Stream) Done() <-chan struct{} { return s.done }

// Err is why the stream ended; nil while it runs and after a clean end.
func (s *Stream) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Stats counts what the stream did.
func (s *Stream) Stats() StreamStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.st
	st.Kept = s.kept.Len()
	return st
}

// Hold is how long the device holds the stream after a drop: the answer's hold on the person's side.
func (s *Stream) Hold() time.Duration { return s.hold }

// traffic is TrafficOf the stream.
func (s *Stream) traffic() Traffic {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := Traffic{Path: PathRelay}
	if s.att != nil {
		if _, ok := s.att.rw.(*directConn); ok {
			t.Path = PathDirect
		}
	}
	for _, d := range s.direct {
		t.Sent += d.sent.Load()
		t.Received += d.received.Load()
	}
	return t
}

// --- attachments ---

// attachLocked carries the stream over rw from now on; peerRecv is what the peer received (FIN counted). Kept bytes
// the peer received but hasn't read aren't sent again. On an error the stream is unchanged (and rw not closed).
func (s *Stream) attachLocked(rw io.ReadWriteCloser, peerRecv uint64) error {
	if s.ended {
		return errEnded
	}
	if err := s.checkRecvLocked(peerRecv); err != nil {
		return err
	}
	if s.att != nil { // the caller displaces first; never two writers
		s.detachLocked(s.att, false)
	}
	end := s.base + uint64(s.kept.Len()) // #nosec G115
	s.next = min(peerRecv, end)
	s.finSent = peerRecv == end+1
	s.stopHoldLocked()
	a := &attachment{rw: rw}
	s.att = a
	if d, ok := rw.(*directConn); ok {
		s.direct = append(s.direct, d)
	}
	s.detached = make(chan struct{})
	s.ackDue = true // the last ACK may have been lost with the cut; it also carries the limit
	s.st.Attachments++
	s.cond.Broadcast()
	go s.writer(a)
	go s.reader(a)
	return nil
}

// checkRecvLocked says whether peerRecv is within what is kept: [base, end], or end+1 once the FIN went out.
func (s *Stream) checkRecvLocked(peerRecv uint64) error {
	end := s.base + uint64(s.kept.Len()) // #nosec G115
	if peerRecv < s.base || peerRecv > end+1 || (peerRecv == end+1 && !s.finEver) {
		return fmt.Errorf("%w: the peer received %d; kept %d to %d", ErrProtocol, peerRecv, s.base, end)
	}
	return nil
}

// detachLocked ends attachment a if it is the current one. holdNow starts the hold timer (a drop); a displacement by
// a newer attachment doesn't.
func (s *Stream) detachLocked(a *attachment, holdNow bool) {
	if s.att != a || a == nil {
		return
	}
	s.att = nil
	a.close()
	close(s.detached)
	s.dropped = time.Now()
	s.cond.Broadcast()
	if holdNow {
		s.startHoldLocked()
	}
}

func (s *Stream) startHoldLocked() {
	if !s.holdsOn || s.ended || s.att != nil || s.holdTimer != nil {
		return
	}
	s.holdTimer = time.AfterFunc(s.hold, func() {
		s.mu.Lock()
		expired := s.att == nil && !s.ended
		if expired {
			s.failLocked(ErrExpired, false)
		}
		s.mu.Unlock()
		if expired {
			s.runOnEnd()
		}
	})
}

func (s *Stream) stopHoldLocked() {
	if s.holdTimer != nil {
		s.holdTimer.Stop()
		s.holdTimer = nil
	}
}

// failLocked ends the stream with err. abort tells an attached peer (ABORT) before the attachment is closed. The
// caller calls runOnEnd after unlocking.
func (s *Stream) failLocked(err error, abort bool) {
	if s.ended {
		return
	}
	s.ended = true
	s.err = err
	if a := s.att; a != nil {
		s.att = nil
		close(s.detached)
		if abort {
			a.draining.Store(true)
			a.drainEnd = time.AfterFunc(abortWait, a.close)
			go func() {
				if _, err := a.rw.Write([]byte{frameAbort}); err != nil {
					a.close()
				}
			}()
		} else {
			a.close()
		}
	}
	s.kept.Reset()
	s.rbuf.Reset()
	s.endLocked()
}

// cleanLocked: both directions are done here: our FIN acknowledged, the peer's FIN read by the application.
func (s *Stream) cleanLocked() bool { return s.finAcked && s.peerFin && s.readEOF }

// checkDoneLocked ends the stream cleanly once it is clean; on the person's side also the device must have ended
// it, so that the person's last ACK can't be lost without a new attachment. The device's writer sends its last ACK
// and END, then closes the attachment.
func (s *Stream) checkDoneLocked() {
	if !s.ended && s.cleanLocked() && (!s.person || s.peerEnded) {
		s.ended = true
		s.endLocked()
	}
}

func (s *Stream) endLocked() {
	s.stopHoldLocked()
	if s.ackTimer != nil {
		s.ackTimer.Stop()
		s.ackTimer = nil
	}
	if !s.released {
		s.released = true
		s.budget.release(s.sendHeld + s.recvHeld)
		s.sendHeld, s.recvHeld = 0, 0
	}
	close(s.done)
	s.cond.Broadcast()
	if s.onEnd != nil {
		go s.runOnEnd() // every end runs onEnd, whichever path it took; callers may run it sooner
	}
}

// runOnEnd calls onEnd once, after the stream ended; a second caller waits until it returned, so that whoever
// runs it knows that it has run (the device's END goes out after its end marker).
func (s *Stream) runOnEnd() {
	s.mu.Lock()
	ended := s.ended
	s.mu.Unlock()
	if ended && s.onEnd != nil {
		s.endOnce.Do(func() { s.onEnd(s) })
	}
}

// --- flow control ---

func (s *Stream) noteConsumedLocked() {
	if s.consumed-s.ackedOff >= ackEvery {
		s.ackDue, s.bulk = true, true
		s.cond.Broadcast()
		return
	}
	if s.ackTimer == nil && !s.ended {
		s.ackTimer = time.AfterFunc(ackDelay, func() {
			s.mu.Lock()
			s.ackTimer = nil
			if !s.ended && s.consumed > s.ackedOff {
				s.ackDue = true
				s.cond.Broadcast()
			}
			s.mu.Unlock()
		})
	}
}

// outstandingLocked is the credit given and not used up, plus what arrived and wasn't read.
func (s *Stream) outstandingLocked() uint64 {
	if s.limit > s.consumed {
		return s.limit - s.consumed
	}
	return 0
}

// grantLocked moves the limit for the next ACK: up to curWin ahead of what was read, as far as the budget allows.
// While the application keeps reading, the credit grows by what it read (it doubles per window read) up to maxAhead.
// What the stream holds beyond its use goes back to the budget.
func (s *Stream) grantLocked() {
	if s.bulk {
		s.curWin = min(s.curWin+(s.consumed-s.ackedOff), s.maxAhead)
		s.bulk = false
	}
	if !s.peerFin {
		if want := s.consumed + s.curWin; want > s.limit {
			if need := int64(want-s.consumed) - s.recvHeld; need > 0 { // #nosec G115 -- <= maxAhead
				s.recvHeld += s.budget.takeUpTo(need)
			}
			s.limit = max(s.limit, min(want, s.consumed+uint64(s.recvHeld))) // #nosec G115
		}
	}
	if extra := s.recvHeld - int64(max(MinWindow, s.outstandingLocked())); extra > 0 { // #nosec G115
		s.recvHeld -= extra
		s.budget.release(extra)
	}
}

// ackLocked takes an ACK from the peer: off is what its application read (FIN counted), limit its credit.
func (s *Stream) ackLocked(off, limit uint64) error {
	end := s.base + uint64(s.kept.Len()) // #nosec G115
	switch {
	case off < s.base || off > end+1 || (off == end+1 && !s.finEver):
		return fmt.Errorf("%w: ACK of %d; kept %d to %d", ErrProtocol, off, s.base, end)
	case limit < s.peerLimit:
		return fmt.Errorf("%w: the limit went down from %d to %d", ErrProtocol, s.peerLimit, limit)
	}
	s.peerLimit = limit
	if off == end+1 {
		s.finAcked = true
		off = end
	}
	s.kept.Trim(int(off - s.base)) // #nosec G115 -- <= kept
	s.base = off
	s.next = max(s.next, off)
	if extra := s.sendHeld - int64(max(MinWindow, s.kept.Len())); extra > 0 {
		s.sendHeld -= extra
		s.budget.release(extra)
	}
	s.cond.Broadcast()
	s.checkDoneLocked()
	return nil
}

// --- the attachment's goroutines ---

// outPool holds the writers' buffers, so that an idle attachment holds none.
var outPool = sync.Pool{New: func() any { b := make([]byte, 0, writeBatch+maxPayload+ackLen+finLen); return &b }}

func (s *Stream) writer(a *attachment) {
	for {
		s.mu.Lock()
		for {
			if s.att != a {
				s.mu.Unlock()
				return
			}
			end := s.base + uint64(s.kept.Len()) // #nosec G115
			if s.ackDue || s.next < end || (s.wclosed && !s.finSent && s.next == end && !s.ended) {
				break
			}
			if s.ended { // a clean end: the last ACK went out; END tells the person (from the device)
				s.att = nil
				close(s.detached)
				s.dropped = time.Now()
				s.cond.Broadcast()
				s.mu.Unlock()
				s.runOnEnd() // the end marker first: END may wait on a dead transport
				if !s.person {
					t := time.AfterFunc(abortWait, a.close)
					_, _ = a.rw.Write([]byte{frameEnd})
					t.Stop()
				}
				a.close()
				return
			}
			s.cond.Wait()
		}
		op := outPool.Get().(*[]byte)
		out := (*op)[:0]
		if s.ackDue {
			s.grantLocked()
			out = appendAck(out, s.consumed, s.limit)
			s.ackedOff, s.ackDue = s.consumed, false
		}
		end := s.base + uint64(s.kept.Len()) // #nosec G115
		for s.next < end && len(out) < writeBatch {
			b := s.kept.Peek(int(s.next-s.base), maxPayload) // #nosec G115
			out = appendData(out, b)
			n := uint64(len(b))
			if s.next < s.high {
				s.st.Resent += min(n, s.high-s.next)
			}
			s.next += n
			s.high = max(s.high, s.next)
			s.st.Sent += n
		}
		if s.wclosed && !s.finSent && s.next == end {
			out = appendFin(out, end)
			s.finSent, s.finEver = true, true
		}
		s.mu.Unlock()
		_, err := a.rw.Write(out)
		*op = out[:0]
		outPool.Put(op)
		if err != nil {
			s.mu.Lock()
			s.detachLocked(a, true)
			s.mu.Unlock()
			s.runOnEnd() // a no-op unless the stream ended (a clean end whose last write failed)
			return
		}
	}
}

// reader never stops reading the attachment, so a drop is seen even while the application reads nothing; the credit
// bounds what waits.
func (s *Stream) reader(a *attachment) {
	fr := newFrameReader(a.rw)
	for {
		f, err := fr.next()
		s.mu.Lock()
		if s.att != a { // a replaced attachment checks nothing and changes nothing
			s.mu.Unlock()
			f.release()
			if !a.draining.Load() {
				return
			}
			if err != nil {
				a.close()
				a.drainEnd.Stop()
				return
			}
			continue
		}
		if err == nil && s.ended {
			err = errEnded // a clean end: nothing more may come
		}
		if err == nil {
			err = s.takeLocked(f)
		}
		f.release()
		if err != nil {
			switch {
			case errors.Is(err, ErrProtocol):
				s.failLocked(err, true)
			case errors.Is(err, ErrAborted):
				s.failLocked(err, false)
			default:
				s.detachLocked(a, true)
			}
			s.mu.Unlock()
			s.runOnEnd()
			return
		}
		s.mu.Unlock()
	}
}

// takeLocked applies one frame of the current attachment.
func (s *Stream) takeLocked(f frame) error {
	switch f.typ {
	case frameData:
		n := uint64(len(f.payload))
		if s.peerFin {
			return fmt.Errorf("%w: DATA after FIN", ErrProtocol)
		}
		if s.recv+n > s.limit {
			return fmt.Errorf("%w: DATA to %d beyond the limit %d", ErrProtocol, s.recv+n, s.limit)
		}
		s.rbuf.Append(f.payload)
		s.recv += n
		s.st.Received += n
		s.cond.Broadcast()
	case frameAck:
		return s.ackLocked(f.off, f.limit)
	case frameFin:
		if s.peerFin || f.off != s.recv {
			return fmt.Errorf("%w: FIN at %d, expected at %d", ErrProtocol, f.off, s.recv)
		}
		s.peerFin = true
		s.recv++
		s.cond.Broadcast()
	case frameAbort:
		return ErrAborted
	case frameEnd:
		if !s.person || !s.cleanLocked() {
			return fmt.Errorf("%w: END before the stream is done", ErrProtocol)
		}
		s.peerEnded = true
		s.checkDoneLocked()
	}
	return nil
}
