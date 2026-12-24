package remotesession

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/drives"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// Most tests run in a synctest bubble: real SSH and websocket connections over memory pipes, and a
// clock that jumps ahead when everything waits. A goroutine that is left over fails the test.

// half is one direction of a pipe, with a limited buffer like a socket's.
type half struct {
	mu         sync.Mutex
	cond       *sync.Cond
	buf        []byte
	closed     bool
	rdl, wdl   time.Time
	rdlT, wdlT *time.Timer
}

func newHalf() *half {
	h := &half{}
	h.cond = sync.NewCond(&h.mu)
	return h
}

const pipeBuffer = 64 << 10

func expired(t time.Time) bool { return !t.IsZero() && !time.Now().Before(t) }

func (h *half) read(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for len(h.buf) == 0 {
		switch {
		case h.closed:
			return 0, io.EOF
		case expired(h.rdl):
			return 0, os.ErrDeadlineExceeded
		}
		h.cond.Wait()
	}
	n := copy(p, h.buf)
	h.buf = h.buf[n:]
	h.cond.Broadcast()
	return n, nil
}

func (h *half) write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	total := 0
	for {
		switch {
		case h.closed:
			return total, net.ErrClosed
		case len(p) == 0:
			return total, nil
		case expired(h.wdl):
			return total, os.ErrDeadlineExceeded
		case len(h.buf) < pipeBuffer:
			n := min(len(p), pipeBuffer-len(h.buf))
			h.buf = append(h.buf, p[:n]...)
			p, total = p[n:], total+n
			h.cond.Broadcast()
		default:
			h.cond.Wait()
		}
	}
}

func (h *half) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	h.cond.Broadcast()
}

func (h *half) setDeadline(which *time.Time, timer **time.Timer, t time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	*which = t
	if *timer != nil {
		(*timer).Stop()
	}
	if !t.IsZero() {
		*timer = time.AfterFunc(time.Until(t), func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.cond.Broadcast()
		})
	}
	h.cond.Broadcast()
}

type pipeEnd struct{ in, out *half }

func pipe() (*pipeEnd, *pipeEnd) {
	a, b := newHalf(), newHalf()
	return &pipeEnd{a, b}, &pipeEnd{b, a}
}

func (p *pipeEnd) Read(b []byte) (int, error)  { return p.in.read(b) }
func (p *pipeEnd) Write(b []byte) (int, error) { return p.out.write(b) }
func (p *pipeEnd) Close() error                { p.in.close(); p.out.close(); return nil }
func (p *pipeEnd) LocalAddr() net.Addr         { return streamAddr{} }
func (p *pipeEnd) RemoteAddr() net.Addr        { return streamAddr{} }
func (p *pipeEnd) SetDeadline(t time.Time) error {
	_ = p.SetReadDeadline(t)
	return p.SetWriteDeadline(t)
}
func (p *pipeEnd) SetReadDeadline(t time.Time) error {
	p.in.setDeadline(&p.in.rdl, &p.in.rdlT, t)
	return nil
}
func (p *pipeEnd) SetWriteDeadline(t time.Time) error {
	p.out.setDeadline(&p.out.wdl, &p.out.wdlT, t)
	return nil
}

// hijacked is just enough of an http.ResponseWriter for the upgrade.
type hijacked struct {
	http.ResponseWriter
	conn net.Conn
}

func (h hijacked) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return h.conn, bufio.NewReadWriter(bufio.NewReader(h.conn), bufio.NewWriter(h.conn)), nil
}

// websocketPair returns the server's and the browser's end.
func websocketPair(t *testing.T) (*websocket.Conn, *websocket.Conn) {
	server, client := pipe()
	upgraded := make(chan *websocket.Conn, 1)
	go func() {
		req, err := http.ReadRequest(bufio.NewReader(server))
		if err != nil {
			close(upgraded)
			return
		}
		conn, _ := (&websocket.Upgrader{}).Upgrade(hijacked{conn: server}, req, nil)
		upgraded <- conn
	}()
	conn, _, err := websocket.NewClient(client, &url.URL{Scheme: "ws", Host: "server"}, nil, 0, 0)
	require.NoError(t, err)
	s := <-upgraded
	require.NotNil(t, s)
	return s, conn
}

