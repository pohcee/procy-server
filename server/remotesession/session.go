package remotesession

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/sessionfiles"
)

const (
	maxInput         = 1 << 20 // typed or pasted, and not yet taken by the device
	authorizeTimeout = 15 * time.Second
	authorizeRetries = 3 // failed checks in a row, not refusals
	keepaliveEvery   = 20 * time.Second
	keepaliveTimeout = 60 * time.Second
	tokenBytes       = 32
	sessionIDBytes   = 16
)

var errEnded = errors.New("the session has ended")

type tokenHash [sha256.Size]byte

// session is one shell or desktop on a device. It outlives its websockets. Of those, at most one is attached:
// it gets the output, in order, from pos on, and only its input counts.
//
// While a socket is attached, the device has to wait for the browser, so that output that hasn't
// arrived is never dropped. While none is attached the device never waits, and the oldest output
// goes.
type session struct {
	m       *Manager
	info    Info
	owner   Owner
	release func() // ends the connection to the device, and gives back the places in the limits

	client *ssh.Client
	shell  *ssh.Session
	stdin  io.Writer
	conn   *streamConn
	ctx    context.Context // ends the connection to the device
	files  *sessionfiles.Files

	// recorder records the output, nil if nothing does. recording is true while it does: an optional one that failed
	// is left alone, but still closed at the end.
	recorder       Recorder
	recordRequired bool
	recording      atomic.Bool

	desktop *desktop // instead of client, shell, conn and files
	drive   *drive   // instead of shell and files; without client for smb

	window int // how much may be under way to the browser, and how much may wait to be sent

	addingKey     atomic.Bool
	runningScript atomic.Bool
	crashed       atomic.Bool // something has panicked

	outMu   sync.Mutex    // stdout and stderr, one after the other
	space   chan struct{} // there may be room for output
	inReady chan struct{} // there is input for the device
	inSpace chan struct{} // there may be room for input
	resized chan struct{}
	changed chan struct{} // the time limits must be looked at again
	done    chan struct{} // the session has ended

	mu          sync.Mutex
	backend     Backend
	returning   int       // attempts to resume that are under way; the session isn't given up then
	triedAt     time.Time // the end of the last one
	generation  int       // counts attached sockets, to tell backends apart
	ring        *ring
	att         *socket
	pos         int64 // next byte for att
	acked       int64 // bytes that att has received
	pinged      int64 // position in the last ping that output caused
	in          []byte
	inBlocked   bool // the reader waits, so there are no acknowledgements to wait for
	inClosed    bool
	size        size
	token       tokenHash
	previous    *tokenHash // works until the browser confirms token
	filesToken  tokenHash  // of the attached socket, or the last one
	movedAt     time.Time  // when a transfer of a file last went on
	detachedAt  time.Time
	lastTraffic time.Time
	lastInput   time.Time
	ended       bool
	reason      string
	code        *int
}

func newSession(m *Manager, b Backend, info Info, at size) *session {
	now := time.Now()
	buffer := m.o.BufferBytes
	if info.Kind == KindRDP {
		buffer = desktopBufferBytes
	}
	return &session{
		m: m, info: info, owner: b.Owner(), backend: b, release: func() {},
		window:  max(1, buffer/4),
		ring:    newRing(buffer),
		space:   make(chan struct{}, 1),
		inReady: make(chan struct{}, 1),
		inSpace: make(chan struct{}, 1),
		resized: make(chan struct{}, 1),
		changed: make(chan struct{}, 1),
		done:    make(chan struct{}),
		size:    at, detachedAt: now, lastTraffic: now, lastInput: now,
	}
}

