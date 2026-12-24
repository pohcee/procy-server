// Package remotesession runs terminals and remote desktops on devices for browsers: it signs in to the
// SSH or RDP server of a device, and connects the shell or screen to a websocket that may drop and come back.
//
// It knows nothing of users, credentials or how a device is reached. All of that is behind Backend.
package remotesession

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/pohcee/procy-server/server/contain"
	"github.com/pohcee/procy-server/server/drives"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/remotedesktop"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// Defaults of Options.
const (
	DefaultResumeFor      = 5 * time.Minute
	DefaultIdleAfter      = 30 * time.Minute
	DefaultNoInputAfter   = 12 * time.Hour
	DefaultAuthorizeEvery = 30 * time.Second
	DefaultMaxPerUser     = 10
	DefaultBufferBytes    = 1 << 20
	DefaultMaxDesktops    = 10
	// Each drive may take some 30 MB at the worst.
	DefaultMaxDrives        = 50
	DefaultMaxDrivesPerUser = 10

	minBufferBytes = 4 << 10
	// A desktop is redrawn after a drop, so this isn't history: a quarter of it may be under way to the browser.
	desktopBufferBytes = 2 << 20
)

// How long Close waits for browsers to be told, and then for the rest.
const (
	closeGrace = 2 * time.Second
	closeLimit = 5 * time.Second
)

// ErrCheckFailed may be returned, also wrapped, by Backend.Authorize when it can't tell whether the
// user still has access, for example because the database doesn't answer. The session then goes on
// until that has happened three times in a row. Running into the context's deadline counts as such.
var ErrCheckFailed = errors.New("access could not be checked")

// Target is an address as seen from the device.
type Target struct {
	Host string
	Port int
}

// Owner is who a session belongs to. Nobody else can resume it.
type Owner struct {
	Tenant   tenant.ID
	Username string
}

// SignIn is one way to sign in. One without a password, a private key and a personal key is a known username whose password
// the person is asked for.
type SignIn struct {
	CredentialID int64 // 0 if it isn't a saved credential
	Label        string
	Username     string
	Password     string
	PrivateKey   []byte
	Passphrase   string
	Key          *Key   // the person's own; without a username, they are asked for it
	FirstCommand string // of a saved credential: typed into the new shell if that signs in without a person

	// For desktops. The domain, if any, is in Username: DOMAIN\user.
	Keyboard   string // wins over the person's; may be empty
	Console    bool
	RequireNLA bool   // never send the password to a server without network level authentication
	ReadOnly   bool   // a drive with this sign-in is read only, whatever the person wants
	Share      string // for Save: the one that the drive shows
	// Typed means that the person typed the password, also if the username is that of a saved credential.
	Typed bool
	// Unverified is set for Save when the machine doesn't say whether the password was right.
	Unverified bool
}

// Plan is what to connect to and how.
type Plan struct {
	Target      Target // 127.0.0.1, and the port of the kind, where empty
	SignIns     []SignIn
	AskUsername string // suggested if the person is asked
	AskReason   string // why, if no sign-in was refused: AskNoneSaved (default) or AskVaultLocked
	// Explicit means that the person chose the sign-in: only the first of SignIns is tried.
	Explicit         bool
	CanSave          bool
	CanAcceptHostKey bool
	// NoNewHostKey, when set, is why the person may not trust a host key (or certificate) that isn't remembered yet,
	// nor accept a changed one: it would be kept for everyone (an approval of one service only). The session stops
	// with it before anything is sent.
	NoNewHostKey string
	RequireNLA   bool // of a sign-in that the person types
	// Record is RecordOn or RecordRequired for a terminal or desktop that is to be recorded; "" for none.
	Record string
	// RecordedOnly: the person may use this terminal or desktop only because of an approval of recorded sessions
	// (AccessRequestID): it is recorded as required whatever Record says, has no files, adds no key, trusts no new host
	// key or certificate, and is checked with RecordedAuthorizer. Only for terminals (KindSSH) and desktops (KindRDP).
	RecordedOnly    bool
	AccessRequestID string
}

// How a terminal or desktop is recorded (Plan.Record).
const (
	// RecordOn records when possible: without a recording, the session goes on and the person is told.
	RecordOn = "on"
	// RecordRequired: no recording, no session.
	RecordRequired = "required"
)

