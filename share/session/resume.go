// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
	"time"
)

// attachTimeout bounds the setup of an attachment (TLS, hello, answer) on both sides.
var attachTimeout = 30 * time.Second

// maxIDLen bounds a stream id taken from a peer.
const maxIDLen = 64

// HolderOptions are the device's limits for resumable streams.
type HolderOptions struct {
	Hold      time.Duration                 // 0: DefaultHold
	Window    int                           // 0: DefaultWindow
	MaxMemory int64                         // 0: DefaultHolderMemory
	Max       int                           // streams; 0: DefaultMaxStreams
	Logf      func(format string, a ...any) // why a connection isn't resumable, at most once a minute; nil: silent
}

// Holder keeps a device's resumable streams, attached and detached, and for the hold time a marker of each stream
// that ended cleanly (so that a person whose last ACK was lost learns it ended).
type Holder struct {
	o      HolderOptions
	budget *Budget

	mu      sync.Mutex
	streams map[string]*heldStream // by connection id
	ends    map[string]endMarker   // by connection id
	endFIFO []string
	lastLog time.Time
	closed  bool
}

type heldStream struct {
	s                         *Stream
	person, personKey, target string
}

type endMarker struct {
	id, personKey, target string
	until                 time.Time
}

// NewHolder makes a Holder.
func NewHolder(o HolderOptions) *Holder {
	if o.Hold <= 0 {
		o.Hold = DefaultHold
	}
	o.Window = normWindow(o.Window)
	if o.MaxMemory <= 0 {
		o.MaxMemory = DefaultHolderMemory
	}
	if o.Max <= 0 {
		o.Max = DefaultMaxStreams
	}
	return &Holder{o: o, budget: NewBudget(o.MaxMemory), streams: map[string]*heldStream{}, ends: map[string]endMarker{}}
}

// logLocked says why a connection isn't resumable, at most once a minute.
func (h *Holder) logLocked(format string, a ...any) {
	if h.o.Logf == nil || time.Since(h.lastLog) < time.Minute {
		return
	}
	h.lastLog = time.Now()
	h.o.Logf(format, a...)
}

// open makes a new connection resumable if the limits allow: the stream (not attached yet) and the answer's part.
func (h *Holder) open(connectionID, person, personKey, target string, peerWindow int) (*Stream, *ResumeAnswer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.purgeLocked()
	_, dup := h.streams[connectionID]
	_, ended := h.ends[connectionID]
	switch {
	case h.closed || connectionID == "" || dup || ended:
		return nil, nil
	case len(h.streams) >= h.o.Max:
		h.logLocked("connections from people aren't resumable now: %d streams held (resume_max)", len(h.streams))
		return nil, nil
	}
	recvInit, ok := reserve(h.budget, h.o.Window)
	if !ok {
		h.logLocked("connections from people aren't resumable now: resume_memory (%d bytes) is used up", h.budget.Max())
		return nil, nil
	}
	id := newStreamID()
	s := newStream(streamConfig{budget: h.budget, maxAhead: h.o.Window, hold: h.o.Hold, holdsOn: true, id: id,
		target: target, recvInit: recvInit, peerLimit: firstLimit(peerWindow)})
	s.epoch = 1
	s.onEnd = func(s *Stream) { h.forget(connectionID, s) }
	h.streams[connectionID] = &heldStream{s: s, person: person, personKey: personKey, target: target}
	return s, &ResumeAnswer{ID: id, Hold: int(h.o.Hold / time.Second), Window: int(recvInit)}
}

// firstLimit is the credit of a hello's or an answer's window.
func firstLimit(w int) uint64 {
	if w <= 0 {
		return InitialWindow
	}
	return uint64(w)
}

func newStreamID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	return base64.RawURLEncoding.EncodeToString(b)
}

// forget takes an ended stream out; one that ended cleanly leaves its end marker for the hold time.
func (h *Holder) forget(connectionID string, s *Stream) {
	h.mu.Lock()
	defer h.mu.Unlock()
	hs, ok := h.streams[connectionID]
	if !ok || hs.s != s {
		return
	}
	delete(h.streams, connectionID)
	if s.Err() != nil || h.closed {
		return
	}
	h.purgeLocked()
	for len(h.endFIFO) >= 4*h.o.Max { // bounded: a lost marker makes a late person's end an error, nothing worse
		delete(h.ends, h.endFIFO[0])
		h.endFIFO = h.endFIFO[1:]
	}
	h.ends[connectionID] = endMarker{id: s.id, personKey: hs.personKey, target: hs.target, until: time.Now().Add(h.o.Hold)}
	h.endFIFO = append(h.endFIFO, connectionID)
}

func (h *Holder) purgeLocked() { h.purgeAtLocked(time.Now()) }