func randomText(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// Write takes output of the shell. It waits for the browser if there is one, so that a program can't
// print faster than it is shown.
func (s *session) Write(p []byte) (int, error) { return s.output(p, true, nil) }

// output is Write. traffic is false for what is sent also if nothing happens. from is the connection of a desktop that
// it comes from: after another has taken its place, nothing more is accepted.
func (s *session) output(p []byte, traffic bool, from *link) (int, error) {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	total := len(p)
	if from != nil && !s.current(from) {
		return 0, errEnded // another link took its place: nothing of it is recorded either
	}
	if s.recording.Load() {
		if err := s.recorder.Output(p); err != nil {
			s.recordingFailed(err)
			if s.recordRequired {
				return 0, errEnded // not shown: it isn't recorded
			}
		}
	} else if s.recordRequired {
		return 0, errEnded // the recording stopped: nothing more is shown
	}
	for len(p) > 0 {
		n, k, err := s.keep(p, traffic, from)
		if err != nil {
			return 0, err
		}
		if n > 0 {
			p = p[n:]
			if k != nil {
				signal(k.wake)
			}
			continue
		}
		select {
		case <-s.space:
		case <-s.done:
		}
	}
	return total, nil
}

// current is true if l is the desktop's link.
func (s *session) current(l *link) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.desktop.link == l
}

// keep puts as much of p into the ring as there is room for, and returns the socket to wake for it.
func (s *session) keep(p []byte, traffic bool, from *link) (n int, k *socket, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended || from != nil && s.desktop.link != from {
		return 0, nil, errEnded
	}
	room := len(p)
	if s.att != nil {
		// With next's limit on what is under way, this also keeps unacknowledged bytes in the ring.
		room = min(room, s.window-int(s.ring.end-s.pos))
	}
	if room <= 0 {
		return 0, s.att, nil
	}
	s.ring.write(p[:room])
	if traffic {
		s.lastTraffic = time.Now()
	}
	return room, s.att, nil
}

// next copies the next output for k to buf. ping is a position to send a ping with, or -1. exit is
// set when the session has ended and k has all it should get.
func (s *session) next(k *socket, buf []byte) (n int, ping int64, exit *exitFrame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.att != k {
		return 0, -1, nil
	}
	limit := s.ring.end
	switch {
	case s.ended && s.reason != ReasonExited && s.reason != ReasonDeviceOffline:
		limit = s.pos // what is left is not to be shown any more
	case !s.ended && !s.inBlocked:
		limit = min(limit, s.acked+int64(s.window))
	}
	if limit > s.pos {
		n = s.ring.read(buf[:min(int64(len(buf)), limit-s.pos)], s.pos)
		s.pos += int64(n)
		signal(s.space)
	}
	if n == 0 && s.ended {
		e := newExit(s.reason, s.code)
		return 0, -1, &e
	}
	if s.pos-s.pinged >= int64(max(1, s.window/4)) {
		s.pinged = s.pos
		return n, s.pos, nil
	}
	return n, -1, nil
}

func (s *session) position(k *socket) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.att != k {
		return 0
	}
	return s.pos
}

// acknowledge notes that k has received everything before off.
func (s *session) acknowledge(k *socket, off int64) {
	s.mu.Lock()
	ok := s.att == k && off > s.acked && off <= s.pos
	if ok {
		s.acked = off
	}
	s.mu.Unlock()
	if ok {
		signal(k.wake)
	}
}

// input queues what was typed. If the device doesn't take it, it waits, and so does the browser.
func (s *session) input(k *socket, p []byte) {
	human := true
	if s.desktop != nil {
		if p, human = s.desktopInput(k, p); len(p) == 0 {
			return
		}
	}
	for {
		s.mu.Lock()
		if s.ended || s.att != k || s.inClosed {
			s.mu.Unlock()
			signal(s.inSpace) // the socket that took over may wait for the same signal
			return
		}
		if len(s.in)+len(p) <= maxInput {
			s.in = append(s.in, p...)
			if human {
				s.lastInput = time.Now()
				s.lastTraffic = s.lastInput
			}
			s.inBlocked = false
			s.mu.Unlock()
			signal(s.inReady)
			return
		}
		// Acknowledgements can't be read while this waits. If output waited for them, a program
		// that prints what it reads would wait forever.
		s.inBlocked = true
		s.mu.Unlock()
		k.stalled.Store(true)
		// The page's pings can't be read either.
		k.sendPong()
		select {
		case <-s.inSpace:
		case <-s.done:
		case <-k.over:
		case <-time.After(stalledPongEvery):
		}
		k.lastPong.Store(time.Now().UnixNano())
		k.stalled.Store(false)
	}
}

