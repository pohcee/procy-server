package remotesession

import (
	"context"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/remotedesktop"
	"github.com/pohcee/procy-server/server/remotedesktop/rdtest"
	"github.com/pohcee/procy-server/share/logger"
)

// Desktops need guacd, which connects back over TCP, so these tests run with the real clock.

type desktopSetup struct {
	t       *testing.T
	m       *Manager
	guacd   *rdtest.Guacd
	machine *rdtest.Machine
	backend *fakeBackend
	log     string
}

// newDesktops returns a manager and a machine that accepts the saved password Right-1 of CORP\ann.
func newDesktops(t *testing.T, o Options) *desktopSetup {
	t.Helper()
	logPath := t.TempDir() + "/log"
	output := logger.NewLogOutput(logPath)
	require.NoError(t, output.Start())
	t.Cleanup(output.Shutdown)
	o.Log = logger.NewLogger("test", output, logger.LogLevelDebug)
	s := &desktopSetup{t: t, guacd: rdtest.NewGuacd(t), machine: rdtest.NewMachine(t, "Right-1"), log: logPath}
	if o.Guacd == nil {
		o.Guacd = remotedesktop.New(remotedesktop.Config{Address: s.guacd.Address(), BridgeHost: "127.0.0.1", Log: o.Log})
	}
	s.m = New(o)
	t.Cleanup(func() {
		s.m.Close()
		assert.Empty(t, s.m.perUser)
		assert.Empty(t, s.m.sessions)
		assert.Zero(t, s.m.openDesktops)
		assert.Empty(t, s.m.desktops)
		assert.Eventually(t, func() bool { return s.guacd.Desktops() == 0 }, 5*time.Second, 5*time.Millisecond)
	})
	s.backend = &fakeBackend{
		records: &records{}, owner: testOwner, dial: s.dial,
		plan: Plan{SignIns: []SignIn{s.saved()}, CanSave: true, CanAcceptHostKey: true, RequireNLA: true},
	}
	return s
}

func (s *desktopSetup) saved() SignIn {
	return SignIn{CredentialID: 7, Label: "main", Username: `CORP\ann`, Password: "Right-1", RequireNLA: true}
}

func (s *desktopSetup) dial(ctx context.Context) (io.ReadWriteCloser, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", Target{Port: s.machine.Port()}.String()[1:]))
}

func (s *desktopSetup) page(b Backend) *browser {
	s.t.Helper()
	served := make(chan struct{})
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(served)
		if conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil); err == nil {
			s.m.Serve(conn, b)
		}
	}))
	s.t.Cleanup(web.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(web.URL, "http"), nil)
	require.NoError(s.t, err)
	p := &browser{t: s.t, conn: conn, over: make(chan struct{}), changed: make(chan struct{}, 1), served: served}
	go p.readLoop()
	return p
}

func desktopFrame() map[string]any {
	return map[string]any{"type": "open", "client_id": "client-1", "kind": "rdp", "desktop": map[string]any{
		"width": 1920, "height": 1080, "keyboard": "de-de-qwertz", "timezone": "Europe/Berlin", "quality": "best"}}
}

func (s *desktopSetup) open() (*browser, map[string]any) {
	s.t.Helper()
	p := s.page(s.backend)
	p.send(desktopFrame())
	ready := p.expect("ready")
	p.expectOutput("4.size,1.0,4.1920,4.1080;")
	return p, ready
}

func (s *desktopSetup) resume(ready map[string]any, o map[string]any) *browser {
	s.t.Helper()
	p := s.page(s.backend)
	f := resumeFrame(ready, 0)
	f["desktop"] = o
	p.send(f)
	return p
}

// typed waits until guacd got this instruction.
func (s *desktopSetup) typed(elements ...string) {
	s.t.Helper()
	want := string(rdtest.Instruction(elements...))
	require.Eventually(s.t, func() bool {
		for _, i := range s.guacd.Received() {
			if string(rdtest.Instruction(i...)) == want {
				return true
			}
		}
		return false
	}, 5*time.Second, 5*time.Millisecond, want)
}

func (s *desktopSetup) logged() string {
	text, err := os.ReadFile(s.log)
	require.NoError(s.t, err)
	return string(text)
}

