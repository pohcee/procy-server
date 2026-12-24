package remotesession

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/contain"
	"github.com/pohcee/procy-server/server/remotedesktop"
)

// Remote desktops. guacd turns RDP into drawing instructions (package remotedesktop), and the websocket carries those
// as a terminal's input and output, in binary frames. The browser sends whole instructions in each frame.
//
// A screen can't be continued in the middle, so a desktop without a websocket is disconnected, which its machine is
// used to: it keeps the programs running. A resumed session signs in again, with what it signed in with before, and the
// browser starts with an empty screen. The sign-in is kept in memory for that as long as the session lives.

const identifyTimeout = 30 * time.Second

// desktop is the part of a session that only desktops have.
type desktop struct {
	target  Target
	signIn  SignIn
	nla     bool
	trusted string        // the machine's certificate; the password is sent to no other
	turn    chan struct{} // held while connecting again
	first   *link
	link    *link // guarded by session.mu; nil while disconnected
}

// link is one connection to a desktop.
type link struct {
	d      *remotedesktop.Desktop
	cancel context.CancelFunc
	over   chan struct{} // its output has ended
}

func errDesktopUnavailable() *Error {
	return &Error{CodeDesktopUnavailable, "Remote desktops aren't available: the server's remote desktop service (guacd) doesn't answer. Ask an administrator."}
}

// identify reads the machine's certificate, compares it with the remembered one, and remembers it the first time. It
// runs before anybody is asked for a password.
func (f *flow) identify() error {
	f.k.send(statusFrame{Type: "status", Stage: stageConnecting})
	id, err := f.readIdentity()
	if err != nil {
		return err
	}
	if !id.NLA && !f.withoutNLA() { // before a first certificate is remembered
		return errNLARequired(f.target)
	}
	key := HostKey{Algorithm: CertificateAlgorithm, Fingerprint: id.Fingerprint, Key: id.Certificate}
	var changed *hostKeyChanged
	if err = f.checkHostKey(f.k.ctx, key); errors.As(err, &changed) {
		if err = f.acceptHostKey(changed); err == nil {
			if err = f.checkHostKey(f.k.ctx, key); errors.As(err, &changed) {
				err = errKeyChangedAgain()
			}
		}
	}
	f.identity = id
	return err
}

// withoutNLA leaves out the sign-ins that can't be used without NLA. It returns false if there is no other way.
func (f *flow) withoutNLA() bool {
	if len(f.plan.SignIns) > 0 && f.plan.Explicit {
		return !f.plan.SignIns[0].RequireNLA
	}
	var usable []SignIn
	for _, si := range f.plan.SignIns {
		if !si.RequireNLA {
			usable = append(usable, si)
		} else if f.plan.AskUsername == "" {
			f.plan.AskUsername = si.Username
		}
	}
	f.plan.SignIns = usable
	return len(usable) > 0 || !f.plan.RequireNLA
}

func (f *flow) readIdentity() (*remotedesktop.Identity, error) {
	ctx, cancel := context.WithTimeout(f.k.ctx, identifyTimeout)
	defer cancel()
	stream, err := f.b.Dial(ctx, f.open.ClientID, KindRDP, f.target)
	var id *remotedesktop.Identity
	if err == nil {
		id, err = remotedesktop.ReadIdentity(ctx, guardedStream{stream, func(p *contain.Panic) {
			f.m.log.Errorf("client %q: opening a session: %s", f.open.ClientID, p)
		}})
	}
	if err == nil {
		return id, nil
	}
	if f.k.ctx.Err() != nil {
		return nil, f.k.ctx.Err()
	}
	return nil, f.m.desktopError(f.open.ClientID, f.target, err)
}

func errNLARequired(t Target) *Error {
	return &Error{CodeNLARequired, "The remote desktop at " + t.String() + " doesn't offer network level authentication (NLA), " +
		"so Procy didn't send the password. Turn NLA on there, or allow TLS without NLA for this sign-in if you know that " +
		"the machine doesn't have it."}
}