func (h *Holder) purgeAtLocked(now time.Time) {
	for len(h.endFIFO) > 0 {
		m, ok := h.ends[h.endFIFO[0]]
		if ok && now.Before(m.until) {
			return
		}
		delete(h.ends, h.endFIFO[0])
		h.endFIFO = h.endFIFO[1:]
	}
}

// lookup finds the stream resumeOf for an attachment whose key, target and id were proven or given; the code says
// why there is none. It changes nothing.
func (h *Holder) lookup(resumeOf, personKey, target, id string) (*Stream, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if hs, ok := h.streams[resumeOf]; ok {
		if matches(hs.s.id, hs.personKey, hs.target, id, personKey, target) {
			return hs.s, ""
		}
		return nil, CodeResumeUnknown
	}
	h.purgeLocked()
	if m, ok := h.ends[resumeOf]; ok && matches(m.id, m.personKey, m.target, id, personKey, target) {
		return nil, CodeResumeClosed
	}
	return nil, CodeResumeUnknown
}

// matches compares the secret in constant time, and key and target.
func matches(id, personKey, target, gotID, gotKey, gotTarget string) bool {
	idOK := subtle.ConstantTimeCompare([]byte(id), []byte(gotID)) == 1
	return idOK && personKey == gotKey && target == gotTarget
}

// Held is the detached streams now, the longest detached first, at most MaxDrops, for HeldRequest.
func (h *Holder) Held() []HeldStream {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []HeldStream
	for id, hs := range h.streams {
		hs.s.mu.Lock()
		if hs.s.att == nil && !hs.s.ended && hs.s.st.Attachments > 0 && !hs.s.dropped.IsZero() { // not before the first
			out = append(out, HeldStream{ConnectionID: id, Person: hs.person, PersonKey: hs.personKey, Target: hs.target,
				Since: hs.s.dropped.UTC()})
		}
		hs.s.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Since.Before(out[j].Since) })
	if len(out) > MaxDrops {
		out = out[:MaxDrops]
	}
	return out
}

// errDropped is a stream that the server dropped.
type errDropped struct{ code string }

func (e errDropped) Error() string { return "session: dropped by the server: " + e.code }

// Drop ends the stream connectionID at once (its application side sees an error, so the target is closed); false
// if it isn't held.
func (h *Holder) Drop(connectionID, code string) bool {
	h.mu.Lock()
	hs, ok := h.streams[connectionID]
	h.mu.Unlock()
	if !ok {
		return false
	}
	hs.s.mu.Lock()
	hs.s.failLocked(errDropped{code}, true)
	hs.s.mu.Unlock()
	hs.s.runOnEnd()
	return true
}

// Find says whom and what the stream resumeOf is for, so that an attachment channel can be checked before it is
// accepted. It finds held streams and, for the hold time, streams that ended cleanly (Ended), so that their person
// can hear resume_closed from AcceptAttach.
func (h *Holder) Find(resumeOf string) (personKey, target string, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if hs, ok := h.streams[resumeOf]; ok {
		return hs.personKey, hs.target, true
	}
	h.purgeLocked()
	if m, ok := h.ends[resumeOf]; ok {
		return m.personKey, m.target, true
	}
	return "", "", false
}

// Ended says whether resumeOf is only an end marker: the stream ended cleanly and its target's connection is gone,
// so there is nothing to check against the device's settings; AcceptAttach answers resume_closed to its own person
// and resume_unknown to anyone else.
func (h *Holder) Ended(resumeOf string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.streams[resumeOf]; ok {
		return false
	}
	h.purgeLocked()
	_, ok := h.ends[resumeOf]
	return ok
}

// Used is the streams held and the memory taken now.
func (h *Holder) Used() (streams int, memory int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.streams), h.budget.Used()
}

// Close ends every stream; for the end of the process.
func (h *Holder) Close() {
	h.mu.Lock()
	h.closed = true
	var all []*Stream
	for _, hs := range h.streams {
		all = append(all, hs.s)
	}
	h.mu.Unlock()
	for _, s := range all {
		s.mu.Lock()
		s.failLocked(errEnded, false)
		s.mu.Unlock()
		s.runOnEnd()
	}
}