func TestDesktop(t *testing.T) {
	s := newDesktops(t, Options{})
	p, ready := s.open()
	assert.Equal(t, `CORP\ann`, ready["username"])
	assert.Equal(t, "main", ready["credential_label"])
	assert.Equal(t, []string{`CORP\ann Right-1 de-de-qwertz`}, s.machine.Received())
	c := s.guacd.Connects()[0]
	assert.Equal(t, "nla", c["security"])
	assert.Equal(t, s.machine.Fingerprint(), c["cert-fingerprints"])
	assert.Equal(t, s.machine.Fingerprint(), s.backend.fingerprint, "remembered")
	assert.Equal(t, CertificateAlgorithm, s.backend.algorithm)

	p.typed("5.mouse,2.10,2.20,1.1;4.argv,1.0,10.text/plain,8.username;3.key,2.97,1.1;")
	s.typed("key", "97", "1")
	s.typed("mouse", "10", "20", "1")
	for _, i := range s.guacd.Received() {
		assert.NotEqual(t, "argv", i[0])
	}
	p.typed("4.size,4.1601,3.900;")
	s.typed("size", "1600", "900")
	s.guacd.Send("rect", "0", "1", "2", "3", "4")
	p.expectOutput("4.rect,1.0,1.1,1.2,1.3,1.4;")

	p.send(map[string]any{"type": "disconnect"})
	p.expectExit(ReasonDisconnected)
	require.Eventually(t, func() bool { return len(s.backend.endings()) == 1 }, 5*time.Second, time.Millisecond)
	end := s.backend.endings()[0]
	assert.Equal(t, KindRDP, end.info.Kind)
	assert.Equal(t, Target{"127.0.0.1", 3389}, end.info.Target)
	assert.Equal(t, ReasonDisconnected, end.reason)
	assert.NotContains(t, s.logged(), "Right-1")
}

func TestDesktopInputThatIsNone(t *testing.T) {
	s := newDesktops(t, Options{})
	p, _ := s.open()
	p.typed("not an instruction")
	p.expectError(CodeBadRequest)
}

func TestDesktopAsksForSignIn(t *testing.T) {
	s := newDesktops(t, Options{})
	s.backend.plan.SignIns[0].Password = "Old-1"
	p := s.page(s.backend)
	p.send(desktopFrame())
	asked := p.expect("auth_required")
	assert.Equal(t, AskRefused, asked["reason"])
	assert.Equal(t, `CORP\ann`, asked["username"])
	p.send(map[string]any{"type": "auth", "username": "bob", "password": "Wrong-2"})
	assert.Equal(t, "bob", p.expect("auth_required")["username"])
	p.send(map[string]any{"type": "auth", "username": "bob", "password": "Right-1", "save": true})
	p.expect("ready")
	assert.Equal(t, []saved{{"bob", "Right-1"}}, s.backend.saved)
	assert.Equal(t, []string{`CORP\ann Old-1 de-de-qwertz`, `\bob Wrong-2 de-de-qwertz`, `\bob Right-1 de-de-qwertz`}, s.machine.Received())
	log := s.logged()
	for _, secret := range []string{"Old-1", "Wrong-2", "Right-1"} {
		assert.NotContains(t, log, secret)
	}
}

func TestDesktopRefusesThreeTimes(t *testing.T) {
	s := newDesktops(t, Options{})
	s.backend.plan.SignIns = nil
	p := s.page(s.backend)
	p.send(desktopFrame())
	for _, password := range []string{"a", "b", "c"} {
		p.expect("auth_required")
		p.send(map[string]any{"type": "auth", "username": "bob", "password": password})
	}
	p.expectError(CodeSignInFailed)
	assert.Len(t, s.machine.Received(), 3)
}

func TestDesktopWithAnotherCertificate(t *testing.T) {
	s := newDesktops(t, Options{})
	s.backend.fingerprint = "sha256:00:11"

	p := s.page(s.backend)
	p.send(desktopFrame())
	changed := p.expect("host_key_changed")
	assert.Equal(t, "sha256:00:11", changed["old_fingerprint"])
	assert.Equal(t, s.machine.Fingerprint(), changed["new_fingerprint"])
	assert.Equal(t, true, changed["can_accept"])
	assert.Empty(t, s.guacd.Connects(), "guacd isn't asked before the person has answered")
	p.send(map[string]any{"type": "accept_host_key", "fingerprint": "sha256:33"})
	p.expectError(CodeHostKeyRejected)
	assert.Empty(t, s.backend.replaced)

	p = s.page(s.backend)
	p.send(desktopFrame())
	p.expect("host_key_changed")
	p.send(map[string]any{"type": "accept_host_key", "fingerprint": s.machine.Fingerprint()})
	p.expect("ready")
	assert.Equal(t, s.machine.Fingerprint(), s.backend.fingerprint)

	s.backend.plan.CanAcceptHostKey = false
	s.machine.SetCertificate(rdtest.NewCertificate(t, big.NewInt(2)))
	p = s.page(s.backend)
	p.send(desktopFrame())
	assert.Equal(t, false, p.expect("host_key_changed")["can_accept"])
	p.expectError(CodeHostKeyRejected)
	assert.Len(t, s.machine.Received(), 1)
}

// The certificate may change between the check and the sign-in, which is what somebody in the middle would do.
func TestDesktopIsSwappedBeforeTheSignIn(t *testing.T) {
	s := newDesktops(t, Options{})
	s.guacd.BeforeDial = func(string) { s.machine.SetCertificate(rdtest.NewCertificate(t, big.NewInt(3))) }
	p := s.page(s.backend)
	p.send(desktopFrame())
	p.expectError(CodeHostKeyRejected)
	assert.Empty(t, s.machine.Received())
}

func TestDesktopCertificateCannotBeRemembered(t *testing.T) {
	s := newDesktops(t, Options{})
	s.backend.trust = errors.New("the database is gone")
	p := s.page(s.backend)
	p.send(desktopFrame())
	p.expectError(CodeInternal)
	assert.Empty(t, s.guacd.Connects())
}