func (s *session) sendInput() {
	for {
		select {
		case <-s.inReady:
		case <-s.done:
			return
		}
		s.mu.Lock()
		p := s.in
		s.in = nil
		s.mu.Unlock()
		signal(s.inSpace)
		if len(p) == 0 {
			continue
		}
		if _, err := s.stdin.Write(p); err != nil {
			s.mu.Lock()
			s.inClosed, s.in = true, nil
			s.mu.Unlock()
			signal(s.inSpace)
			return
		}
	}
}

func (s *session) resize(k *socket, to size) {
	s.mu.Lock()
	ok := s.att == k && !s.ended && to.valid()
	if ok {
		s.size = to.clamped()
	}
	s.mu.Unlock()
	if ok {
		signal(s.resized)
	}
}

func (s *session) sendSize(current size) {
	for {
		select {
		case <-s.resized:
		case <-s.done:
			return
		}
		s.mu.Lock()
		to := s.size
		s.mu.Unlock()
		if to != current {
			current = to
			_ = s.shell.WindowChange(to.rows, to.cols)
			if s.recording.Load() {
				if err := s.recorder.Resize(to.cols, to.rows); err != nil {
					s.recordingFailed(err)
				}
			}
			// at most one size per resizeGap: the sizes a page sends meanwhile make one
			select {
			case <-time.After(resizeGap):
			case <-s.done:
				return
			}
		}
	}
}

// resizeGap is the least time between two sizes that a session passes on.
const resizeGap = 50 * time.Millisecond

// opens is true if token may resume the session.
func (s *session) opens(token tokenHash) bool {
	ok := subtle.ConstantTimeCompare(token[:], s.token[:])
	if s.previous != nil {
		ok |= subtle.ConstantTimeCompare(token[:], s.previous[:])
	}
	return ok == 1
}

// returns is true if somebody may resume the session, and keeps it until returned is called.
func (s *session) returns(owner Owner, token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended || s.drive != nil || s.owner != owner || !s.opens(sha256.Sum256([]byte(token))) {
		return false
	}
	s.returning++
	return true
}

func (s *session) returned() {
	s.mu.Lock()
	s.returning--
	s.triedAt = time.Now()
	s.mu.Unlock()
	signal(s.changed)
}

// abandoned says when the session may be ended to make room for another one of owner. It returns false if it is in use.
// s.mu is held.
func (s *session) abandoned(owner Owner) (time.Time, bool) {
	switch {
	case s.ended || s.att != nil || s.returning > 0:
		return time.Time{}, false
	case s.desktop == nil: // the browser may still be saving a file
		return later(s.detachedAt, s.movedAt).Add(sessionWaits), true
	case s.owner != owner:
		return s.detachedAt.Add(desktopWaits), true
	case s.triedAt.After(s.detachedAt): // the tab is there, and is going to try again
		return s.triedAt.Add(desktopWaits), true
	}
	return s.detachedAt.Add(ownDesktopWaits), true
}