// Recorder records the output and the sizes of a terminal (Backend.Record). Output and Resize may wait while what came
// before is stored. Their errors, and Err, must be fit to show to the person: they say why the recording stopped.
type Recorder interface {
	Output(p []byte) error
	Resize(cols, rows int) error
	// Failed is closed when the recording has failed, also between calls; Err says why.
	Failed() <-chan struct{}
	Err() error
	// Close stores what is left; reason is why the session ended. It returns within a few seconds.
	Close(reason string)
}

// DesktopRecorder is the Recorder of a desktop (Backend.Record of a KindRDP session). Resize is not used: the size of
// the screen is in the output.
type DesktopRecorder interface {
	Recorder
	// Reset starts a new screen within the same recording: the desktop connected again, and starts empty.
	Reset() error
	// MovePointer records where the person moved the pointer, which guacd doesn't send back. It never waits.
	MovePointer(x, y int)
}

// DesktopRecordedNotice tells the person in a recorded desktop, also on pages that only show the notice.
const DesktopRecordedNotice = "This remote desktop is recorded."

// HostKey is what a machine proves its identity with: the host key of an SSH server, or the certificate
// of an RDP server.
type HostKey struct {
	Algorithm   string // ssh.PublicKey.Type, or CertificateAlgorithm
	Fingerprint string // ssh.FingerprintSHA256, or remotedesktop.Identity.Fingerprint
	Key         []byte // ssh.PublicKey.Marshal, or the certificate (DER)
}

// CertificateAlgorithm is the HostKey.Algorithm of certificates.
const CertificateAlgorithm = "x509"

// Info describes a session for the audit log. It holds no secrets.
type Info struct {
	SessionID       string
	ClientID        string
	Kind            string
	Target          Target
	Username        string
	CredentialID    int64
	CredentialLabel string
	KeyID           int64 // of a personal key
	KeyName         string
	KeyFingerprint  string
	StartedAt       time.Time
	Drive           *DriveInfo // nil for other kinds
	// RecordedOnly and AccessRequestID are the plan's (Plan.RecordedOnly).
	RecordedOnly    bool
	AccessRequestID string
}

// Backend is one websocket's view of the server: its user, with the permissions of the sign-in that
// opened it. Its methods outlive the request, and may be called from several goroutines.
//
// The contexts carry the owner's tenant. An *Error is passed on to the browser; any other error is
// logged and shown as an internal one, so it must not hold a secret either.
type Backend interface {
	Owner() Owner
	// Prepare checks the request and chooses the target and the sign-ins.
	Prepare(ctx context.Context, req Open) (*Plan, error)
	// Dial connects to the target through the device. The connection lives until ctx ends, or until it
	// is closed. Dial must return when ctx ends.
	Dial(ctx context.Context, clientID, kind string, t Target) (io.ReadWriteCloser, error)
	// KnownHost returns the HostKey.Fingerprint and Algorithm of the remembered key, or an empty fingerprint.
	KnownHost(ctx context.Context, clientID string, t Target) (fingerprint, algorithm string, err error)
	// TrustHost remembers a host key in place of the one with the fingerprint old ("" for the first one).
	// It is called before anything secret is sent, and an error stops the connection. If another key than
	// old is remembered by now, it changes nothing and returns ErrOtherHostKey.
	TrustHost(ctx context.Context, clientID string, t Target, key HostKey, old string) error
	// Save stores a sign-in that has just worked.
	Save(ctx context.Context, clientID, kind string, t Target, used SignIn) error
	// CheckCredential is asked before a desktop is resumed with a saved credential, whose password this side still
	// remembers, and now and then while a drive is open with one. An *Error means that it was changed or deleted, or that the user may not use it any more, and ends the
	// session. After any other error the session stays, but isn't resumed this time.
	CheckCredential(ctx context.Context, clientID, kind string, t Target, used SignIn) error
	// MayUseKeys is true for a person who is signed in, and false for API tokens and scripts, which can't use
	// personal keys, also not by resuming a session.
	MayUseKeys() bool
	// Key returns a personal key of the owner. It fails if MayUseKeys is false.
	Key(ctx context.Context, id int64) (*Key, error)
	// LoadKey returns the private half of a key, whose public half the server has accepted: PEM, still locked if
	// the key has a passphrase. It may return a *KeyError.
	LoadKey(ctx context.Context, id int64) ([]byte, error)
	// UseKey is called just before each signature. It checks again that the key and the person's access still
	// exist, and records the use. It may return a *KeyError.
	UseKey(ctx context.Context, clientID string, t Target, username string, key Key) error
	// KeyAdded is called after a key was added to the account of a session, or found there (added is false).
	KeyAdded(s Info, key Key, added bool)
	// Remember is told of usernames that the person chose or a personal key signed in with, and whether they worked.
	Remember(ctx context.Context, clientID string, t Target, username string, works bool)
	// Authorize is polled, and asked before a session is resumed. An error ends the session, except
	// for ErrCheckFailed.
	Authorize(ctx context.Context, clientID string) error
	// Record starts the recording of a terminal whose plan asks for one, before its shell starts, or of a desktop
	// (s.Kind KindRDP, cols and rows its size in pixels, a DesktopRecorder), before its first picture is shown. An
	// *Error is shown to the person; for RecordRequired any error stops the session.
	Record(ctx context.Context, s Info, cols, rows int, required bool) (Recorder, error)
	// Started and Ended are called once each, in this order, and only for sessions with a shell. Ended
	// is called on the Backend of the last websocket. A session that nobody resumed ends with
	// ReasonDisconnected.
	Started(s Info)
	Ended(s Info, reason string)
	// Changed is told of everything that was changed on a drive, some at a time, before Ended.
	Changed(s Info, changes []drives.Change)
}