func TestDesktopWithoutNLA(t *testing.T) {
	s := newDesktops(t, Options{})
	s.machine.OfferNLA(false)
	p := s.page(s.backend)
	p.send(desktopFrame())
	p.expectError(CodeNLARequired)
	assert.Empty(t, s.backend.fingerprint, "not remembered either")

	s.backend.plan.SignIns = nil
	p = s.page(s.backend)
	p.send(desktopFrame())
	p.expectError(CodeNLARequired) // before a person types a password
	assert.Empty(t, s.guacd.Connects())

	easy := s.saved()
	easy.RequireNLA = false
	s.backend.plan.SignIns = []SignIn{s.saved(), easy}
	s.backend.plan.SignIns[0].Password = "Never-sent-1"
	p = s.page(s.backend)
	p.send(desktopFrame())
	p.expect("ready")
	assert.Equal(t, "tls", s.guacd.Connects()[0]["security"])
	assert.Equal(t, []string{`CORP\ann Right-1 de-de-qwertz`}, s.machine.Received())

	s.backend.plan.SignIns = []SignIn{s.saved(), easy}
	s.backend.plan.Explicit = true // the first one is the one to use
	p = s.page(s.backend)
	p.send(desktopFrame())
	p.expectError(CodeNLARequired)

	s.backend.plan = Plan{SignIns: []SignIn{s.saved()}, RequireNLA: false} // the person allowed it, not the credential
	p = s.page(s.backend)
	p.send(desktopFrame())
	assert.Equal(t, `CORP\ann`, p.expect("auth_required")["username"])
	p.send(map[string]any{"type": "auth", "password": "Right-1"})
	p.expect("ready")
	assert.Len(t, s.machine.Received(), 2)
}

// A typed password that is wrong can't be told from a right one without NLA, so saving it comes with a warning.
func TestDesktopSavesWithoutNLA(t *testing.T) {
	s := newDesktops(t, Options{})
	s.machine.OfferNLA(false)
	s.backend.plan.SignIns, s.backend.plan.RequireNLA = nil, false
	p := s.page(s.backend)
	f := desktopFrame()
	f["username"], f["password"], f["save"] = "bob", "Right-1", true
	p.send(f)
	assert.Contains(t, p.expect("ready")["notice"], "wrong")
	assert.Len(t, s.backend.saved, 1)
}

func TestDesktopResumes(t *testing.T) {
	s := newDesktops(t, Options{})
	p, ready := s.open()
	p.typed("3.key,2.97,1.1;")
	s.typed("key", "97", "1")
	p.drop()
	// The machine is left at once, and nothing typed into the old connection gets to the new one.
	require.Eventually(t, func() bool { return s.guacd.Desktops() == 0 }, 5*time.Second, time.Millisecond)
	assert.Empty(t, s.backend.endings())

	p = s.resume(ready, map[string]any{"width": 1000, "height": 700, "keyboard": "fr-fr-azerty"})
	again := p.expect("ready")
	assert.Equal(t, true, again["resumed"])
	assert.Equal(t, again["offset"], again["end"])
	assert.Equal(t, ready["session_id"], again["session_id"])
	assert.NotEqual(t, ready["resume_token"], again["resume_token"])
	p.expectOutput("4.size,1.0,4.1000,3.700;")
	require.Len(t, s.machine.Received(), 2)
	assert.Equal(t, `CORP\ann Right-1 fr-fr-azerty`, s.machine.Received()[1])
	p.typed("3.key,2.98,1.1;")
	s.typed("key", "98", "1")

	// Another page takes over while this one is there, for example to change the size.
	next := s.resume(again, map[string]any{"width": 1200, "height": 800})
	p.expectExit(ReasonTakenOver)
	next.expect("ready")
	next.expectOutput("4.size,1.0,4.1200,3.800;")
	assert.Equal(t, 1, s.guacd.Desktops())
	assert.Len(t, s.backend.started, 1)
	assert.Empty(t, s.backend.endings())

	p = s.resume(map[string]any{"session_id": ready["session_id"], "resume_token": "guess"}, nil)
	p.expectError(CodeResumeFailed)
	assert.Len(t, s.machine.Received(), 3)
}

func TestDesktopCannotResumeNow(t *testing.T) {
	s := newDesktops(t, Options{})
	p, ready := s.open()
	p.drop()
	s.backend.dial = func(context.Context) (io.ReadWriteCloser, error) {
		return nil, &Error{CodeDeviceOffline, "The device is offline."}
	}
	s.resume(ready, nil).expectError(CodeDeviceOffline)
	s.backend.dial = s.dial
	p = s.resume(ready, nil) // the token still works
	ready = p.expect("ready")
	p.drop()

	s.machine.SetPassword("Changed-1")
	s.resume(ready, nil).expectError(CodeSignInFailed)
	require.Eventually(t, func() bool { return len(s.backend.endings()) == 1 }, 5*time.Second, time.Millisecond)
	assert.Equal(t, ReasonConnectionLost, s.backend.endings()[0].reason)
	s.resume(ready, nil).expectError(CodeResumeFailed)
}