// canMakeRoom is abandoned, with the time since when there is no browser.
func (s *session) canMakeRoom(owner Owner) (at, gone time.Time, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok = s.abandoned(owner)
	return at, s.detachedAt, ok
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// start attaches the first socket.
func (s *session) start(k *socket, notice string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.ended && s.attach(k, readyFrame{Notice: notice})
}

// resume attaches another socket in place of the one before, if any.
func (s *session) resume(k *socket, b Backend, token string, received int64) bool {
	before, ok := s.replace(k, b, sha256.Sum256([]byte(token)), received)
	if ok && before != nil {
		before.finish(newExit(ReasonTakenOver, nil))
	}
	return ok
}

// replace attaches k if it has the right token, and returns the socket before it, if any.
func (s *session) replace(k *socket, b Backend, hash tokenHash, received int64) (before *socket, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended || !s.opens(hash) {
		return nil, false
	}
	before = s.att
	off, truncated := s.ring.resumeAt(received)
	if !s.attach(k, readyFrame{Resumed: true, Offset: off, End: s.ring.end, Truncated: truncated}) {
		return nil, false
	}
	s.backend = b
	s.previous = &hash
	return before, true
}

// attach makes k the socket of the session, with a new token. s.mu is held.
func (s *session) attach(k *socket, ready readyFrame) bool {
	token := randomText(tokenBytes)
	ready.Type = "ready"
	ready.SessionID = s.info.SessionID
	ready.ResumeToken = token
	if s.files != nil {
		ready.FilesToken = randomText(tokenBytes)
	}
	ready.Username = s.info.Username
	ready.CredentialID = s.info.CredentialID
	ready.CredentialLabel = s.info.CredentialLabel
	ready.KeyID, ready.KeyName = s.info.KeyID, s.info.KeyName
	if s.recording.Load() {
		ready.Recording = RecordOn
		if s.recordRequired {
			ready.Recording = RecordRequired
		}
		if s.desktop != nil && !strings.Contains(ready.Notice, DesktopRecordedNotice) {
			ready.Notice = strings.TrimSpace(DesktopRecordedNotice + " " + ready.Notice)
		}
	}
	ready.RecordedOnly = s.info.RecordedOnly
	ready.NoClipboard = s.desktop != nil && s.info.RecordedOnly
	if ready.Drive = s.driveFrame(); ready.Drive != nil {
		ready.ResumeToken = ""
	}
	if !k.begin(s, ready) {
		return false
	}
	s.token = sha256.Sum256([]byte(token))
	s.filesToken = sha256.Sum256([]byte(ready.FilesToken))
	s.att = k
	s.generation++
	s.pos, s.acked, s.pinged = ready.Offset, ready.Offset, ready.Offset
	s.inBlocked = false
	if to := k.getSize(); to != s.size {
		s.size = to
		signal(s.resized)
	}
	signal(s.space)
	signal(s.changed)
	return true
}

// confirmToken is called when the browser has stored the token it got with ready.
func (s *session) confirmToken(k *socket) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.att == k {
		s.previous = nil
	}
}

func (s *session) detach(k *socket) {
	was, lost := s.leave(k)
	switch {
	case was && s.drive != nil:
		s.end(ReasonConnectionLost, nil)
	case lost: // the browser has no token to come back with
		s.end(ReasonDisconnected, nil)
	case was:
		signal(s.space)
		signal(s.changed)
	}
}

// leave is true if k was attached, and lost if nobody can come back.
func (s *session) leave(k *socket) (was, lost bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.att != k {
		return false, false
	}
	s.att = nil
	s.inBlocked = false
	s.detachedAt = time.Now()
	s.dropDesktop()
	return true, s.generation == 1 && !k.gotReady()
}

func (s *session) disconnect(k *socket) {
	s.mu.Lock()
	ok := s.att == k
	s.mu.Unlock()
	if ok {
		s.end(ReasonDisconnected, nil)
	}
}

// end ends the session. Only the first call counts. It doesn't wait for anything.
func (s *session) end(reason string, code *int) {
	s.endIf(func() bool { return true }, reason, code)
}

// endIf is end if ok, which is asked while s.mu is held.
func (s *session) endIf(ok func() bool, reason string, code *int) {
	k, release, ended := s.markEnded(ok, reason, code)
	if !ended {
		return
	}
	// All of this must happen, also if a part panics.
	if k != nil {
		defer signal(k.wake)
	}
	defer close(s.done) // after release: whoever waits for the end counts on it
	defer release()
	s.m.forget(s)
}

func (s *session) markEnded(ok func() bool, reason string, code *int) (k *socket, release func(), done bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended || !ok() {
		return nil, nil, false
	}
	s.ended, s.reason, s.code = true, reason, code
	s.in, s.previous = nil, nil
	return s.att, s.release, true
}

// whenEnded adds to what is called at the end. It returns false, and does nothing, if the session has already ended.
func (s *session) whenEnded(release func()) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return false
	}
	before := s.release
	s.release = func() {
		defer release()
		before()
	}
	return true
}