// AcceptAttach is the device's side of an attachment channel: TLS and o.Check(fp, hello) as Accept, then the
// hello's id, epoch and offset against the stream held as resumeOf in o.Holder. Nothing of the stream is touched
// before all of them pass. It returns nil when the stream has taken the attachment, a *Refused when it was refused
// (answered to the person), or another error. raw is closed unless the stream took it. The setup is bounded by ctx
// and 30 s.
func AcceptAttach(ctx context.Context, raw io.ReadWriteCloser, o AcceptOptions, resumeOf string) error {
	if o.Key.isZero() || o.ALPN == "" || o.Check == nil || o.Holder == nil {
		_ = raw.Close()
		return errors.New("session: AcceptAttach needs a key, an ALPN protocol, Check and a Holder")
	}
	ctx, cancel := context.WithTimeout(ctx, attachTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	tc, err := serverHandshake(ctx, raw, o)
	if err != nil {
		return setupFailed(ctx, raw, err)
	}
	refuse := func(r *Refused) error {
		_ = writeMessage(tc, Answer{Code: r.Code, Message: r.Message})
		return setupFailed(ctx, raw, r)
	}
	fp := FingerprintOf(tc.ConnectionState().PeerCertificates[0])
	var h Hello
	if err := readMessage(tc, &h); err != nil {
		var bad errBadMessage
		if errors.As(err, &bad) {
			return refuse(&Refused{Code: CodeBadHello, Message: "the hello can't be read"})
		}
		return setupFailed(ctx, raw, err)
	}
	if r := o.Check(fp, h); r != nil {
		return refuse(r)
	}
	rh := h.Resume
	if rh == nil || rh.Offer || rh.ID == "" || len(rh.ID) > maxIDLen || rh.Epoch == 0 {
		return refuse(&Refused{Code: CodeBadHello, Message: "not an attachment"})
	}
	s, code := o.Holder.lookup(resumeOf, fp, h.Target, rh.ID)
	if s == nil {
		return refuse(&Refused{Code: code})
	}

	// Key, target and id passed. Now the epoch and the offset, then the current attachment.
	s.attachMu.Lock()
	defer s.attachMu.Unlock()
	s.mu.Lock()
	switch {
	case s.ended && s.err == nil:
		s.mu.Unlock()
		return refuse(&Refused{Code: CodeResumeClosed})
	case s.ended:
		s.mu.Unlock()
		return refuse(&Refused{Code: CodeResumeUnknown})
	case rh.Epoch <= s.epoch:
		s.mu.Unlock()
		return refuse(&Refused{Code: CodeResumeStale})
	}
	if err := s.checkRecvLocked(rh.Received); err != nil {
		s.failLocked(err, true)
		s.mu.Unlock()
		s.runOnEnd()
		return refuse(&Refused{Code: CodeResumeBad})
	}
	s.epoch = rh.Epoch
	s.detachLocked(s.att, false) // the newest attachment wins
	recv := s.recv
	s.mu.Unlock()

	holdAgain := func() {
		s.mu.Lock()
		s.startHoldLocked()
		s.mu.Unlock()
	}
	da, direct := o.answerDirect(fp, h.Direct)
	if err := writeMessage(tc, Answer{OK: true, Resume: &ResumeAnswer{Received: recv}, Direct: da}); err != nil {
		direct.done()
		holdAgain()
		return setupFailed(ctx, raw, err)
	}
	conn, err := direct.acceptPath(ctx, &tlsConn{Conn: tc, raw: raw})
	if err != nil {
		holdAgain()
		return setupFailed(ctx, raw, err)
	}
	if !stop() {
		_ = conn.Close()
		holdAgain()
		return setupFailed(ctx, raw, ctx.Err())
	}
	s.mu.Lock()
	err = s.attachLocked(conn, rh.Received)
	if err != nil {
		s.startHoldLocked()
	}
	s.mu.Unlock()
	if err != nil {
		_ = conn.Close()
		return err
	}
	return nil
}

// serverHandshake is the device's TLS of Accept and AcceptAttach.
func serverHandshake(ctx context.Context, raw io.ReadWriteCloser, o AcceptOptions) (*tls.Conn, error) {
	conf := baseConfig(o.Key, o.ALPN)
	conf.ClientAuth = tls.RequireAnyClientCert
	conf.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New("no certificate")
		}
		if cs.NegotiatedProtocol != o.ALPN {
			return fmt.Errorf("the peer speaks %q, not %q", cs.NegotiatedProtocol, o.ALPN)
		}
		return nil
	}
	tc := tls.Server(netConn(raw), conf)
	if err := tc.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	return tc, nil
}

// clientHandshake is the person's TLS of Dial and Reattach.
func clientHandshake(ctx context.Context, raw io.ReadWriteCloser, o DialOptions, peer string) (*tls.Conn, error) {
	conf := baseConfig(o.Key, o.ALPN)
	conf.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 || FingerprintOf(cs.PeerCertificates[0]) != peer {
			return &Refused{Code: CodeWrongKey, Message: "the device's key isn't the one Procy named"}
		}
		if cs.NegotiatedProtocol != o.ALPN {
			return fmt.Errorf("the device speaks %q, not %q", cs.NegotiatedProtocol, o.ALPN)
		}
		return nil
	}
	tc := tls.Client(netConn(raw), conf)
	if err := tc.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	return tc, nil
}