// TargetAuthorizer is a Backend that authorizes a session for its target (an approved access request may be for one
// service on a device), and says when that access ends (zero: no set end). Sessions ask it instead of Authorize, and
// are checked again at that end.
type TargetAuthorizer interface {
	AuthorizeTarget(ctx context.Context, clientID string, t Target) (time.Time, error)
}

// RecordedAuthorizer authorizes a session of kind (KindSSH or KindRDP) that runs only because of an approval of
// recorded sessions (Info.RecordedOnly), and says when that access ends. Such a session is never asked about with
// Authorize or AuthorizeTarget: a Backend without this method ends it.
type RecordedAuthorizer interface {
	AuthorizeRecorded(ctx context.Context, clientID, kind string, t Target) (time.Time, error)
}

// errRecordedOnly refuses what a session of kind that runs only because of an approval of recorded sessions can't do.
func errRecordedOnly(kind, what string) *Error {
	of := "a recorded terminal"
	switch kind {
	case KindRDP:
		of = "a recorded remote desktop"
	case "":
		of = "a recorded terminal or remote desktop"
	}
	return &Error{Code: CodeAccessRequestRequired, Message: "Your approval is for " + of + " only: " + what}
}

// Options of a Manager. A value that is zero or less means the default.
type Options struct {
	ResumeFor      time.Duration // how long a session is kept without a websocket
	IdleAfter      time.Duration // ends a session without input and output
	NoInputAfter   time.Duration // ends a session without input
	AuthorizeEvery time.Duration
	MaxPerUser     int // sessions, with those being signed in and those waiting to be resumed
	BufferBytes    int // output kept per session
	Log            *logger.Logger

	Guacd       *remotedesktop.Guacd // opens desktops; nil if this server has none
	MaxDesktops int                  // of all users
	// MaxDesktopsPerTenant is how many of them one organization may have; 0: all.
	MaxDesktopsPerTenant int

	DriveOpeners     // a nil one means that there are no drives of that kind
	MaxDrives        int
	MaxDrivesPerUser int
	// MaxDrivesPerTenant is how many one organization may have; 0: all.
	MaxDrivesPerTenant int

	// Meter counts how long desktops are open (usage metering); nil: off.
	Meter *metering.Meter
}

// Manager holds all sessions of this process.
type Manager struct {
	o      Options
	log    *logger.Logger
	ctx    context.Context // ends all connections to devices
	cancel context.CancelFunc
	work   sync.WaitGroup // websockets and sessions

	refusals keyMemory // personal keys that were refused
	known    keyMemory // personal keys that were accepted, so that their passphrase can be asked for without a connection
	turns    turns

	mu       sync.Mutex
	closed   bool
	sockets  map[*socket]struct{}
	sessions map[string]*session
	perUser  map[Owner]int

	openDesktops int // of all users, with those being opened and those waiting to be resumed
	desktops     map[Owner]int

	openDrives  int // of all users, with those being opened
	drives      map[Owner]int
	savingFiles sync.WaitGroup // drives that still answer requests
}