// browser is the page's side of the protocol.
type browser struct {
	t    *testing.T
	conn *websocket.Conn
	over chan struct{} // the socket is closed

	mu       sync.Mutex
	frames   []map[string]any
	output   []byte
	received int64
	stopAt   int64 // stops reading there, if not 0
	changed  chan struct{}
	served   chan struct{} // Serve has returned
}

func (b *browser) readLoop() {
	defer close(b.over)
	for {
		if b.full() {
			return
		}
		kind, data, err := b.conn.ReadMessage()
		if err != nil {
			return
		}
		b.mu.Lock()
		if kind == websocket.BinaryMessage {
			b.output = append(b.output, data...)
			b.received += int64(len(data))
		} else {
			var f map[string]any
			_ = json.Unmarshal(data, &f)
			b.frames = append(b.frames, f)
		}
		b.mu.Unlock()
		signal(b.changed)
	}
}

func (b *browser) full() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stopAt > 0 && b.received >= b.stopAt
}

func (b *browser) send(frame any) {
	b.t.Helper()
	require.NoError(b.t, b.conn.WriteJSON(frame))
}

func (b *browser) typed(text string) {
	b.t.Helper()
	require.NoError(b.t, b.conn.WriteMessage(websocket.BinaryMessage, []byte(text)))
}

// until waits for something about the browser's state, for up to an hour of the test's clock.
func (b *browser) until(what string, ok func() bool) {
	b.t.Helper()
	timeout := time.After(waitLimit)
	for {
		b.mu.Lock()
		done := ok()
		b.mu.Unlock()
		if done {
			return
		}
		select {
		case <-b.changed:
		case <-b.over:
			b.mu.Lock()
			defer b.mu.Unlock()
			if !ok() {
				require.FailNow(b.t, "socket closed while waiting for "+what, "frames: %v, output: %.300q", b.frames, b.output)
			}
			return
		case <-timeout:
			b.mu.Lock()
			defer b.mu.Unlock()
			require.FailNow(b.t, "no "+what, "frames: %v, output: %.300q", b.frames, b.output)
		}
	}
}

var waitLimit = time.Hour

// expect returns the next frame, which must be of that type. Status frames and pongs are skipped.
func (b *browser) expect(kind string) map[string]any {
	b.t.Helper()
	var f map[string]any
	b.until(kind, func() bool {
		for len(b.frames) > 0 {
			f = b.frames[0]
			b.frames = b.frames[1:]
			if f["type"] == kind || f["type"] != "status" && f["type"] != "pong" {
				return true
			}
		}
		return false
	})
	require.Equal(b.t, kind, f["type"], "frame: %v", f)
	return f
}

func (b *browser) expectError(code string) map[string]any {
	b.t.Helper()
	f := b.expect("error")
	require.Equal(b.t, code, f["code"], "frame: %v", f)
	require.NotEmpty(b.t, f["message"])
	<-b.over
	return f
}

func (b *browser) expectExit(reason string) map[string]any {
	b.t.Helper()
	f := b.expect("exit")
	require.Equal(b.t, reason, f["reason"])
	<-b.over
	return f
}

// expectOutput waits for text and removes the output up to its end.
func (b *browser) expectOutput(text string) {
	b.t.Helper()
	b.until(fmt.Sprintf("output %q", text), func() bool {
		i := bytes.Index(b.output, []byte(text))
		if i >= 0 {
			b.output = b.output[i+len(text):]
		}
		return i >= 0
	})
}

func (b *browser) count() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.received
}

// drop loses the connection without a word, and waits until the server has noticed.
func (b *browser) drop() {
	_ = b.conn.NetConn().Close()
	<-b.over
	<-b.served
}