func TestDesktopResumesToAnotherMachine(t *testing.T) {
	s := newDesktops(t, Options{})
	p, ready := s.open()
	p.drop()
	s.machine.SetCertificate(rdtest.NewCertificate(t, big.NewInt(2)))
	s.resume(ready, nil).expectError(CodeHostKeyRejected)
	assert.Len(t, s.machine.Received(), 1, "no password for the other one")

	s.backend.fingerprint = ""
	p, ready = s.open()
	p.drop()
	s.machine.OfferNLA(false)
	s.resume(ready, nil).expectError(CodeTargetUnreachable)
	assert.Len(t, s.machine.Received(), 2)
}

func TestDesktopIsNotResumedForLong(t *testing.T) {
	s := newDesktops(t, Options{ResumeFor: 50 * time.Millisecond})
	p, ready := s.open()
	p.drop()
	require.Eventually(t, func() bool { return len(s.backend.endings()) == 1 }, 5*time.Second, time.Millisecond)
	assert.Equal(t, ReasonDisconnected, s.backend.endings()[0].reason)
	s.resume(ready, nil).expectError(CodeResumeFailed)
}

// What a page sends and gets on its own doesn't count as use.
func TestUnusedDesktopEnds(t *testing.T) {
	s := newDesktops(t, Options{IdleAfter: 400 * time.Millisecond})
	p, _ := s.open()
	over := make(chan struct{})
	go func() {
		defer close(over)
		for p.conn.WriteMessage(websocket.BinaryMessage, rdtest.Instruction("sync", "1")) == nil {
			s.guacd.Send("sync", "2", "1")
			time.Sleep(20 * time.Millisecond)
		}
	}()
	p.expectExit(ReasonIdle)
	_ = p.conn.Close()
	<-over
}

func TestDesktopEnds(t *testing.T) {
	for name, c := range map[string]struct {
		instruction []string
		reason      string
	}{
		"signed out": {[]string{"disconnect"}, ReasonExited},
		"logged off": {[]string{"error", "Logged off.", "523"}, ReasonExited},
		"taken":      {[]string{"error", "Disconnected by other connection.", "521"}, ReasonDesktopTaken},
		"broken":     {[]string{"error", "Upstream error.", "515"}, ReasonConnectionLost},
	} {
		t.Run(name, func(t *testing.T) {
			s := newDesktops(t, Options{})
			p, _ := s.open()
			s.guacd.Send(c.instruction...)
			p.expectExit(c.reason)
		})
	}
	t.Run("access lost", func(t *testing.T) {
		s := newDesktops(t, Options{AuthorizeEvery: 10 * time.Millisecond})
		p, _ := s.open()
		s.backend.setAuthorize(errors.New("signed out"))
		p.expectExit(ReasonAccessLost)
	})
	t.Run("server stops", func(t *testing.T) {
		s := newDesktops(t, Options{})
		p, _ := s.open()
		s.m.Close()
		p.expectExit(ReasonServerStopping)
	})
	t.Run("machine goes and guacd doesn't notice", func(t *testing.T) {
		s := newDesktops(t, Options{})
		s.guacd.Deaf.Store(true)
		p, _ := s.open()
		s.machine.Drop()
		p.expectExit(ReasonConnectionLost)
	})
	t.Run("device goes", func(t *testing.T) {
		s := newDesktops(t, Options{})
		var last *brokenConn
		s.backend.dial = func(ctx context.Context) (io.ReadWriteCloser, error) {
			c, err := s.dial(ctx)
			last = &brokenConn{ReadWriteCloser: c}
			return last, err
		}
		p, _ := s.open()
		_ = last.ReadWriteCloser.Close()
		p.expectExit(ReasonDeviceOffline)
	})
}

type brokenConn struct{ io.ReadWriteCloser }

func (c *brokenConn) Read(p []byte) (int, error) {
	n, err := c.ReadWriteCloser.Read(p)
	if err != nil {
		err = errors.New("the device is gone")
	}
	return n, err
}

func TestDesktopLimit(t *testing.T) {
	s := newDesktops(t, Options{MaxDesktops: 1})
	p, ready := s.open()
	p.drop()
	second := &fakeBackend{records: s.backend.records, owner: Owner{testOwner.Tenant, "joe"}, dial: s.dial, plan: s.backend.plan}
	q := s.page(second)
	q.send(desktopFrame())
	q.expectError(CodeServerBusy) // also while the other one may come back

	p = s.resume(ready, nil)
	p.expect("ready")
	p.send(map[string]any{"type": "disconnect"})
	p.expectExit(ReasonDisconnected)
	q = s.page(second)
	q.send(desktopFrame())
	q.expect("ready")
}

