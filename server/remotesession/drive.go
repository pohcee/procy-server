package remotesession

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/contain"
	"github.com/pohcee/procy-server/server/drives"
	"github.com/pohcee/procy-server/share/tenant"
)

// Drives. A program on somebody's computer signs in as a browser does for a terminal, and then sends the requests of
// package drives in binary frames. A drive ends with its websocket: the program opens another one, and nothing has to be
// kept for it here.

const (
	// A drive has nobody who looks at it, so a device that is gone is noticed by asking it.
	// changesEvery and changesAtOnce say when changes go to the audit log: one entry for a folder of small files.
	changesEvery  = 10 * time.Second
	changesAtOnce = 100
	// driveGrace is how long Close waits for files that have arrived to be saved, before it cuts the connections.
	driveGrace = 2 * time.Second

	maxShare     = 80 // as Windows
	maxDrivePath = 4 << 10
	maxDriveText = 64
)

// DriveOptions say which folder a drive shows, and for whom.
type DriveOptions struct {
	Share     string `json:"share"` // smb only
	Path      string `json:"path"`  // sftp: absolute, or "" for the home folder; smb: in the share
	ReadOnly  bool   `json:"read_only"`
	Computer  string `json:"computer"`
	MountedAs string `json:"mounted_as"`
	App       string `json:"app"`
}

// DriveInfo describes a drive. The numbers are those of the moment it was asked for.
type DriveInfo struct {
	DriveOptions
	Encrypted    bool // the device can't read what passes through it
	BytesRead    int64
	BytesWritten int64
	UnsavedFiles int // as the computer says
	UnsavedBytes int64
}

// Refused is the error of Options.OpenSMB for a sign-in that wasn't accepted. Said is the reason, if there is one.
type Refused struct{ Said string }

func (r *Refused) Error() string { return "sign-in refused: " + r.Said }

func isDrive(kind string) bool { return kind == KindSFTP || kind == KindSMB }

// usesSSH is true for the kinds that sign in to an SSH server.
func usesSSH(kind string) bool { return kind == KindSSH || kind == KindSFTP }

func defaultPort(kind string) int {
	switch kind {
	case KindRDP:
		return 3389
	case KindSMB:
		return 445
	}
	return 22
}

// server is how messages name what answers.
func serverName(kind string) string {
	switch kind {
	case KindRDP:
		return "The remote desktop at "
	case KindSMB:
		return "The file server at "
	}
	return "The SSH server at "
}

func errDrivesUnavailable() *Error {
	return &Error{CodeDrivesUnavailable, "This server doesn't offer drives."}
}