// terminal is the server's side of a shell.
type terminal struct {
	ssh.Channel
	term  string
	sizes chan size
	in    *bufio.Reader
}

func (c *terminal) exit(code int) {
	_, _ = c.SendRequest("exit-status", false, []byte{0, 0, 0, byte(code)}) //nolint:gosec // a small number
	_ = c.Close()
}

// line reads up to Enter.
func (c *terminal) line() (string, error) {
	s, err := c.in.ReadString('\r')
	return strings.TrimSuffix(s, "\r"), err
}

// device is an SSH server behind a device.
type device struct {
	config func() *ssh.ServerConfig
	keys   []ssh.Signer
	shell  func(*terminal)
	exec   func(ch ssh.Channel, command string) // nil: the server refuses commands
	mute   bool                                 // it never answers when a second channel is opened
	single bool                                 // one channel per connection only
	sftp   func(ssh.Channel)                    // nil: refused

	mu        sync.Mutex
	passwords []string // all it was ever sent
	users     []string
	conns     []io.Closer
	dials     int
	failed    int // connections that ended without a sign-in
}

func (d *device) note(user, password string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.users = append(d.users, user)
	d.passwords = append(d.passwords, password)
}

func (d *device) seen() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string{}, d.passwords...)
}

func (d *device) dialed() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.dials
}

// closed is how many connections ended without a sign-in.
func (d *device) closed() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.failed
}

// cut breaks all connections.
func (d *device) cut() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.conns {
		_ = c.Close()
	}
}

func (d *device) serve(conn net.Conn) {
	defer conn.Close()
	config := d.config()
	for _, k := range d.keys {
		config.AddHostKey(k)
	}
	c, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		d.mu.Lock()
		d.failed++
		d.mu.Unlock()
		return
	}
	go ssh.DiscardRequests(requests)
	for n := 0; ; n++ {
		open, ok := <-channels
		if !ok {
			break
		}
		if d.mute && n > 0 {
			continue
		}
		if d.single && n > 0 {
			_ = open.Reject(ssh.ResourceShortage, "no more")
			continue
		}
		ch, reqs, err := open.Accept()
		if err != nil {
			return
		}
		go d.session(ch, reqs)
	}
	_ = c.Wait()
}

func (d *device) session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	tty := &terminal{Channel: ch, sizes: make(chan size, 100), in: bufio.NewReader(ch)}
	for r := range reqs {
		switch r.Type {
		case "pty-req":
			n := binary.BigEndian.Uint32(r.Payload)
			tty.term = string(r.Payload[4 : 4+n])
			tty.sizes <- size{int(binary.BigEndian.Uint32(r.Payload[4+n:])), int(binary.BigEndian.Uint32(r.Payload[8+n:]))}
			_ = r.Reply(true, nil)
		case "window-change":
			tty.sizes <- size{int(binary.BigEndian.Uint32(r.Payload)), int(binary.BigEndian.Uint32(r.Payload[4:]))}
		case "shell":
			_ = r.Reply(true, nil)
			go d.shell(tty)
		case "exec":
			_ = r.Reply(d.exec != nil, nil)
			if d.exec != nil {
				go d.exec(ch, string(r.Payload[4:]))
			}
		case "subsystem":
			_ = r.Reply(d.sftp != nil, nil)
			if d.sftp != nil {
				go d.sftp(ch)
			}
		default:
			_ = r.Reply(false, nil)
		}
	}
}

// echoShell prints a prompt, repeats lines, and knows "exit <code>".
func echoShell(c *terminal) {
	_, _ = io.WriteString(c, "$ ")
	for {
		line, err := c.line()
		if err != nil {
			c.exit(0)
			return
		}
		if code, ok := strings.CutPrefix(line, "exit "); ok {
			var n int
			_, _ = fmt.Sscan(code, &n)
			_, _ = io.WriteString(c, "bye")
			c.exit(n)
			return
		}
		_, _ = fmt.Fprintf(c, "<%s>\r\n$ ", line)
	}
}