// New returns a Manager without sessions.
func New(o Options) *Manager {
	orDefault(&o.ResumeFor, DefaultResumeFor)
	orDefault(&o.IdleAfter, DefaultIdleAfter)
	orDefault(&o.NoInputAfter, DefaultNoInputAfter)
	orDefault(&o.AuthorizeEvery, DefaultAuthorizeEvery)
	orDefault(&o.MaxPerUser, DefaultMaxPerUser)
	orDefault(&o.BufferBytes, DefaultBufferBytes)
	orDefault(&o.MaxDesktops, DefaultMaxDesktops)
	orDefault(&o.MaxDrives, DefaultMaxDrives)
	orDefault(&o.MaxDrivesPerUser, DefaultMaxDrivesPerUser)
	o.BufferBytes = max(o.BufferBytes, minBufferBytes)
	if o.Log == nil {
		o.Log = logger.NewLogger("", logger.LogOutput{}, logger.LogLevelError) // writes nowhere
	}
	m := &Manager{
		o:        o,
		log:      o.Log.Fork("remote-session"),
		sockets:  map[*socket]struct{}{},
		sessions: map[string]*session{},
		perUser:  map[Owner]int{},
		desktops: map[Owner]int{},
		drives:   map[Owner]int{},
	}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	return m
}

func orDefault[T int | time.Duration](v *T, value T) {
	if *v <= 0 {
		*v = value
	}
}

// ctxFor returns a context for work that may outlive the websocket.
func (m *Manager) ctxFor(b Backend) context.Context {
	return tenant.WithID(m.ctx, b.Owner().Tenant)
}

// Serve runs one websocket until it closes. The session goes on without it, for a while.
func (m *Manager) Serve(conn *websocket.Conn, b Backend) {
	k := newSocket(m.ctxFor(b), conn)
	m.mu.Lock()
	closed := m.closed
	if !closed {
		m.sockets[k] = struct{}{}
		m.work.Add(1)
	}
	m.mu.Unlock()
	if closed {
		k.finish(newExit(ReasonServerStopping, nil))
	} else {
		defer m.work.Done()
	}
	defer func() {
		m.mu.Lock()
		delete(m.sockets, k)
		m.mu.Unlock()
	}()

	go func() {
		if !m.contained(k, k.writeLoop) {
			k.kill() // there is nobody left to say why
		}
		m.contained(k, k.written)
	}()
	if !m.contained(k, func() { k.readLoop(func(f clientFrame) { m.first(k, b, f) }) }) {
		m.contained(k, k.waitUntilClosed)
	}
	k.kill()
	<-k.over
}

// first handles the first frame of a websocket. It doesn't block.
func (m *Manager) first(k *socket, b Backend, f clientFrame) {
	if to := (size{f.Cols, f.Rows}); to.valid() {
		k.setSize(to)
	}
	switch {
	case f.Type == "open" && f.ClientID != "" && len(f.ClientID) <= maxClientID && isKind(f.Kind) && f.Port >= 0 && f.Port <= 65535:
		m.work.Go(func() { m.open(k, b, f.Open) })
	case f.Type == "resume" && f.Received >= 0:
		m.work.Go(func() { m.resume(k, b, f) })
	default:
		k.fail(errNotUnderstood())
	}
}

// open signs in and starts a session.
func (m *Manager) open(k *socket, b Backend, o Open) {
	f := &flow{m: m, k: k, b: b, open: o}
	if p := contain.Do(f.start); p != nil {
		m.crash(k, f.made, fmt.Sprintf("client %q: opening a session", o.ClientID), p)
	}
}

func (f *flow) start() {
	m, k, b, o := f.m, f.k, f.b, f.open
	owner := b.Owner()
	if o.Kind == KindRDP && m.o.Guacd == nil {
		k.fail(errDesktopUnavailable())
		return
	}
	if isDrive(o.Kind) {
		if err := f.checkDrive(); err != nil {
			k.fail(m.explain(o.ClientID, err))
			return
		}
	}
	if err := m.reserve(k.ctx, owner, o.Kind); err != nil {
		k.fail(err)
		return
	}
	placed := false
	defer func() {
		if !placed {
			m.giveBack(owner, o.Kind)
		}
	}()
	s, err := f.run()
	if err != nil {
		if k.ctx.Err() == nil {
			k.fail(m.explain(o.ClientID, err))
		}
		return
	}
	leave := sync.OnceFunc(func() { m.giveBack(owner, o.Kind) })
	ended := leave
	if s.drive != nil {
		ended = func() {} // it keeps its place until its memory is free, see below
	}
	if placed = s.whenEnded(ended); !placed { // something has panicked meanwhile
		if s.drive != nil {
			s.drive.discard()
		}
		if s.recorder != nil {
			s.recorder.Close(ReasonNotStarted)
		}
		k.fail(errInternal())
		return
	}

	var open *metering.Span
	if s.desktop != nil {
		open = m.o.Meter.Desktop(owner.Tenant)
	}
	m.work.Add(1)
	defer s.run(s.size, func() {
		defer m.work.Done()
		defer leave()
		open.End()
		m.log.Infof("session %s: ended: %s", s.info.SessionID, s.reason)
	})
	m.log.Infof("session %s: %q signed in to %s of client %q as %q", s.info.SessionID, owner.Username,
		s.info.Target, s.info.ClientID, s.info.Username)
	b.Started(s.info)
	if !m.add(s) {
		s.end(ReasonServerStopping, nil)
	} else if !s.start(k, strings.TrimSpace(f.notice+" "+f.recordNote)) {
		s.end(ReasonDisconnected, nil)
	}
}