// Nobody keeps the others out: with a form that waits, or with more than half of the desktops.
func TestDesktopLimitIsFair(t *testing.T) {
	s := newDesktops(t, Options{MaxDesktops: 3, MaxDesktopsPerTenant: 2})
	asked := s.backend.plan
	asked.SignIns = nil
	for range 4 {
		form := s.page(&fakeBackend{records: s.backend.records, owner: testOwner, dial: s.dial, plan: asked})
		form.send(desktopFrame())
		form.expect("auth_required")
	}
	s.open()
	s.open()
	p := s.page(s.backend)
	p.send(desktopFrame())
	p.expectError(CodeTooManySessions)

	open := func(owner Owner) *browser {
		p := s.page(&fakeBackend{records: s.backend.records, owner: owner, dial: s.dial, plan: s.backend.plan})
		p.send(desktopFrame())
		return p
	}
	open(Owner{testOwner.Tenant, "joe"}).expectError(CodeServerBusy)
	open(Owner{"another", "joe"}).expect("ready")
	open(Owner{"another", "jim"}).expectError(CodeServerBusy)
}

// The connection before may take a while to end. What it still draws isn't for the new picture.
func TestDesktopResumedWhileTheOldOneEnds(t *testing.T) {
	s := newDesktops(t, Options{})
	p, ready := s.open()
	s.guacd.Slow.Store(true)
	p.drop()
	p = s.resume(ready, nil)
	p.expect("ready")
	p.expectOutput("4.size,1.0,")
	time.Sleep(100 * time.Millisecond)
	p.mu.Lock()
	defer p.mu.Unlock()
	assert.NotContains(t, string(p.output), "stale")
}

// The remembered password isn't used for somebody who may not use the credential any more, or after it was changed.
func TestDesktopResumeChecksTheCredential(t *testing.T) {
	s := newDesktops(t, Options{})
	p, ready := s.open()
	p.drop()
	set := func(err error) {
		s.backend.emu.Lock()
		defer s.backend.emu.Unlock()
		s.backend.credErr = err
	}
	set(ErrCheckFailed)
	s.resume(ready, nil).expectError(CodeInternal)
	set(nil)
	p = s.resume(ready, nil)
	ready = p.expect("ready")
	s.backend.emu.Lock()
	assert.Equal(t, []SignIn{s.saved(), s.saved()}, s.backend.checked)
	s.backend.emu.Unlock()

	p.drop()
	before := len(s.machine.Received())
	set(&Error{CodeCredentialNotFound, "gone"})
	s.resume(ready, nil).expectError(CodeCredentialNotFound)
	require.Eventually(t, func() bool { return len(s.backend.endings()) == 1 }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, ReasonAccessLost, s.backend.endings()[0].reason)
	set(nil)
	s.resume(ready, nil).expectError(CodeResumeFailed)
	assert.Len(t, s.machine.Received(), before)

	// A sign-in that was typed has no credential to check.
	s.backend.emu.Lock()
	s.backend.checked = nil
	s.backend.emu.Unlock()
	p = s.page(s.backend)
	f := desktopFrame()
	f["username"], f["password"] = "ann", "Right-1"
	p.send(f)
	ready = p.expect("ready")
	p.drop()
	s.resume(ready, nil).expect("ready")
	s.backend.emu.Lock()
	defer s.backend.emu.Unlock()
	assert.Empty(t, s.backend.checked)
}

// With a guacd for each desktop, a resumed one gets a fresh one too, also when there is no other.
func TestDesktopResumedWithOneInstance(t *testing.T) {
	manager, addresses := rdtest.NewInstances(t, 1)
	g := remotedesktop.New(remotedesktop.Config{Instances: []remotedesktop.Instance{{Address: addresses[0]}},
		RestartSocket: manager.Socket, BridgeHost: "127.0.0.1"})
	t.Cleanup(g.Close)
	s := newDesktops(t, Options{Guacd: g, MaxDesktops: 1})
	p, ready := s.open()
	p.drop()
	p = s.resume(ready, nil)
	p.expect("ready")
	p.expectOutput("4.size,1.0,")
	assert.Len(t, manager.Restarts(), 2)
}

// The instances aren't restarted for a server that stops: the next one does that.
func TestDesktopsEndWithTheServer(t *testing.T) {
	manager, addresses := rdtest.NewInstances(t, 1)
	g := remotedesktop.New(remotedesktop.Config{Instances: []remotedesktop.Instance{{Address: addresses[0]}},
		RestartSocket: manager.Socket, BridgeHost: "127.0.0.1"})
	s := newDesktops(t, Options{Guacd: g, MaxDesktops: 1})
	p, _ := s.open()
	s.m.Close()
	p.expectExit(ReasonServerStopping)
	time.Sleep(100 * time.Millisecond)
	assert.Len(t, manager.Restarts(), 1)
}

func TestSavedWithoutNLA(t *testing.T) {
	s := newDesktops(t, Options{})
	s.machine.OfferNLA(false)
	s.backend.plan.SignIns, s.backend.plan.RequireNLA = nil, false
	p := s.page(s.backend)
	p.send(desktopFrame())
	p.expect("auth_required")
	p.send(map[string]any{"type": "auth", "username": "ann", "password": "Right-1", "save": true})
	assert.Contains(t, p.expect("ready")["notice"], "the one you typed was wrong")
}