// run starts the session's work. It must be called once, also if the session has already ended.
// finished is called after everything is over.
func (s *session) run(current size, finished func()) {
	var wg sync.WaitGroup
	work := func(do func()) {
		wg.Go(func() { s.contained(do) })
	}
	work(s.keepAuthorized)
	switch {
	case s.drive != nil:
		s.workOnDrive(work)
	case s.desktop != nil:
		work(s.sendInput)
		work(s.keepTime)
		work(s.runDesktop)
		if s.recorder != nil {
			work(s.watchRecording)
		}
	default:
		work(s.sendInput)
		work(s.keepTime)
		work(s.waitForShell)
		work(func() { s.sendSize(current) })
		work(s.keepAlive)
		if s.recorder != nil {
			work(s.watchRecording)
		}
	}
	go func() {
		<-s.done
		if s.drive != nil {
			wg.Wait() // files may still be saved
		}
		s.contained(func() {
			s.mu.Lock()
			b, reason := s.backend, s.reason
			s.mu.Unlock()
			b.Ended(s.snapshot(), reason)
		})
		wg.Wait()
		if s.recorder != nil {
			s.mu.Lock()
			reason := s.reason
			s.mu.Unlock()
			s.contained(func() { s.recorder.Close(reason) })
		}
		s.contained(finished)
	}()
}

func (s *session) waitForShell() {
	err := s.shell.Wait() // returns after all output was taken
	var exit *ssh.ExitError
	switch {
	case err == nil:
		s.end(ReasonExited, new(int))
	case errors.As(err, &exit):
		code := exit.ExitStatus()
		s.end(ReasonExited, &code)
	case s.conn.isClosed():
		s.end(ReasonDeviceOffline, nil)
	default: // some servers don't say how the shell ended
		s.end(ReasonExited, nil)
	}
}

// keepTime ends a session that nobody uses.
func (s *session) keepTime() {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
		case <-s.changed:
		case <-s.done:
			return
		}
		s.mu.Lock()
		left := min(time.Until(s.lastTraffic.Add(s.m.o.IdleAfter)), time.Until(s.lastInput.Add(s.m.o.NoInputAfter)))
		reason := ReasonIdle
		if s.att == nil && s.returning == 0 {
			if resume := time.Until(s.detachedAt.Add(s.m.o.ResumeFor)); resume < left {
				left, reason = resume, ReasonDisconnected
			}
		}
		s.mu.Unlock()
		if left <= 0 {
			s.end(reason, nil)
			return
		}
		timer.Reset(left)
	}
}

// keepAuthorized ends the session of a user who has lost access, also at the end time of an approval that the access
// relies on (TargetAuthorizer).
func (s *session) keepAuthorized() {
	ticker := time.NewTicker(s.m.o.AuthorizeEvery)
	defer ticker.Stop()
	deadline := time.NewTimer(time.Hour)
	deadline.Stop()
	defer deadline.Stop()
	arm := func(until time.Time) {
		deadline.Stop()
		if !until.IsZero() {
			deadline.Reset(max(time.Until(until), 0))
		}
	}
	failed := 0
	var ends time.Time // of the approval the access relied on at the last check that passed; zero: none
	check := func() bool {
		s.mu.Lock()
		b, generation := s.backend, s.generation
		s.mu.Unlock()
		until, err := s.authorize(b)
		s.mu.Lock()
		same := s.generation == generation
		s.mu.Unlock()
		switch {
		case err == nil:
			failed = 0
			ends = until
			arm(until)
		case !same: // resumed with another sign-in meanwhile, which counts from now on
		case isCheckFailure(err) && !ends.IsZero() && !time.Now().Before(ends):
			// the approval has ended: a check that can't tell whether another one runs doesn't keep the session
			s.m.log.Errorf("session %s: checking access after its approval ended: %v", s.info.SessionID, err)
			s.end(ReasonAccessEnded, nil)
			return false
		case isCheckFailure(err) && failed+1 < authorizeRetries:
			failed++
			s.m.log.Errorf("session %s: checking access: %v", s.info.SessionID, err)
		default:
			s.end(lostReason(err), nil)
			return false
		}
		return true
	}
	s.mu.Lock()
	_, timed := s.backend.(TargetAuthorizer)
	timed = timed || s.info.RecordedOnly
	s.mu.Unlock()
	if timed && !check() { // to learn when the access ends
		return
	}
	for {
		select {
		case <-ticker.C:
		case <-deadline.C:
		case <-s.done:
			return
		}
		if !check() {
			return
		}
	}
}