// clean checks the options, and makes the texts fit for a list.
func (o *DriveOptions) clean(kind string) error {
	bad := func(m string) error { return &Error{CodeBadRequest, m} }
	if len(o.Path) > maxDrivePath || !utf8.ValidString(o.Path) || strings.ContainsRune(o.Path, 0) {
		return bad("The folder isn't valid.")
	}
	if kind == KindSMB {
		o.Path = strings.Trim(strings.ReplaceAll(o.Path, `\`, "/"), "/")
		if drives.CheckPath(o.Path) != nil {
			return bad("The folder isn't valid.")
		}
		if o.Share == "" {
			return bad("The name of the share is missing.")
		}
		if len(o.Share) > maxShare || !utf8.ValidString(o.Share) || plainText(o.Share) != o.Share || strings.ContainsAny(o.Share, `\/:*?"<>|`) {
			return bad("The name of the share isn't valid.")
		}
	} else if o.Share != "" {
		return bad("A share is only for drives over SMB.")
	}
	for _, text := range []*string{&o.Computer, &o.MountedAs, &o.App} {
		s := []rune(strings.ReplaceAll(plainText(*text), "\n", " "))
		*text = string(s[:min(len(s), maxDriveText)])
	}
	return nil
}

// drive is the part of a session that only drives have.
type drive struct {
	options DriveOptions
	storage drives.Storage
	socket  *socket // the only one
	hangUp  func()  // ends the connection to the device
	counted bool    // in savingFiles
	in      chan []byte
	stats   drives.Stats

	unsavedFiles atomic.Int64
	unsavedBytes atomic.Int64

	mu      sync.Mutex
	changes []drives.Change
	many    chan struct{} // there are enough of them
}

func isKind(kind string) bool { return usesSSH(kind) || kind == KindRDP || kind == KindSMB }

func (f *flow) checkDrive() error {
	if f.open.Kind == KindSFTP && f.m.o.OpenSFTP == nil || f.open.Kind == KindSMB && f.m.o.OpenSMB == nil {
		return errDrivesUnavailable()
	}
	o := DriveOptions{}
	if f.open.Drive != nil {
		o = *f.open.Drive
	}
	f.open.Drive = &o
	return o.clean(f.open.Kind)
}

// openSFTP is shell for a drive.
func (f *flow) openSFTP(ctx context.Context, a *attempt, client *ssh.Client, si SignIn) (*session, error) {
	st, err := f.m.o.OpenSFTP(ctx, client, f.open.Drive.Path, a.crash)
	if err != nil {
		return nil, err
	}
	return f.newDrive(st, si), nil
}

// openSMB signs in once.
func (f *flow) openSMB(si SignIn) (s *session, err error) {
	if si.Password == "" {
		return nil, errRefused // it would be a guest
	}
	f.k.send(statusFrame{Type: "status", Stage: stageConnecting})
	ctx, cancel := context.WithCancel(f.m.ctxFor(f.b))
	unlink := context.AfterFunc(f.k.ctx, cancel)
	opened := false
	defer func() {
		if !opened {
			unlink()
			cancel()
		}
	}()
	dog := newWatchdog(handshakeTimeout, cancel)
	defer dog.stop()

	at := f.target.String()
	// The stream is used by goroutines of the smb package.
	holder := &attempt{flow: f, target: at}
	stream, err := f.b.Dial(ctx, f.open.ClientID, KindSMB, f.target)
	var st drives.Storage
	if err == nil {
		conn := newStreamConn(guardedStream{stream, holder.crash})
		holder.conn = conn
		context.AfterFunc(ctx, func() { _ = conn.Close() })
		f.k.send(statusFrame{Type: "status", Stage: stageSigningIn})
		st, err = f.m.o.OpenSMB(ctx, conn, f.target.Host, *f.open.Drive, si)
	}
	inTime := dog.stop()
	var known *Error
	var refused *Refused
	switch {
	case f.k.ctx.Err() != nil:
		return nil, f.k.ctx.Err()
	case holder.hasCrashed() != nil:
		return nil, holder.hasCrashed()
	case !inTime:
		return nil, &Error{CodeTargetUnreachable, "The file server at " + at + " did not answer in time."}
	case errors.As(err, &refused):
		f.said = refused.Said
		return nil, errRefused
	case errors.As(err, &known):
		return nil, known
	case err != nil:
		f.m.log.Infof("client %q: opening a share at %s: %v", f.open.ClientID, at, err)
		return nil, &Error{CodeTargetUnreachable, "What answers at " + at + " is not a file server that Procy can use (SMB 2 or 3), " +
			"or it closed the connection."}
	}
	s = f.newDrive(st, si)
	holder.hand(s)
	if !unlink() {
		return nil, context.Canceled
	}
	s.conn, s.ctx, s.drive.hangUp = holder.conn, ctx, cancel
	f.made, opened = s, true
	return s, nil
}

func (f *flow) newDrive(st drives.Storage, si SignIn) *session {
	o := *f.open.Drive
	o.ReadOnly = o.ReadOnly || si.ReadOnly
	info := Info{
		SessionID: randomText(sessionIDBytes), ClientID: f.open.ClientID, Kind: f.open.Kind, Target: f.target,
		Username: si.Username, CredentialID: si.CredentialID, CredentialLabel: si.Label, StartedAt: time.Now(),
		Drive: &DriveInfo{DriveOptions: o, Encrypted: st.Encrypted()},
	}
	if si.Key != nil {
		info.KeyID, info.KeyName, info.KeyFingerprint = si.Key.ID, si.Key.Name, ssh.FingerprintSHA256(si.Key.Public)
	}
	s := newSession(f.m, f.b, info, size{})
	s.drive = &drive{options: o, storage: st, socket: f.k, in: make(chan []byte), many: make(chan struct{}, 1)}
	return s
}

// driveError explains why a folder couldn't be opened after signing in.
func driveError(err error) *Error {
	var known *Error
	var of *drives.Error
	switch {
	case errors.As(err, &known):
		return known
	case !errors.As(err, &of):
		return nil
	case of.Code == drives.CodeNotFound, of.Code == drives.CodeNotDir:
		return &Error{CodePathNotFound, "There is no such folder on the device, or the account can't see it."}
	}
	return &Error{CodePathNotFound, "The folder can't be opened: " + of.Message}
}

// driveFrame is what ready says about a drive.
type driveFrame struct {
	drives.Limits
	ID            string `json:"id"`
	ReadOnly      bool   `json:"read_only"`
	Encrypted     bool   `json:"encrypted"`
	CaseSensitive bool   `json:"case_sensitive"`
}

func (s *session) driveFrame() *driveFrame {
	if s.drive == nil {
		return nil
	}
	return &driveFrame{
		Limits: drives.TheLimits(), ID: s.info.SessionID, ReadOnly: s.drive.options.ReadOnly,
		Encrypted: s.info.Drive.Encrypted, CaseSensitive: s.drive.storage.CaseSensitive(),
	}
}

// discard is for a drive that never ran.
func (d *drive) discard() {
	defer d.hangUp()
	_ = d.storage.Close()
}

// driveConn is the websocket as package drives sees it.
type driveConn struct {
	s   *session
	k   *socket
	ctx context.Context
}

func (c driveConn) Read() ([]byte, error) {
	select {
	case p := <-c.s.drive.in:
		return p, nil
	case <-c.ctx.Done():
		return nil, io.EOF
	}
}

func (c driveConn) Write(p []byte) error {
	if !c.k.write(websocket.BinaryMessage, p) {
		return errEnded
	}
	return nil
}

// driveInput passes on a binary frame. Package drives takes it at once.
func (s *session) driveInput(p []byte) {
	select {
	case s.drive.in <- p:
	case <-s.done:
	}
}

// runDrive answers requests until the session ends, and then finishes what must not be broken off. The connection to the
// device lives until then.
func (s *session) runDrive(k *socket) {
	d := s.drive
	defer d.hangUp()
	ctx, cancel := context.WithCancel(tenant.WithID(context.Background(), s.owner.Tenant))
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	go func() {
		select {
		case <-s.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	err := drives.Serve(ctx, driveConn{s, k, ctx}, d.storage, drives.Options{
		ReadOnly: d.options.ReadOnly,
		Stats:    &d.stats,
		Changed:  d.changed,
		Moved:    s.conn.moved.Load,
		Failed: func(op string, err error) {
			s.m.log.Infof("session %s: %s: %v", s.info.SessionID, op, err)
		},
	})
	var crash *drives.CrashError
	switch {
	case errors.As(err, &crash):
		s.crash(crash.Panic)
	case errors.Is(err, drives.ErrProtocol):
		k.fail(errNotUnderstood())
		s.end(ReasonConnectionLost, nil)
	case errors.Is(err, drives.ErrStalled):
		s.end(ReasonDeviceOffline, nil)
	default:
		s.end(ReasonConnectionLost, nil)
	}
}

func (s *session) workOnDrive(work func(func())) {
	over := make(chan struct{})
	work(func() {
		if s.drive.counted {
			defer s.m.savingFiles.Done()
		}
		defer close(over)
		s.runDrive(s.drive.socket)
	})
	work(func() { s.report(over) })
	work(s.watchDevice)
	work(s.keepAlive)
}

func (d *drive) changed(c drives.Change) {
	d.mu.Lock()
	d.changes = append(d.changes, c)
	many := len(d.changes) >= changesAtOnce
	d.mu.Unlock()
	if many {
		signal(d.many)
	}
}

// report passes changes on to the audit log. over is closed after the last one.
func (s *session) report(over <-chan struct{}) {
	ticker := time.NewTicker(changesEvery)
	defer ticker.Stop()
	for last := false; !last; {
		full := false
		select {
		case <-ticker.C:
		case <-s.drive.many:
			full = true
		case <-over:
			last = true
		}
		s.drive.mu.Lock()
		changes := s.drive.changes
		s.drive.changes = nil
		if full {
			// only whole entries: the rest waits for the ticker, with what follows. A signal that came while the
			// changes were taken finds fewer than changesAtOnce, and makes no entry.
			whole := len(changes) - len(changes)%changesAtOnce
			changes, s.drive.changes = changes[:whole], slices.Clone(changes[whole:])
		}
		s.drive.mu.Unlock()
		if len(changes) == 0 {
			continue
		}
		s.mu.Lock()
		b := s.backend
		s.mu.Unlock()
		for part := range slices.Chunk(changes, changesAtOnce) {
			b.Changed(s.info, part)
		}
	}
}

// watchDevice ends a drive whose device or file server is gone.
func (s *session) watchDevice() {
	select {
	case <-s.conn.gone:
		s.end(ReasonDeviceOffline, nil)
	case <-s.done:
	}
}

// snapshot returns info with the numbers of now.
func (s *session) snapshot() Info {
	info := s.info
	if d := s.drive; d != nil {
		now := *info.Drive
		now.BytesRead, now.BytesWritten = d.stats.Read.Load(), d.stats.Written.Load()
		now.UnsavedFiles, now.UnsavedBytes = int(d.unsavedFiles.Load()), d.unsavedBytes.Load()
		info.Drive = &now
	}
	return info
}

func (s *session) setUnsaved(files int, bytes int64) {
	if s.drive != nil {
		s.drive.unsavedFiles.Store(int64(max(files, 0)))
		s.drive.unsavedBytes.Store(max(bytes, 0))
	}
}

// Drive is an open drive.
type Drive struct {
	Info
	Owner Owner
}

// Drives returns the open drives of an organization, the oldest first; of all of them for "".
func (m *Manager) Drives(id tenant.ID) []Drive {
	var list []Drive
	for _, s := range m.those(func(s *session) bool { return s.drive != nil && (id == "" || s.owner.Tenant == id) }) {
		list = append(list, Drive{s.snapshot(), s.owner})
	}
	slices.SortFunc(list, func(a, b Drive) int {
		return cmp.Or(a.StartedAt.Compare(b.StartedAt), strings.Compare(a.SessionID, b.SessionID))
	})
	return list
}

// EndDrive disconnects a drive. The computer doesn't connect it again by itself. It returns false if there is none.
func (m *Manager) EndDrive(id tenant.ID, sessionID string) bool {
	m.mu.Lock()
	s := m.sessions[sessionID]
	m.mu.Unlock()
	if s == nil || s.drive == nil || s.owner.Tenant != id {
		return false
	}
	s.end(ReasonDisconnected, nil)
	return true
}

// takeDrive takes a place in the limits for drives.
func (m *Manager) takeDrive(owner Owner) *Error {
	m.mu.Lock()
	defer m.mu.Unlock()
	tenants := 0
	for o, n := range m.drives {
		if o.Tenant == owner.Tenant {
			tenants += n
		}
	}
	switch {
	case m.o.MaxDrivesPerTenant > 0 && tenants >= m.o.MaxDrivesPerTenant:
		return &Error{CodeServerBusy, "Your organization has as many drives open as it can have at once. Try again later."}
	case m.drives[owner] >= m.o.MaxDrivesPerUser:
		return &Error{CodeTooManySessions, "You have too many open drives. Disconnect one, and try again."}
	case m.openDrives >= m.o.MaxDrives:
		return &Error{CodeServerBusy, "The server is busy: it has as many drives open as it can serve. Try again later."}
	}
	m.drives[owner]++
	m.openDrives++
	return nil
}

func (m *Manager) leaveDrive(owner Owner) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.openDrives--
	if m.drives[owner]--; m.drives[owner] <= 0 {
		delete(m.drives, owner)
	}
}

// DriveOpeners connect to what drives show.
type DriveOpeners struct {
	// OpenSFTP opens a folder with the account that client is signed in with. crashed is called if something has panicked
	// in a goroutine of the storage.
	OpenSFTP func(ctx context.Context, client *ssh.Client, root string, crashed func(*contain.Panic)) (drives.Storage, error)
	// OpenSMB signs in to a file server and opens a share. It may return a *Refused or an *Error. Both outlive the call,
	// and end with ctx.
	OpenSMB func(ctx context.Context, conn net.Conn, host string, o DriveOptions, si SignIn) (drives.Storage, error)
}