// A closed tab doesn't keep others out until nobody can come back to it.
func TestDesktopLimitAndClosedTab(t *testing.T) {
	s := newDesktops(t, Options{MaxDesktops: 1})
	p, ready := s.open()
	p.drop()
	id, _ := ready["session_id"].(string)
	s.m.mu.Lock()
	left := s.m.sessions[id]
	s.m.mu.Unlock()
	require.NotNil(t, left)
	require.Eventually(t, func() bool {
		left.mu.Lock()
		defer left.mu.Unlock()
		if left.att != nil {
			return false
		}
		left.detachedAt = time.Now().Add(-desktopWaits)
		return true
	}, 5*time.Second, 5*time.Millisecond)

	second := &fakeBackend{records: s.backend.records, owner: Owner{testOwner.Tenant, "joe"}, dial: s.dial, plan: s.backend.plan}
	q := s.page(second)
	q.send(desktopFrame())
	q.expect("ready")
	s.resume(ready, nil).expectError(CodeResumeFailed)
}

// Somebody who closes a tab and opens another desktop doesn't wait for long, whichever limit it is.
func TestDesktopMakesRoomForTheNextOfTheSameUser(t *testing.T) {
	joe := Owner{testOwner.Tenant, "joe"}
	for name, c := range map[string]struct {
		o     Options
		other []Owner // who has a desktop open, too
	}{
		"user":         {Options{MaxDesktops: 3}, []Owner{testOwner}},
		"organization": {Options{MaxDesktops: 10, MaxDesktopsPerTenant: 2}, []Owner{testOwner}},
		"server":       {Options{MaxDesktops: 3}, []Owner{{"another", "jim"}, {"a third", "kim"}}},
	} {
		t.Run(name, func(t *testing.T) {
			s := newDesktops(t, c.o)
			open := func(owner Owner) *browser {
				p := s.page(&fakeBackend{records: s.backend.records, owner: owner, dial: s.dial, plan: s.backend.plan})
				p.send(desktopFrame())
				return p
			}
			var stay []*browser
			for _, o := range c.other {
				p := open(o)
				p.expect("ready")
				stay = append(stay, p)
			}
			closed, ready := s.open()
			closed.drop()
			sess := s.m.those(func(sess *session) bool { return sess.info.SessionID == ready["session_id"] })[0]
			require.Eventually(t, func() bool { _, _, ok := sess.canMakeRoom(testOwner); return ok }, 5*time.Second, time.Millisecond)
			if name != "user" {
				open(joe).expectError(CodeServerBusy)
			}
			start := time.Now()
			s.open()
			assert.Less(t, time.Since(start), ownDesktopWaits+2*time.Second)
			s.resume(ready, nil).expectError(CodeResumeFailed)
			for _, p := range stay { // are still there
				p.send(map[string]any{"type": "disconnect"})
				p.expectExit(ReasonDisconnected)
			}
		})
	}
}

// The other tab is only being loaded again, or has just tried to come back.
func TestDesktopThatComesBackKeepsItsPlace(t *testing.T) {
	s := newDesktops(t, Options{MaxDesktops: 3})
	s.open()
	p, ready := s.open()
	p.drop()
	slow := &slowBackend{fakeBackend: s.backend, asked: make(chan struct{}), answer: make(chan struct{})}
	back := s.page(slow)
	back.send(resumeFrame(ready, 0))
	<-slow.asked

	time.Sleep(ownDesktopWaits)
	third := s.page(s.backend)
	third.send(desktopFrame())
	third.expectError(CodeTooManySessions)
	s.backend.emu.Lock()
	s.backend.credErr = errors.New("the database doesn't answer")
	s.backend.emu.Unlock()
	slow.authorizeErr = ErrCheckFailed
	close(slow.answer)
	back.expectError(CodeInternal)
	s.backend.emu.Lock()
	s.backend.credErr = nil
	s.backend.emu.Unlock()

	third = s.page(s.backend) // the page is going to try again
	third.send(desktopFrame())
	third.expectError(CodeTooManySessions)
	s.resume(ready, nil).expect("ready")
}

func TestDesktopWithoutGuacd(t *testing.T) {
	s := newDesktops(t, Options{})
	s.guacd.Stop()
	p := s.page(s.backend)
	p.send(desktopFrame())
	p.expectError(CodeDesktopUnavailable)

	s.m.o.Guacd = nil
	p = s.page(s.backend)
	p.send(desktopFrame())
	p.expectError(CodeDesktopUnavailable)
	assert.Empty(t, s.machine.Received())
}

func TestDesktopIsUnreachable(t *testing.T) {
	s := newDesktops(t, Options{})
	s.machine.OfferNoTLS()
	p := s.page(s.backend)
	p.send(desktopFrame())
	assert.Contains(t, p.expectError(CodeTargetUnreachable)["message"], "old encryption")
	s.backend.dial = func(context.Context) (io.ReadWriteCloser, error) {
		return nil, &Error{CodeTargetUnreachable, "Nothing answers."}
	}
	p = s.page(s.backend)
	p.send(desktopFrame())
	assert.Equal(t, "Nothing answers.", p.expectError(CodeTargetUnreachable)["message"])
}