// desktopError explains why a desktop didn't come about.
func (m *Manager) desktopError(clientID string, t Target, err error) error {
	var known *Error
	var status *remotedesktop.StatusError
	at := t.String()
	const hint = " Check that Remote Desktop is turned on there (Windows Home doesn't have it), or that xrdp is running."
	switch {
	case errors.As(err, &known):
		return known
	case errors.Is(err, remotedesktop.ErrRefused):
		return errRefused
	case errors.Is(err, remotedesktop.ErrOtherCertificate):
		return &Error{CodeHostKeyRejected, "The certificate of " + at + " is not the one from before, so Procy didn't send the password. " +
			"Connect again to compare them."}
	case errors.Is(err, remotedesktop.ErrUnavailable):
		return errDesktopUnavailable()
	case errors.Is(err, remotedesktop.ErrBusy):
		return &Error{CodeServerBusy, "The server is busy: it has as many remote desktops open as it can serve. Try again later."}
	case errors.Is(err, remotedesktop.ErrNoTLS):
		return &Error{CodeTargetUnreachable, "The remote desktop at " + at + " only offers RDP's old encryption, which doesn't " +
			"prove which machine it is. Turn on TLS or network level authentication there."}
	case errors.Is(err, remotedesktop.ErrNotRDP):
		return &Error{CodeTargetUnreachable, "What answers at " + at + " is not a remote desktop." + hint}
	case errors.Is(err, remotedesktop.ErrTimeout), errors.Is(err, context.DeadlineExceeded):
		return &Error{CodeTargetUnreachable, "The remote desktop at " + at + " did not answer in time."}
	case errors.As(err, &status) && status.Code == remotedesktop.StatusForbidden:
		return &Error{CodeSignInFailed, "The remote desktop at " + at + " doesn't let this user in. The account may lack the " +
			"right to use Remote Desktop, or its password has expired."}
	}
	m.log.Infof("client %q: opening the desktop at %s: %v", clientID, at, err)
	return &Error{CodeTargetUnreachable, "The remote desktop at " + at + " closed the connection." + hint}
}

// openDesktop signs in once.
func (f *flow) openDesktop(si SignIn) (s *session, err error) {
	if si.RequireNLA && !f.identity.NLA {
		return nil, errNLARequired(f.target)
	}
	if si.Password == "" {
		return nil, errRefused // can't happen with a form that insists on one
	}
	owner := f.b.Owner()
	if busy := f.m.takeDesktop(f.k.ctx, owner); busy != nil {
		return nil, busy
	}
	leave := sync.OnceFunc(func() { f.m.leaveDesktop(owner) })
	opened := false
	defer func() {
		if !opened {
			leave()
		}
	}()
	f.k.send(statusFrame{Type: "status", Stage: stageSigningIn})
	ctx, cancel := context.WithCancel(f.m.ctxFor(f.b))
	unlink := context.AfterFunc(f.k.ctx, cancel)
	defer func() {
		if !opened {
			unlink()
			cancel()
		}
	}()

	s = newSession(f.m, f.b, Info{
		SessionID: randomText(sessionIDBytes), ClientID: f.open.ClientID, Kind: KindRDP, Target: f.target,
		Username: si.Username, CredentialID: si.CredentialID, CredentialLabel: si.Label, StartedAt: time.Now(),
		RecordedOnly: f.plan.RecordedOnly, AccessRequestID: f.plan.AccessRequestID,
	}, f.k.getSize())
	s.ctx = ctx
	s.release = func() { defer cancel(); leave() }
	s.desktop = &desktop{target: f.target, signIn: si, nla: f.identity.NLA, trusted: f.identity.Fingerprint, turn: make(chan struct{}, 1)}
	s.stdin = desktopInput{s}
	l, err := s.connectDesktop(ctx, f.b, f.open.Desktop)
	switch {
	case s.crashed.Load():
		return nil, errInternal()
	case f.k.ctx.Err() != nil:
		return nil, f.k.ctx.Err()
	case err != nil:
		return nil, err
	case !unlink():
		return nil, context.Canceled
	}
	// before anything of the desktop is shown: a desktop that must be recorded and can't be doesn't open
	w, h := remotedesktop.FitSize(f.open.Desktop.Width, f.open.Desktop.Height)
	if err := f.record(s, size{cols: w, rows: h}); err != nil {
		l.cancel()
		return nil, err
	}
	s.desktop.first, s.desktop.link = l, l
	f.made, opened = s, true
	return s, nil
}