// resume continues a session. All failures look the same, so that nothing can be learned from them.
func (m *Manager) resume(k *socket, b Backend, f clientFrame) {
	failed := errResumeFailed()
	m.mu.Lock()
	s := m.sessions[f.SessionID]
	m.mu.Unlock()
	if s == nil || s.info.KeyID != 0 && !b.MayUseKeys() || !s.returns(b.Owner(), f.Token) {
		k.fail(failed)
		return
	}
	if p := contain.Do(func() { m.resumeSession(k, b, f, s) }); p != nil {
		m.crash(k, s, "", p)
	}
}

// resumeSession continues s, which is kept for that, and whose token and owner are right.
func (m *Manager) resumeSession(k *socket, b Backend, f clientFrame, s *session) {
	defer s.returned()
	failed := errResumeFailed()
	if _, err := authorizeTarget(k.ctx, b, s.info); err != nil && !isCheckFailure(err) {
		k.fail(failed)
		return
	}
	if s.desktop != nil {
		if err := s.checkCredential(k.ctx, b); err != nil {
			k.fail(m.explain(s.info.ClientID, err))
			return
		}
		if err := s.reconnect(k, b, f); err != nil && k.ctx.Err() == nil {
			k.fail(m.explain(s.info.ClientID, err))
		}
		return
	}
	if !s.resume(k, b, f.Token, f.Received) {
		k.fail(failed)
	}
}

func errResumeFailed() *Error {
	return &Error{CodeResumeFailed, "The session has ended. Connect again to start a new one."}
}

// explain turns any error into one for the browser.
func (m *Manager) explain(clientID string, err error) *Error {
	var known *Error
	if errors.As(err, &known) {
		return known
	}
	m.log.Errorf("client %q: opening a session: %v", clientID, err)
	return errInternal()
}

// reserve takes a place in the limit for one user, also while that user is being asked for a password. A remote
// desktop takes its place in the server's limit only when it is opened (takeDesktop), but it is no use to ask for a
// password before that if there is none.
func (m *Manager) reserve(ctx context.Context, owner Owner, kind string) *Error {
	if isDrive(kind) {
		return m.takeDrive(owner)
	}
	if kind == KindRDP {
		if err := m.takeDesktop(ctx, owner); err != nil {
			return err
		}
		m.leaveDesktop(owner)
	}
	for {
		m.mu.Lock()
		ok := m.perUser[owner] < m.o.MaxPerUser
		if ok {
			m.perUser[owner]++
		}
		m.mu.Unlock()
		if ok {
			return nil
		}
		if !m.makeRoom(ctx, owner, func(s *session) bool { return s.owner == owner }) {
			return &Error{CodeTooManySessions, "You have too many open sessions. Close one, and try again."}
		}
	}
}