func newHostKey(t *testing.T) ssh.Signer {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	s, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)
	return s
}

func newECDSAHostKey(t *testing.T) ssh.Signer {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	s, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)
	return s
}

func newPrivateKey(t *testing.T, passphrase string) ([]byte, ssh.PublicKey) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	var block *pem.Block
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(key, "")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(key, "", []byte(passphrase))
	}
	require.NoError(t, err)
	public, err := ssh.NewPublicKey(pub)
	require.NoError(t, err)
	return pem.EncodeToMemory(block), public
}

// acceptPasswords takes the passwords of a map from username to password.
func (d *device) acceptPasswords(accepted map[string]string) func() *ssh.ServerConfig {
	return func() *ssh.ServerConfig {
		return &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			d.note(c.User(), string(p))
			if want, ok := accepted[c.User()]; ok && want == string(p) {
				return nil, nil
			}
			return nil, errors.New("no")
		}}
	}
}

type saved struct{ username, password string }

type ending struct {
	info   Info
	reason string
}

// records is what all backends of a test share.
type records struct {
	mu          sync.Mutex
	ownKeys     map[int64]*ownKey
	loads       []int64
	uses        []string // "key as username"
	logins      []string // "+username" for one that worked, "-username" for one that didn't
	keysAdded   []string
	fingerprint string
	algorithm   string
	replaced    []string // old fingerprints given to TrustHost
	passwordsAt int      // how many the device had when the key was remembered
	saved       []saved
	started     []Info
	ended       []ending
	opens       []Open
	changes     [][]drives.Change
}

type fakeBackend struct {
	*records
	owner  Owner
	device *device
	plan   Plan
	dial   func(context.Context) (io.ReadWriteCloser, error)
	err    error // of Prepare
	script bool  // not signed in, so without personal keys

	recorder    *fakeRecorder // given by Record
	recordErr   error         // of Record
	recordCalls int           // calls of Record

	emu           sync.Mutex
	authorize     error
	ends          time.Time // of an approved access request; zero: none
	targets       []Target  // that AuthorizeTarget was asked about
	recordedKinds []string  // that AuthorizeRecorded was asked about
	trust         error
	saveErr       error
	credErr       error // of CheckCredential
	checked       []SignIn
}

func (b *fakeBackend) Owner() Owner { return b.owner }