// A browser that takes nothing holds back the machine, not the server's memory.
func TestSlowBrowserOfDesktop(t *testing.T) {
	s := newDesktops(t, Options{})
	p := s.page(s.backend)
	p.mu.Lock()
	p.stopAt = 1
	p.mu.Unlock()
	p.send(desktopFrame())
	p.expect("ready")
	picture := strings.Repeat("A", 8000)
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		for range 4000 {
			s.guacd.Send("blob", "1", picture)
		}
	}()
	select {
	case <-sent:
		t.Fatal("32 MB were taken in")
	case <-time.After(300 * time.Millisecond):
	}
	p.drop()
	s.guacd.Stop()
	<-sent
}

func TestDesktopHasNoFiles(t *testing.T) {
	s := newDesktops(t, Options{})
	p, ready := s.open()
	assert.NotContains(t, ready, "files_token")
	id := ready["session_id"].(string)
	_, err := s.m.FilesOfOwner(t.Context(), testOwner, id)
	requireNoSession(t, err)
	_, err = s.m.FilesForTicket(t.Context(), id)
	requireNoSession(t, err)
	p.typed("3.key,2.97,1.1;")
	s.typed("key", "97", "1")
}

// Personal SSH keys are for terminals: nothing that a browser sends brings one to a desktop.
func TestDesktopTakesNoSSHKeys(t *testing.T) {
	s := newDesktops(t, Options{})
	private, public := newPrivateKey(t, "")
	s.backend.ownKeys = map[int64]*ownKey{3: {Key: Key{ID: 3, Name: "laptop", Login: "ann", Public: public}, private: private}}

	p, _ := s.open()
	p.send(map[string]any{"type": "add_key", "key_id": 3})
	added := p.expect("key_added")
	assert.Equal(t, false, added["ok"])
	assert.Equal(t, "failed", added["result"])
	assert.Equal(t, "SSH keys can only sign in to an SSH server.", added["message"])
	p.typed("3.key,2.97,1.1;")
	s.typed("key", "97", "1") // it goes on

	s.backend.plan.SignIns = nil
	p = s.page(s.backend)
	p.send(desktopFrame())
	p.expect("auth_required")
	p.send(map[string]any{"type": "auth", "username": "ann", "key_id": 3})
	p.expectError(CodeBadRequest)
	assert.Len(t, s.machine.Received(), 1)
	assert.Empty(t, s.backend.loads)
	assert.Empty(t, s.backend.uses)
}

// What terminals learn for personal keys isn't about the desktop of the same machine: neither who signs in, nor how
// many sign-ins its SSH server has refused.
func TestDesktopSignInIsNotOneOfSSH(t *testing.T) {
	s := newDesktops(t, Options{})
	s.backend.plan.SignIns = nil
	p := s.page(s.backend)
	p.send(desktopFrame())
	for _, password := range []string{"a", "b", "Right-1"} {
		p.expect("auth_required")
		p.send(map[string]any{"type": "auth", "username": "bob", "password": password})
	}
	p.expect("ready")
	assert.Empty(t, s.backend.logins)
	s.m.turns.mu.Lock()
	defer s.m.turns.mu.Unlock()
	assert.Empty(t, s.m.turns.at)
}

// The saved passwords may all be wrong, but the person is still asked, as for a terminal.
func TestDesktopAsksAfterThreeSavedRefusals(t *testing.T) {
	s := newDesktops(t, Options{})
	s.backend.plan.SignIns = []SignIn{{Username: "a", Password: "1"}, {Username: "b", Password: "2"}, {Username: "c", Password: "3"}}
	p := s.page(s.backend)
	p.send(desktopFrame())
	assert.Equal(t, AskRefused, p.expect("auth_required")["reason"])
	p.send(map[string]any{"type": "auth", "username": "bob", "password": "Right-1"})
	p.expect("ready")
}

type meterWriter struct {
	mu   sync.Mutex
	recs []metering.Record
}

func (w *meterWriter) WriteUsage(_ context.Context, recs []metering.Record) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.recs = append(w.recs, recs...)
	return nil
}

// The time a desktop is open counts for its organization, recorded or not.
func TestDesktopTimeIsMetered(t *testing.T) {
	var mu sync.Mutex
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	w := &meterWriter{}
	meter := metering.New(metering.Options{Node: "n", Writer: w, Now: clock})
	s := newDesktops(t, Options{Meter: meter})
	p, _ := s.open()
	mu.Lock()
	now = now.Add(90 * time.Second)
	mu.Unlock()
	p.send(map[string]any{"type": "disconnect"})
	p.expectExit(ReasonDisconnected)
	require.Eventually(t, func() bool {
		s.m.mu.Lock()
		defer s.m.mu.Unlock()
		return s.m.openDesktops == 0
	}, 5*time.Second, time.Millisecond)
	require.NoError(t, meter.Close())
	got := map[string]int64{}
	for _, r := range w.recs {
		for _, d := range r.Deltas {
			got[string(r.Tenant)+"/"+string(d.Metric)] += d.Value
		}
	}
	assert.Equal(t, map[string]int64{"acme/desktop_seconds": 90}, got)
}