// A time zone is given to guacd, which puts it into its environment: nothing that looks like a path.
var timezone = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+-]*(/[A-Za-z0-9_+-]+){0,2}$`)

// connectDesktop connects once. The link ends with ctx.
func (s *session) connectDesktop(ctx context.Context, b Backend, o DesktopOptions) (*link, error) {
	d := s.desktop
	login := remotedesktop.Login{
		Username: d.signIn.Username, Password: d.signIn.Password, Fingerprint: d.trusted, NLA: d.nla, Console: d.signIn.Console,
	}
	if domain, user, ok := strings.Cut(login.Username, `\`); ok {
		login.Domain, login.Username = domain, user
		if domain == "." { // "this machine"
			login.Domain = ""
		}
	}
	options := remotedesktop.Options{
		Width: o.Width, Height: o.Height, Keyboard: o.Keyboard, Quality: o.Quality, Sound: o.Sound,
		NoClipboard: s.info.RecordedOnly, // the clipboard isn't recorded
		Crashed:     s.crash,
	}
	if d.signIn.Keyboard != "" {
		options.Keyboard = d.signIn.Keyboard
	}
	if len(o.Timezone) <= 64 && timezone.MatchString(o.Timezone) {
		options.Timezone = o.Timezone
	}
	ctx, cancel := context.WithCancel(ctx)
	opened, err := s.m.o.Guacd.Connect(ctx, func(ctx context.Context) (io.ReadWriteCloser, error) {
		return b.Dial(ctx, s.info.ClientID, KindRDP, d.target)
	}, login, options)
	if err != nil {
		cancel()
		return nil, s.m.desktopError(s.info.ClientID, d.target, err)
	}
	return &link{d: opened, cancel: cancel, over: make(chan struct{})}, nil
}

// checkCredential makes sure that the remembered sign-in may still be used, and ends the session if not.
func (s *session) checkCredential(ctx context.Context, b Backend) error {
	if s.desktop.signIn.CredentialID == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	err := b.CheckCredential(ctx, s.info.ClientID, KindRDP, s.desktop.target, s.desktop.signIn)
	var known *Error
	if errors.As(err, &known) {
		s.end(ReasonAccessLost, nil)
	}
	return err
}

// reconnect signs in again for a browser that comes back, in place of the websocket before, if any. The token has been
// checked. The session stays, for as long as it would have without this, if the machine can't be reached now.
func (s *session) reconnect(k *socket, b Backend, f clientFrame) error {
	ctx, cancel := context.WithCancel(s.ctx)
	unlink := context.AfterFunc(k.ctx, cancel)
	defer unlink()

	before, old := s.interrupt()
	signal(s.space)
	signal(s.changed)
	if before != nil {
		before.finish(newExit(ReasonTakenOver, nil))
	}

	select {
	case s.desktop.turn <- struct{}{}:
	case <-ctx.Done():
		cancel()
		return errResumeFailed()
	}
	defer func() { <-s.desktop.turn }()
	if old != nil {
		<-old.over
	}
	k.send(statusFrame{Type: "status", Stage: stageConnecting})
	l, err := s.connectDesktop(ctx, b, f.Desktop)
	if err != nil {
		cancel()
		return s.reconnectFailed(err)
	}

	if !s.show(l, k, b, sha256.Sum256([]byte(f.Token)), unlink) {
		cancel()
		l.cancel()
		return errResumeFailed()
	}
	// the same recording goes on, with the new link's empty screen; the old link's output has ended
	if dr, ok := s.recorder.(DesktopRecorder); ok && s.recording.Load() {
		if err := dr.Reset(); err != nil {
			s.recordingFailed(err)
		}
	}
	go s.contained(func() { s.showDesktop(l) })
	return nil
}

// interrupt disconnects the desktop from its browser and machine, and returns both.
func (s *session) interrupt() (before *socket, old *link) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before, old = s.att, s.desktop.link
	if before != nil {
		s.att = nil
		s.detachedAt = time.Now()
	}
	s.dropDesktop()
	return before, old
}

// show attaches k with a new link. unlink ends the tie between the link and k; it is false if k is gone.
func (s *session) show(l *link, k *socket, b Backend, hash tokenHash, unlink func() bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	// The session may have ended meanwhile, or another websocket of the same person was faster.
	if s.ended || s.att != nil || !s.opens(hash) || !unlink() ||
		!s.attach(k, readyFrame{Resumed: true, Offset: s.ring.end, End: s.ring.end}) {
		return false
	}
	s.backend, s.previous, s.desktop.link = b, &hash, l
	return true
}

// reconnectFailed ends the session if trying again can't help.
func (s *session) reconnectFailed(err error) error {
	if s.ctx.Err() != nil {
		return errResumeFailed()
	}
	var known *Error
	if errors.Is(err, errRefused) {
		known = &Error{CodeSignInFailed, "The remote desktop doesn't accept the password from before any more. Connect again to sign in."}
		err = known
	}
	if errors.As(err, &known) && (known.Code == CodeSignInFailed || known.Code == CodeHostKeyRejected) {
		s.end(ReasonConnectionLost, nil)
	}
	return err
}

// dropDesktop ends the connection to the machine, which keeps the desktop. s.mu is held.
func (s *session) dropDesktop() {
	if s.desktop == nil || s.desktop.link == nil {
		return
	}
	s.desktop.link.cancel()
	s.desktop.link = nil
	s.in = nil
	s.ring.drop()
}

// runDesktop shows the first connection, and waits for the end of the session.
func (s *session) runDesktop() {
	s.showDesktop(s.desktop.first)
	<-s.done
}

// showDesktop passes on the output of a link until it ends.
func (s *session) showDesktop(l *link) {
	defer close(l.over)
	defer l.cancel()
	for {
		instruction, drawn, err := l.d.Next()
		if err != nil {
			s.mu.Lock()
			current := s.desktop.link == l
			s.mu.Unlock()
			if current {
				s.end(desktopEnded(err, l.d.DeviceError()), nil)
			}
			return
		}
		if _, err = s.output(instruction, drawn, l); err != nil {
			return
		}
	}
}

func desktopEnded(err, deviceErr error) string {
	var status *remotedesktop.StatusError
	switch {
	case deviceErr != nil:
		return ReasonDeviceOffline
	case errors.Is(err, remotedesktop.ErrDropped):
		return ReasonConnectionLost
	case !errors.As(err, &status): // signed out
		return ReasonExited
	case status.Code == remotedesktop.StatusSessionConflict:
		return ReasonDesktopTaken
	case status.Code == remotedesktop.StatusSessionClosed, status.Code == remotedesktop.StatusSessionTimeout:
		return ReasonExited
	}
	return ReasonConnectionLost
}

// desktopInput checks input of the browser. human is true if a person did something.
func (s *session) desktopInput(k *socket, p []byte) (allowed []byte, human bool) {
	s.mu.Lock()
	var l *link
	if s.att == k {
		l = s.desktop.link
	}
	s.mu.Unlock()
	if l == nil {
		return nil, false
	}
	allowed, human, err := l.d.Filter(p) // only k's reader gets here for this link
	if err != nil {
		k.fail(errNotUnderstood())
		return nil, false
	}
	if x, y, moved := l.d.Pointer(); moved && s.recording.Load() {
		if dr, ok := s.recorder.(DesktopRecorder); ok {
			dr.MovePointer(x, y)
		}
	}
	return allowed, human
}

// desktopInput sends input to the current link. A failure shows in the output, which ends the session.
type desktopInput struct{ s *session }

func (i desktopInput) Write(p []byte) (int, error) {
	i.s.mu.Lock()
	l := i.s.desktop.link
	i.s.mu.Unlock()
	if l != nil {
		_, _ = l.d.Write(p)
	}
	return len(p), nil
}