// Reattach is the person's side of a new attachment over raw: TLS as Dial (o.Key, o.PeerKey, o.ALPN), the resume
// hello, the answer. raw is closed if Reattach fails. The setup is bounded by ctx and 30 s.
//
// A *Refused is the device's answer (from inside TLS with the pinned key) and means the stream has ended: Done is
// closed, and with CodeResumeClosed it ended cleanly if both directions were done. A *WrongKeyError means the peer
// didn't show the pinned key; that proves nothing about the device, so the stream is left as it was and nothing was
// sent. Any other error leaves the stream detached for another try. If the stream ends (Abort, Close) while Reattach
// waits for the answer, Reattach returns the stream's error and sends ABORT on the new attachment.
//
// A current attachment keeps carrying the stream until TLS with the device is up; it is ended just before the
// hello, because the hello says how much was received and DATA has no offset: nothing may arrive on the old
// attachment after that.
func (s *Stream) Reattach(ctx context.Context, raw io.ReadWriteCloser, o DialOptions) error {
	peer, err := ParseFingerprint(o.PeerKey)
	if err != nil {
		_ = raw.Close()
		return fmt.Errorf("the device key: %w", err)
	}
	if o.Key.isZero() || o.ALPN == "" {
		_ = raw.Close()
		return errors.New("session: Reattach needs a key and an ALPN protocol")
	}
	s.attachMu.Lock()
	defer s.attachMu.Unlock()
	if err := s.endedErr(); err != nil {
		_ = raw.Close()
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, attachTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	tc, err := clientHandshake(ctx, raw, o, peer)
	if err != nil {
		_ = raw.Close()
		var r *Refused
		if errors.As(err, &r) && r.Code == CodeWrongKey {
			return &WrongKeyError{} // whoever relays the channel can show any key: try again elsewhere
		}
		return fmt.Errorf("session: attaching: %v", err) // the path broke: try again
	}

	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		_ = raw.Close()
		return s.endedErr()
	}
	s.detachLocked(s.att, true)
	s.epoch++
	epoch, recv := s.epoch, s.recv
	s.mu.Unlock()

	hd := o.helloDirect()
	if err := writeMessage(tc, Hello{Target: s.target, Resume: &ResumeHello{ID: s.id, Epoch: epoch, Received: recv}, Direct: hd}); err != nil {
		return setupFailed(ctx, raw, err)
	}
	var a Answer
	if err := readMessage(tc, &a); err != nil {
		return setupFailed(ctx, raw, fmt.Errorf("the device's answer: %w", err))
	}
	if !a.OK || a.Resume == nil {
		_ = raw.Close()
		r := &Refused{Code: a.Code, Message: a.Message}
		switch {
		case a.OK:
			r = &Refused{Code: CodeResumeBad, Message: "the device's answer has no resume"}
		case r.Code == "":
			r.Code = "refused"
		}
		s.endRefused(r)
		return r
	}
	conn, err := o.dialPath(ctx, tc, raw, hd, a.Direct)
	if err != nil {
		return setupFailed(ctx, raw, err)
	}
	if !stop() {
		_ = conn.Close()
		return setupFailed(ctx, raw, ctx.Err())
	}
	s.mu.Lock()
	if s.ended { // ended while the device answered: it has taken this attachment, so tell it there
		s.mu.Unlock()
		abortOn(conn)
		return s.endedErr()
	}
	err = s.attachLocked(conn, a.Resume.Received)
	if err != nil {
		s.failLocked(err, false)
	}
	s.mu.Unlock()
	if err != nil {
		abortOn(conn)
		s.runOnEnd()
		return &Refused{Code: CodeResumeBad, Message: err.Error()}
	}
	return nil
}

// endedErr is the stream's error once it ended, else nil.
func (s *Stream) endedErr() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case !s.ended:
		return nil
	case s.err != nil:
		return s.err
	}
	return errEnded
}

// abortOn sends ABORT on an attachment that the stream didn't take, then reads until the peer closes (at most
// abortWait), so that closing doesn't reset the transport and lose the ABORT.
func abortOn(c Conn) {
	go func() {
		t := time.AfterFunc(abortWait, func() { _ = c.Close() })
		defer t.Stop()
		if _, err := c.Write([]byte{frameAbort}); err == nil {
			_, _ = io.Copy(io.Discard, c)
		}
		_ = c.Close()
	}()
}

// endRefused ends the stream after the device refused an attachment. resume_closed is a clean end when both
// directions were done here: the device ended the stream and only its last ACK was lost.
func (s *Stream) endRefused(r *Refused) {
	s.mu.Lock()
	if r.Code == CodeResumeClosed && s.wclosed && s.readEOF && s.finEver && s.peerFin {
		s.finAcked, s.peerEnded = true, true
		s.kept.Reset()
		s.checkDoneLocked()
	} else {
		s.failLocked(r, false)
	}
	s.mu.Unlock()
	s.runOnEnd()
}