func TestRecordedDesktopSession(t *testing.T) {
	s := newDesktops(t, Options{})
	s.backend.plan.Record = RecordRequired
	rec := newFakeRecorder()
	s.backend.recorder = rec
	p, ready := s.open()
	assert.Equal(t, RecordRequired, ready["recording"])
	assert.Equal(t, DesktopRecordedNotice, ready["notice"])
	_, sizes, _ := rec.got()
	assert.Equal(t, []size{{1920, 1080}}, sizes, "the size of the screen, before anything is shown")

	p.typed("5.mouse,2.10,2.20,1.0;")
	s.typed("mouse", "10", "20", "0")
	require.Eventually(t, func() bool {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		return len(rec.pointer) == 1 && rec.pointer[0] == size{10, 20}
	}, 5*time.Second, time.Millisecond)
	s.guacd.Send("rect", "0", "1", "2", "3", "4")
	p.expectOutput("4.rect,1.0,1.1,1.2,1.3,1.4;")
	output, _, _ := rec.got()
	assert.Contains(t, string(output), "4.rect,1.0,1.1,1.2,1.3,1.4;", "recorded before it was shown")

	// the websocket comes back: the same recording, with a new screen
	p.drop()
	p = s.resume(ready, map[string]any{"width": 1000, "height": 700})
	p.expect("ready")
	p.expectOutput("4.size,1.0,4.1000,3.700;")
	rec.mu.Lock()
	assert.Equal(t, 1, rec.resets)
	rec.mu.Unlock()
	assert.Equal(t, 1, s.backend.recordCalls, "one recording")

	// the recording fails: what couldn't be recorded isn't shown
	rec.mu.Lock()
	rec.failAt = len(rec.output) + 5
	rec.mu.Unlock()
	s.guacd.Send("rect", "0", "9", "9", "9", "9")
	p.expectExit(ReasonRecordingFailed)
	assert.NotContains(t, string(p.allOutput()), "4.rect,1.0,1.9,1.9,1.9,1.9;")
	require.Eventually(t, func() bool { // the page hears of the end first
		_, _, closed := rec.got()
		return slices.Equal([]string{ReasonRecordingFailed}, closed)
	}, 5*time.Second, time.Millisecond)
}

func TestRequiredDesktopRecordingThatCantStart(t *testing.T) {
	s := newDesktops(t, Options{})
	s.backend.plan.Record = RecordRequired
	s.backend.recorder = newFakeRecorder()
	s.backend.recordErr = &Error{CodeRecordingUnavailable, "The store of recordings can't be written."}
	p := s.page(s.backend)
	p.send(desktopFrame())
	f := p.expectError(CodeRecordingUnavailable)
	assert.Equal(t, "The store of recordings can't be written.", f["message"])
	assert.Empty(t, p.allOutput(), "nothing of the desktop was shown")
	assert.Empty(t, s.backend.started)
	require.Eventually(t, func() bool { return s.guacd.Desktops() == 0 }, 5*time.Second, time.Millisecond, "the machine is left")
}

// Unrecorded desktops are listed apart from terminals, and ended apart: ending terminals leaves them.
func TestEndUnrecordedDesktops(t *testing.T) {
	s := newDesktops(t, Options{})
	p, _ := s.open() // not recorded
	desktops := s.m.Desktops(testOwner.Tenant)
	require.Len(t, desktops, 1)
	assert.False(t, desktops[0].Recorded)
	assert.Equal(t, KindRDP, desktops[0].Kind)
	assert.Empty(t, s.m.Terminals(testOwner.Tenant), "not a terminal")
	assert.Empty(t, s.m.Desktops("other"))
	assert.Zero(t, s.m.EndUnrecorded(testOwner.Tenant, time.Now().Add(time.Hour)), "ending terminals leaves desktops")
	assert.Zero(t, s.m.EndUnrecordedDesktops(testOwner.Tenant, desktops[0].StartedAt), "only those that started before")
	assert.Zero(t, s.m.EndUnrecordedDesktops("other", time.Now().Add(time.Hour)), "only the organization's")
	assert.Equal(t, 1, s.m.EndUnrecordedDesktops(testOwner.Tenant, time.Now().Add(time.Second)))
	p.expectExit(ReasonRecordingRequired)
}

// A recorded desktop isn't ended as unrecorded.
func TestRecordedDesktopIsntEndedAsUnrecorded(t *testing.T) {
	s := newDesktops(t, Options{})
	s.backend.plan.Record = RecordRequired
	s.backend.recorder = newFakeRecorder()
	s.open()
	desktops := s.m.Desktops(testOwner.Tenant)
	require.Len(t, desktops, 1)
	assert.True(t, desktops[0].Recorded)
	assert.Zero(t, s.m.EndUnrecordedDesktops(testOwner.Tenant, time.Now().Add(time.Hour)))
}