func (b *fakeBackend) Prepare(ctx context.Context, o Open) (*Plan, error) {
	if id, err := tenant.FromContext(ctx); err != nil || id != b.owner.Tenant {
		return nil, errors.New("wrong tenant")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.opens = append(b.opens, o)
	if b.err != nil {
		return nil, b.err
	}
	p := b.plan
	p.SignIns = append([]SignIn{}, p.SignIns...)
	if o.Username != "" {
		p.SignIns, p.Explicit = []SignIn{{Username: o.Username, Password: o.Password}}, true
	}
	return &p, nil
}

func (b *fakeBackend) Dial(ctx context.Context, _, _ string, _ Target) (io.ReadWriteCloser, error) {
	if b.dial != nil {
		return b.dial(ctx)
	}
	ours, theirs := pipe()
	b.device.mu.Lock()
	b.device.dials++
	b.device.conns = append(b.device.conns, theirs)
	b.device.mu.Unlock()
	go b.device.serve(theirs)
	return ours, nil
}

func (b *fakeBackend) KnownHost(context.Context, string, Target) (string, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.fingerprint, b.algorithm, nil
}

func (b *fakeBackend) TrustHost(_ context.Context, _ string, _ Target, key HostKey, old string) error {
	if b.trust != nil {
		return b.trust
	}
	n := 0
	if b.device != nil {
		n = len(b.device.seen())
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if old != b.fingerprint {
		return ErrOtherHostKey
	}
	b.passwordsAt = n
	b.replaced = append(b.replaced, old)
	b.fingerprint, b.algorithm = key.Fingerprint, key.Algorithm
	return nil
}

func (b *fakeBackend) Save(_ context.Context, _, _ string, _ Target, used SignIn) error {
	if b.saveErr != nil {
		return b.saveErr
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.saved = append(b.saved, saved{used.Username, used.Password})
	return nil
}

func (b *fakeBackend) CheckCredential(_ context.Context, _, _ string, _ Target, used SignIn) error {
	b.emu.Lock()
	defer b.emu.Unlock()
	b.checked = append(b.checked, used)
	return b.credErr
}

// ownKey is a personal key as the server stores it.
type ownKey struct {
	Key
	private       []byte
	loadErr, gone error
}

// addOwnKey stores a personal key of the user.
func (s *setup) addOwnKey(id int64, name, passphrase string, private []byte, public ssh.PublicKey) *Key {
	b := s.backend
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ownKeys == nil {
		b.ownKeys = map[int64]*ownKey{}
	}
	b.ownKeys[id] = &ownKey{Key: Key{ID: id, Name: name, Public: public, HasPassphrase: passphrase != ""}, private: private}
	k := b.ownKeys[id].Key
	return &k
}

func (b *fakeBackend) MayUseKeys() bool { return !b.script }

func (b *fakeBackend) Key(_ context.Context, id int64) (*Key, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if k := b.ownKeys[id]; k != nil && !b.script {
		found := k.Key
		return &found, nil
	}
	return nil, &Error{CodeCredentialNotFound, "There is no such key."}
}

func (b *fakeBackend) LoadKey(_ context.Context, id int64) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.loads = append(b.loads, id)
	return b.ownKeys[id].private, b.ownKeys[id].loadErr
}

func (b *fakeBackend) UseKey(_ context.Context, _ string, _ Target, username string, key Key) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.ownKeys[key.ID].gone; err != nil {
		return err
	}
	b.uses = append(b.uses, key.Name+" as "+username)
	return nil
}

func (b *fakeBackend) KeyAdded(i Info, key Key, added bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.keysAdded = append(b.keysAdded, fmt.Sprintf("%s for %s: %v", key.Name, i.Username, added))
}

func (b *fakeBackend) Remember(_ context.Context, _ string, _ Target, username string, works bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.logins = append(b.logins, map[bool]string{true: "+", false: "-"}[works]+username)
}

func (b *fakeBackend) setAuthorize(err error) {
	b.emu.Lock()
	defer b.emu.Unlock()
	b.authorize = err
}

// timedBackend is a TargetAuthorizer: access that ends at ends.
type timedBackend struct{ *fakeBackend }

func (t timedBackend) AuthorizeTarget(ctx context.Context, id string, target Target) (time.Time, error) {
	return t.authorizeTarget(ctx, id, target)
}

func (b *fakeBackend) authorizeTarget(_ context.Context, _ string, t Target) (time.Time, error) {
	b.emu.Lock()
	defer b.emu.Unlock()
	b.targets = append(b.targets, t)
	if b.authorize != nil {
		return time.Time{}, b.authorize
	}
	if !b.ends.IsZero() && !time.Now().Before(b.ends) {
		return time.Time{}, &Error{Code: CodeAccessRequestRequired, Message: "the approval ended"}
	}
	return b.ends, nil
}

func (b *fakeBackend) setEnds(t time.Time) {
	b.emu.Lock()
	defer b.emu.Unlock()
	b.ends = t
}

func (b *fakeBackend) Authorize(context.Context, string) error {
	b.emu.Lock()
	defer b.emu.Unlock()
	return b.authorize
}

func (b *fakeBackend) Record(_ context.Context, _ Info, cols, rows int, _ bool) (Recorder, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordCalls++
	if b.recordErr != nil {
		return nil, b.recordErr
	}
	b.recorder.start(cols, rows)
	return b.recorder, nil
}

func (b *fakeBackend) Started(i Info) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.started = append(b.started, i)
}