func (m *Manager) giveBack(owner Owner, kind string) {
	if isDrive(kind) {
		m.leaveDrive(owner)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.perUser[owner]--; m.perUser[owner] <= 0 {
		delete(m.perUser, owner)
	}
}

// How long a session without a browser keeps its place at least when another one needs it.
const (
	desktopWaits = 30 * time.Second
	// ownDesktopWaits is for the next desktop of the same user, who has probably closed the tab. It is enough for a tab
	// that is only loaded again.
	ownDesktopWaits = 3 * time.Second
	// sessionWaits is for the next session of the same user if it is a terminal, where a program may be running.
	sessionWaits = 30 * time.Second
)

// takeDesktop takes a place in the limits for desktops. One user gets half of them at most, so that nobody can keep
// all others out. When the places are taken, the desktop whose browser has been gone for longest, such as that of a
// closed tab, makes room. If that is about to be possible, this waits for it.
func (m *Manager) takeDesktop(ctx context.Context, owner Owner) *Error {
	for {
		m.mu.Lock()
		var err *Error
		var rival func(Owner) bool // whose end would help
		tenants := 0
		for o, n := range m.desktops {
			if o.Tenant == owner.Tenant {
				tenants += n
			}
		}
		switch {
		case m.desktops[owner] >= (m.o.MaxDesktops+1)/2:
			err = &Error{CodeTooManySessions, "You have too many open remote desktops. Close one, and try again."}
			rival = func(o Owner) bool { return o == owner }
		case m.o.MaxDesktopsPerTenant > 0 && tenants >= m.o.MaxDesktopsPerTenant:
			err = &Error{CodeServerBusy, "Your organization has as many remote desktops open as it can have at once. Try again later."}
			rival = func(o Owner) bool { return o.Tenant == owner.Tenant }
		case m.openDesktops >= m.o.MaxDesktops:
			err = &Error{CodeServerBusy, "The server is busy: it has as many remote desktops open as it can serve. Try again later."}
			rival = func(Owner) bool { return true }
		default:
			m.desktops[owner]++
			m.openDesktops++
		}
		m.mu.Unlock()
		if err == nil || !m.makeRoom(ctx, owner, func(s *session) bool { return s.desktop != nil && rival(s.owner) }) {
			return err
		}
	}
}

func (m *Manager) leaveDesktop(owner Owner) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.openDesktops--
	if m.desktops[owner]--; m.desktops[owner] <= 0 {
		delete(m.desktops, owner)
	}
}

// makeRoom ends the session among those that would help whose browser has been gone for longest, if it may be ended for
// the sake of owner. It waits for that for a moment, if needed. It returns false if there is none.
func (m *Manager) makeRoom(ctx context.Context, owner Owner, helps func(*session) bool) bool {
	sessions := m.those(helps)
	now := time.Now()
	var first *session
	var since, next time.Time
	for _, s := range sessions {
		at, gone, ok := s.canMakeRoom(owner)
		switch {
		case !ok:
		case at.After(now):
			if next.IsZero() || at.Before(next) {
				next = at
			}
		case first == nil || gone.Before(since):
			first, since = s, gone
		}
	}
	if first != nil {
		first.endIf(func() bool { // it may have come back just now
			at, ok := first.abandoned(owner)
			return ok && !at.After(now)
		}, ReasonDisconnected, nil)
		return true
	}
	wait := next.Sub(now)
	if next.IsZero() || wait > ownDesktopWaits {
		return false
	}
	select {
	case <-time.After(wait + time.Millisecond):
		return true
	case <-ctx.Done():
		return false
	}
}

// those returns the sessions that fit.
func (m *Manager) those(fit func(*session) bool) (sessions []*session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if fit(s) {
			sessions = append(sessions, s)
		}
	}
	return sessions
}

func (m *Manager) add(s *session) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return false
	}
	m.sessions[s.info.SessionID] = s
	if s.drive != nil {
		s.drive.counted = true
		m.savingFiles.Add(1)
	}
	return true
}

func (m *Manager) forget(s *session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, s.info.SessionID)
}

// Close ends every session with server_stopping, and refuses new ones. It also closes the Guacd. It returns when all have
// ended, or after a few seconds.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	sessions := make([]*session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	sockets := make([]*socket, 0, len(m.sockets))
	for k := range m.sockets {
		sockets = append(sockets, k)
	}
	m.mu.Unlock()

	if m.o.Guacd != nil {
		m.o.Guacd.Close() // first: no instance has to be restarted for the desktops that end now
	}
	for _, s := range sessions {
		s.end(ReasonServerStopping, nil)
	}
	for _, k := range sockets {
		k.finish(newExit(ReasonServerStopping, nil))
	}
	saved := make(chan struct{})
	go func() {
		m.savingFiles.Wait()
		close(saved)
	}()
	select {
	case <-saved:
	case <-time.After(driveGrace):
	}
	m.cancel()

	over := make(chan struct{})
	go func() {
		m.work.Wait()
		close(over)
	}()
	select {
	case <-over:
		return
	case <-time.After(closeGrace):
	}
	for _, k := range sockets {
		k.kill()
	}
	select {
	case <-over:
	case <-time.After(closeLimit - closeGrace):
		m.log.Errorf("some sessions did not end in time")
	}
}