// lostReason is why a session ends whose access check failed with err: ReasonAccessEnded when its approved access
// request ended, else ReasonAccessLost.
func lostReason(err error) string {
	var e *Error
	if errors.As(err, &e) && e.Code == CodeAccessRequestRequired {
		return ReasonAccessEnded
	}
	return ReasonAccessLost
}

// authorize also asks about the saved credential of a drive, which may stay open for weeks. A terminal or desktop is
// rather something that its user sits at. It returns when the access ends (zero: no set end).
func (s *session) authorize(b Backend) (time.Time, error) {
	until, err := authorizeTarget(s.ctx, b, s.info)
	if err != nil || s.drive == nil || s.info.CredentialID == 0 {
		return until, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, authorizeTimeout)
	defer cancel()
	var changed *Error
	err = b.CheckCredential(ctx, s.info.ClientID, s.info.Kind, s.info.Target, SignIn{
		CredentialID: s.info.CredentialID, Username: s.info.Username, Share: s.drive.options.Share, ReadOnly: s.drive.options.ReadOnly,
		Typed: true, // a new password doesn't matter to a connection that is there
	})
	if err != nil && !errors.As(err, &changed) {
		return until, fmt.Errorf("%w: %w", ErrCheckFailed, err)
	}
	return until, err
}

// authorizeTarget asks b about the session info: for its target, when b is a TargetAuthorizer.
func authorizeTarget(ctx context.Context, b Backend, info Info) (time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, authorizeTimeout)
	defer cancel()
	if info.RecordedOnly {
		if r, ok := b.(RecordedAuthorizer); ok {
			return r.AuthorizeRecorded(ctx, info.ClientID, info.Kind, info.Target)
		}
		return time.Time{}, errRecordedOnly(info.Kind, "this server can't check it.")
	}
	if t, ok := b.(TargetAuthorizer); ok {
		return t.AuthorizeTarget(ctx, info.ClientID, info.Target)
	}
	return time.Time{}, b.Authorize(ctx, info.ClientID)
}

func isCheckFailure(err error) bool {
	return errors.Is(err, ErrCheckFailed) || errors.Is(err, context.DeadlineExceeded)
}

// keepAlive notices a device or host that is gone without a word. Anything it sends counts as life:
// behind a lot of output, the answer itself can take long.
func (s *session) keepAlive() {
	ticker := time.NewTicker(keepaliveEvery)
	defer ticker.Stop()
	var waiting atomic.Bool
	for {
		select {
		case <-ticker.C:
		case <-s.done:
			return
		}
		if s.conn.silence() > keepaliveTimeout {
			s.end(ReasonDeviceOffline, nil)
			return
		}
		if waiting.CompareAndSwap(false, true) {
			go s.contained(func() {
				defer waiting.Store(false)
				if s.client == nil { // a file server; this also keeps it from closing a connection that isn't used
					_, _ = s.drive.storage.Stat(s.ctx, "")
					return
				}
				_, _, _ = s.client.SendRequest("keepalive@openssh.com", true, nil)
			})
		}
	}
}

// watchRecording notices a recording that fails between outputs.
func (s *session) watchRecording() {
	select {
	case <-s.recorder.Failed():
		s.recordingFailed(s.recorder.Err())
	case <-s.done:
	}
}

// recordingFailed ends a session that must be recorded. Another one goes on unrecorded, and the browser is told.
func (s *session) recordingFailed(err error) {
	if !s.recording.CompareAndSwap(true, false) {
		return
	}
	if s.recordRequired {
		s.m.log.Infof("session %s: ended, as its recording failed: %v", s.info.SessionID, err)
		s.end(ReasonRecordingFailed, nil)
		return
	}
	s.m.log.Infof("session %s: no longer recorded: %v", s.info.SessionID, err)
	message := "The recording stopped. The rest of this session isn't recorded."
	if err != nil {
		message = err.Error() + " The rest of this session isn't recorded."
	}
	s.mu.Lock()
	k := s.att
	s.mu.Unlock()
	if k != nil {
		k.send(recordingFrame{Type: "recording", State: "stopped", Message: message})
	}
}