func (b *fakeBackend) Ended(i Info, reason string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ended = append(b.ended, ending{i, reason})
}

func (b *fakeBackend) endings() []ending {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]ending{}, b.ended...)
}

func (b *fakeBackend) Changed(_ Info, changes []drives.Change) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.changes = append(b.changes, changes)
}

func (b *fakeBackend) reported() [][]drives.Change {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([][]drives.Change{}, b.changes...)
}

// setup is a manager, a device and a user.
type setup struct {
	t       *testing.T
	m       *Manager
	device  *device
	backend *fakeBackend
	log     string // path
}

var testOwner = Owner{Tenant: "acme", Username: "jane"}

// run runs a test in a bubble, with a device that accepts jane's password "right" as ubuntu.
func run(t *testing.T, o Options, test func(*setup)) {
	logPath := t.TempDir() + "/log"
	keys := []ssh.Signer{newHostKey(t)}
	synctest.Test(t, func(t *testing.T) {
		output := logger.NewLogOutput(logPath)
		require.NoError(t, output.Start())
		defer output.Shutdown()
		o.Log = logger.NewLogger("test", output, logger.LogLevelDebug)
		d := &device{keys: keys, shell: echoShell}
		d.config = d.acceptPasswords(map[string]string{"ubuntu": "right"})
		s := &setup{t: t, m: New(o), device: d, log: logPath, backend: &fakeBackend{
			records: &records{}, owner: testOwner, device: d,
			plan: Plan{SignIns: []SignIn{{CredentialID: 7, Label: "main", Username: "ubuntu", Password: "right"}}, CanSave: true},
		}}
		defer func() {
			s.m.Close()
			require.Empty(t, s.m.perUser)
			require.Empty(t, s.m.drives)
			require.Zero(t, s.m.openDrives)
			require.Empty(t, s.m.sessions)
			require.Empty(t, s.m.sockets)
			// Time stands still when the test returns. Let the device's side end too.
			time.Sleep(10 * time.Minute)
		}()
		test(s)
	})
}

// endings returns the sessions that have ended, also if the browser has only just been told.
func (s *setup) endings() []ending {
	time.Sleep(time.Second)
	return s.backend.endings()
}

// with returns another websocket's backend of the same user.
func (s *setup) with(owner Owner) *fakeBackend {
	return &fakeBackend{records: s.backend.records, owner: owner, device: s.device, plan: s.backend.plan}
}

// connect opens a websocket that the server handles. Nothing is read until read is called.
func (s *setup) connect(b Backend) *browser {
	server, client := websocketPair(s.t)
	page := &browser{t: s.t, conn: client, over: make(chan struct{}), changed: make(chan struct{}, 1), served: make(chan struct{})}
	go func() {
		defer close(page.served)
		s.m.Serve(server, b)
		// Serve leaves nothing open.
		_ = server.Close()
	}()
	return page
}

func (s *setup) page() *browser {
	p := s.connect(s.backend)
	go p.readLoop()
	return p
}

func openFrame() map[string]any {
	return map[string]any{"type": "open", "client_id": "client-1", "kind": "ssh", "cols": 100, "rows": 30}
}

// open returns a page with a shell that has printed its first prompt.
func (s *setup) open() (*browser, map[string]any) {
	s.t.Helper()
	p := s.page()
	p.send(openFrame())
	ready := p.expect("ready")
	p.expectOutput("$ ")
	return p, ready
}

func resumeFrame(ready map[string]any, received int64) map[string]any {
	return map[string]any{"type": "resume", "session_id": ready["session_id"], "token": ready["resume_token"],
		"received": received, "cols": 100, "rows": 30}
}

func (s *setup) resume(ready map[string]any, received int64) (*browser, map[string]any) {
	s.t.Helper()
	p := s.page()
	p.send(resumeFrame(ready, received))
	again := p.expect("ready")
	require.Equal(s.t, true, again["resumed"])
	require.Equal(s.t, ready["session_id"], again["session_id"])
	return p, again
}
