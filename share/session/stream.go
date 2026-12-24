// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"errors"
	"io"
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

var errNotBuilt = errors.New("session: resuming isn't built yet")

// Stream is one end of a resumable connection. It implements Conn: Read, Write, CloseWrite, and Close, which ends
// the stream gracefully when the application has ended both directions and sends ABORT otherwise. Read and Write
// block while the stream is detached.
type Stream struct {
	_ struct{}
}

// StreamStats counts what a Stream did.
type StreamStats struct {
	Attachments  int
	Sent, Resent uint64 // bytes of DATA written to attachments; of them, written more than once
	Received     uint64 // bytes of DATA taken from attachments
	Kept         int    // bytes kept unacknowledged now
	MaxKept      int    // the most bytes kept unacknowledged at once
}

// Read implements io.Reader; io.EOF after the peer's FIN.
func (s *Stream) Read(p []byte) (int, error) { return 0, errNotBuilt }

// Write implements io.Writer: p is kept until the peer's application has read it.
func (s *Stream) Write(p []byte) (int, error) { return 0, errNotBuilt }

// CloseWrite sends FIN after the last byte.
func (s *Stream) CloseWrite() error { return errNotBuilt }

// Close ends the stream: gracefully if the application ended both directions (CloseWrite was called and Read
// returned io.EOF), else at once with ABORT.
func (s *Stream) Close() error { return errNotBuilt }

// Detached is closed when the current attachment ends (a new channel is returned after an attachment), and when
// the stream isn't attached.
func (s *Stream) Detached() <-chan struct{} { return nil }

// Done is closed when the stream ended: cleanly (Err is nil) or not.
func (s *Stream) Done() <-chan struct{} { return nil }

// Err is why the stream ended; nil while it runs and after a clean end.
func (s *Stream) Err() error { return errNotBuilt }

// Stats counts what the stream did.
func (s *Stream) Stats() StreamStats { return StreamStats{} }

// Hold is how long the device holds the stream after a drop: the answer's hold on the person's side.
func (s *Stream) Hold() time.Duration { return 0 }

// Reattach is the person's side of a new attachment over raw: TLS as Dial (o.Key, o.PeerKey, o.ALPN), the resume
// hello, the answer. A *Refused means the stream has ended (Done is closed; with CodeResumeClosed it may have ended
// cleanly); any other error leaves it detached for another try. raw is closed if Reattach fails.
func (s *Stream) Reattach(ctx context.Context, raw io.ReadWriteCloser, o DialOptions) error {
	_ = raw.Close()
	return errNotBuilt
}

// Budget bounds the memory of a set of streams: what receivers promised their senders and not yet used, and what
// senders keep to resend.
type Budget struct {
	_ struct{}
}

// NewBudget makes a budget of max bytes.
func NewBudget(max int64) *Budget { return &Budget{} }

// Used is the bytes taken now.
func (b *Budget) Used() int64 { return 0 }

// Max is the budget's size.
func (b *Budget) Max() int64 { return 0 }

// HolderOptions are the device's limits for resumable streams.
type HolderOptions struct {
	Hold      time.Duration                 // 0: DefaultHold
	Window    int                           // 0: DefaultWindow
	MaxMemory int64                         // 0: DefaultHolderMemory
	Max       int                           // streams; 0: DefaultMaxStreams
	Logf      func(format string, a ...any) // why a connection isn't resumable, at most once a minute; nil: silent
}

// Holder keeps a device's resumable streams, attached and detached, and the ends of streams that ended cleanly
// (for the hold time).
type Holder struct {
	_ struct{}
}

// NewHolder makes a Holder.
func NewHolder(o HolderOptions) *Holder { return &Holder{} }

// Held is the detached streams now, at most MaxDrops, for HeldRequest.
func (h *Holder) Held() []HeldStream { return nil }

// Drop ends the stream connectionID at once (its application side sees an error, so the target is closed); false
// if it isn't held.
func (h *Holder) Drop(connectionID, code string) bool { return false }

// Find says whom and what the stream resumeOf is for, so that an attachment channel can be checked before it is
// accepted.
func (h *Holder) Find(resumeOf string) (personKey, target string, ok bool) { return "", "", false }

// Used is the streams held and the memory taken now.
func (h *Holder) Used() (streams int, memory int64) { return 0, 0 }

// Close ends every stream; for the end of the process.
func (h *Holder) Close() {}

// AcceptAttach is the device's side of an attachment channel: TLS and o.Check(fp, hello) as Accept, then the
// hello's id, epoch and offset against the stream held as resumeOf in o.Holder. Nothing of the stream is touched
// before all of them pass. It returns nil when the stream has taken the attachment, a *Refused when it was refused
// (answered to the person), or another error. raw is closed unless the stream took it.
func AcceptAttach(ctx context.Context, raw io.ReadWriteCloser, o AcceptOptions, resumeOf string) error {
	_ = raw.Close()
	return errNotBuilt
}
