package remotesession

import (
	"context"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/remotedesktop"
	"github.com/pohcee/procy-server/server/remotedesktop/rdtest"
	"github.com/pohcee/procy-server/server/sessionfiles"
)

// What a panic could take to the log.
const unloggable = "hunter2"

func broken() { panic(unloggable) }

// brokenBackend panics in the methods that are named.
type brokenBackend struct {
	*fakeBackend
	in    atomic.Pointer[string]
	hosts atomic.Int32 // calls of KnownHost
	last  atomic.Pointer[brokenStream]
}

func (b *brokenBackend) breakIn(method string) { b.in.Store(&method) }

func (b *brokenBackend) maybe(method string) {
	if in := b.in.Load(); in != nil && *in == method {
		broken()
	}
}

func (b *brokenBackend) Prepare(ctx context.Context, o Open) (*Plan, error) {
	b.maybe("Prepare")
	return b.fakeBackend.Prepare(ctx, o)
}

func (b *brokenBackend) KnownHost(ctx context.Context, id string, t Target) (string, string, error) {
	if b.hosts.Add(1) > 1 { // the first call isn't from the ssh package
		b.maybe("KnownHost")
	}
	return b.fakeBackend.KnownHost(ctx, id, t)
}

func (b *brokenBackend) Save(ctx context.Context, id, kind string, t Target, used SignIn) error {
	b.maybe("Save")
	return b.fakeBackend.Save(ctx, id, kind, t, used)
}

func (b *brokenBackend) Key(ctx context.Context, id int64) (*Key, error) {
	b.maybe("Key")
	return b.fakeBackend.Key(ctx, id)
}

func (b *brokenBackend) Authorize(ctx context.Context, id string) error {
	b.maybe("Authorize")
	return b.fakeBackend.Authorize(ctx, id)
}

func (b *brokenBackend) Started(i Info) { b.maybe("Started"); b.fakeBackend.Started(i) }
func (b *brokenBackend) Ended(i Info, reason string) {
	b.maybe("Ended")
	b.fakeBackend.Ended(i, reason)
}

func (b *brokenBackend) Dial(ctx context.Context, id, kind string, t Target) (io.ReadWriteCloser, error) {
	b.maybe("Dial")
	c, err := b.fakeBackend.Dial(ctx, id, kind, t)
	stream := &brokenStream{c, b}
	b.last.Store(stream)
	return stream, err
}

type brokenStream struct {
	io.ReadWriteCloser
	b *brokenBackend
}

func (s *brokenStream) Read(p []byte) (int, error) {
	n, err := s.ReadWriteCloser.Read(p)
	s.b.maybe("Read")
	return n, err
}

func (s *brokenStream) Write(p []byte) (int, error) {
	s.b.maybe("Write")
	return s.ReadWriteCloser.Write(p)
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { broken(); return 0, nil }

// requireOnePanic checks what the log says: about this, once, where it was, and nothing of what was typed.
func requireOnePanic(t *testing.T, log, about string) {
	t.Helper()
	require.Equal(t, 1, strings.Count(log, "panic: "), log)
	require.Contains(t, log, about+": panic: ")
	require.Contains(t, log, "server/remotesession")
	require.NotContains(t, log, unloggable)
	require.NotContains(t, log, "right")
}

func (s *setup) logged() string {
	text, err := os.ReadFile(s.log)
	require.NoError(s.t, err)
	return string(text)
}

// othersGoOn checks that only one session has ended, and that nothing of it is left.
func (s *setup) othersGoOn(other *browser) {
	s.t.Helper()
	time.Sleep(time.Minute)
	s.m.mu.Lock()
	assert.Equal(s.t, map[Owner]int{testOwner: 1}, s.m.perUser)
	assert.Len(s.t, s.m.sessions, 1)
	assert.Len(s.t, s.m.sockets, 1)
	s.m.mu.Unlock()
	other.typed("others\r")
	other.expectOutput("<others>")
	p, _ := s.open() // there is room for two
	p.typed("new\r")
	p.expectOutput("<new>")
	p.send(map[string]any{"type": "disconnect"})
	p.expectExit(ReasonDisconnected)
}

func TestPanicEndsOneSession(t *testing.T) {
	for name, c := range map[string]struct {
		do     func(s *setup, b *brokenBackend, sess *session, p *browser)
		noExit bool // the websocket is what broke
		failed bool // the request may still be answered, depending on who is first
	}{
		"checking access": {do: func(_ *setup, b *brokenBackend, _ *session, _ *browser) { b.breakIn("Authorize") }},
		"input": {do: func(_ *setup, _ *brokenBackend, sess *session, p *browser) {
			sess.stdin = brokenWriter{}
			p.typed("secret hunter2\r")
		}},
		"output": {do: func(_ *setup, _ *brokenBackend, sess *session, p *browser) {
			sess.mu.Lock()
			sess.ring.buf = nil
			sess.mu.Unlock()
			p.typed("secret hunter2\r")
		}},
		"reading from the device": {do: func(_ *setup, b *brokenBackend, _ *session, p *browser) {
			b.breakIn("Read")
			p.typed("secret hunter2\r")
		}},
		"writing to the device": {do: func(_ *setup, b *brokenBackend, _ *session, p *browser) {
			b.breakIn("Write")
			p.typed("secret hunter2\r")
		}},
		"reading the websocket": {do: func(_ *setup, _ *brokenBackend, sess *session, p *browser) {
			k := sess.att
			k.mu.Lock()
			k.awaited, k.answer = "auth", make(chan clientFrame)
			close(k.answer)
			k.mu.Unlock()
			p.send(map[string]any{"type": "auth", "password": "hunter2"})
		}},
		"writing the websocket": {noExit: true, do: func(_ *setup, _ *brokenBackend, sess *session, p *browser) {
			sess.mu.Lock()
			sess.ring = nil
			sess.mu.Unlock()
			p.send(map[string]any{"type": "ping"})
		}},
		"adding a key": {do: func(_ *setup, b *brokenBackend, _ *session, p *browser) {
			b.breakIn("Key")
			p.send(map[string]any{"type": "add_key", "key_id": 3})
		}},
		"running a script": {failed: true, do: func(s *setup, _ *brokenBackend, sess *session, p *browser) {
			_, public := newPrivateKey(s.t, "")
			s.addOwnKey(3, "laptop", "", nil, public)
			sess.client = &ssh.Client{}
			p.send(map[string]any{"type": "add_key", "key_id": 3})
		}},
		"a transfer": {do: func(s *setup, _ *brokenBackend, sess *session, _ *browser) {
			s.device.sftp = serveFiles
			ctx, cancel := context.WithCancel(s.t.Context())
			defer cancel()
			a, err := s.m.FilesForTicket(ctx, sess.info.SessionID)
			require.NoError(s.t, err)
			defer a.Done()
			body := &waiting{every: time.Second, stop: make(chan struct{})}
			time.AfterFunc(10*time.Second, cancel)
			id, err := a.PrepareUpload(ctx, sessionfiles.Path(s.t.TempDir()+"/file"), 1<<30, false)
			require.NoError(s.t, err)
			_, err = a.Upload(ctx, id, body, func() { close(body.stop); broken() })
			require.Error(s.t, err)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			run(t, Options{MaxPerUser: 2}, func(s *setup) {
				other, _ := s.open()
				b := &brokenBackend{fakeBackend: s.with(testOwner)}
				p := s.connect(b)
				go p.readLoop()
				p.send(openFrame())
				ready := p.expect("ready")
				p.expectOutput("$ ")
				s.m.mu.Lock()
				sess := s.m.sessions[ready["session_id"].(string)]
				s.m.mu.Unlock()
				c.do(s, b, sess, p)
				if c.failed {
					p.until("exit", func() bool {
						p.frames = slices.DeleteFunc(p.frames, func(f map[string]any) bool { return f["type"] == "key_added" && f["ok"] == false })
						return len(p.frames) > 0
					})
				}
				if c.noExit {
					<-p.over
				} else {
					p.expectExit(ReasonDisconnected)
				}
				ended := s.endings()
				require.Len(t, ended, 1)
				require.Equal(t, ready["session_id"], ended[0].info.SessionID)
				require.Equal(t, ReasonDisconnected, ended[0].reason)
				requireOnePanic(t, s.logged(), "session "+ended[0].info.SessionID)
				s.othersGoOn(other)
			})
		})
	}
}

func TestPanicWhileASessionOpens(t *testing.T) {
	for _, in := range []string{"Prepare", "Dial", "Read", "Write", "KnownHost", "Save", "Started"} {
		t.Run(in, func(t *testing.T) {
			run(t, Options{MaxPerUser: 2}, func(s *setup) {
				other, _ := s.open()
				b := &brokenBackend{fakeBackend: s.with(testOwner)}
				b.breakIn(in)
				b.plan.SignIns = nil
				p := s.connect(b)
				go p.readLoop()
				f := openFrame()
				f["username"], f["password"], f["save"] = "ubuntu", "right", true
				p.send(f)
				p.expectError(CodeInternal)
				log := s.logged()
				about := `client "client-1": opening a session`
				if in == "Save" || in == "Started" {
					about = strings.TrimSuffix(log[strings.LastIndex(log[:strings.Index(log, ": panic: ")], "session "):], "\n")
					about, _, _ = strings.Cut(about, ": panic")
				}
				requireOnePanic(t, log, about)
				s.othersGoOn(other)
			})
		})
	}
}

func TestPanicWhenASessionIsResumed(t *testing.T) {
	run(t, Options{MaxPerUser: 2}, func(s *setup) {
		other, _ := s.open()
		p, ready := s.open()
		p.drop()
		b := &brokenBackend{fakeBackend: s.with(testOwner)}
		b.breakIn("Authorize")
		wrong := resumeFrame(ready, 0)
		wrong["token"] = "x"
		back := s.connect(b)
		go back.readLoop()
		back.send(wrong)
		back.expectError(CodeResumeFailed)
		back = s.connect(b)
		go back.readLoop()
		back.send(resumeFrame(ready, 0))
		back.expectError(CodeInternal)
		requireOnePanic(t, s.logged(), "session "+ready["session_id"].(string))
		s.othersGoOn(other)
	})
}

func TestPanicAtTheEndOfASession(t *testing.T) {
	run(t, Options{MaxPerUser: 2}, func(s *setup) {
		other, _ := s.open()
		b := &brokenBackend{fakeBackend: s.with(testOwner)}
		b.breakIn("Ended")
		p := s.connect(b)
		go p.readLoop()
		p.send(openFrame())
		ready := p.expect("ready")
		p.send(map[string]any{"type": "disconnect"})
		p.expectExit(ReasonDisconnected)
		time.Sleep(time.Second)
		requireOnePanic(t, s.logged(), "session "+ready["session_id"].(string))
		s.othersGoOn(other)
	})
}

// A request that panics is net/http's to recover from. Close must not wait for it.
func TestPanicInARequestForFiles(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		b := &brokenBackend{fakeBackend: s.with(testOwner)}
		p := s.connect(b)
		go p.readLoop()
		p.send(openFrame())
		ready := p.expect("ready")
		b.breakIn("Authorize")
		require.Panics(t, func() { _, _ = s.m.FilesForTicket(s.t.Context(), ready["session_id"].(string)) })
		b.breakIn("")
		start := time.Now()
		s.m.Close()
		require.Less(t, time.Since(start), closeGrace)
	})
}

// makeRoom looks at every session, so one that panics while it holds its lock would stop all.
func TestPanicLeavesNoLock(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		_, ready := s.open()
		sess := s.m.sessions[ready["session_id"].(string)]
		assert.Panics(t, func() { s.m.makeRoom(s.t.Context(), testOwner, func(*session) bool { broken(); return true }) })
		assert.Panics(t, func() { sess.endIf(func() bool { broken(); return true }, ReasonIdle, nil) })
		require.True(t, s.m.mu.TryLock())
		s.m.mu.Unlock()
		require.True(t, sess.mu.TryLock())
		sess.mu.Unlock()
	})
}

func TestPanicEndsOneDesktop(t *testing.T) {
	for name, c := range map[string]struct {
		do func(b *brokenBackend, sess *session, p *browser)
	}{
		"reading from the machine": {func(b *brokenBackend, _ *session, _ *browser) {
			b.breakIn("Read")
			_ = b.last.Load().ReadWriteCloser.(net.Conn).SetReadDeadline(time.Now()) // or it has nothing to read
		}},
		"output": {func(_ *brokenBackend, sess *session, _ *browser) {
			sess.mu.Lock()
			sess.ring.buf = nil
			sess.mu.Unlock()
		}},
		"input": {func(_ *brokenBackend, sess *session, p *browser) {
			sess.stdin = brokenWriter{}
			p.typed("3.key,2.97,1.1;")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			instances, addresses := rdtest.NewInstances(t, 2)
			var config []remotedesktop.Instance
			for _, a := range addresses {
				config = append(config, remotedesktop.Instance{Address: a})
			}
			guacd := remotedesktop.New(remotedesktop.Config{Instances: config, RestartSocket: instances.Socket, BridgeHost: "127.0.0.1"})
			s := newDesktops(t, Options{MaxPerUser: 2, MaxDesktops: 4, Guacd: guacd})
			other, _ := s.open()
			b := &brokenBackend{fakeBackend: &fakeBackend{records: &records{}, owner: testOwner, dial: s.dial, plan: s.backend.plan}}
			p := s.page(b)
			p.send(desktopFrame())
			ready := p.expect("ready")
			p.expectOutput("4.size,1.0,4.1920,4.1080;")
			s.m.mu.Lock()
			sess := s.m.sessions[ready["session_id"].(string)]
			s.m.mu.Unlock()
			require.Len(t, instances.Restarts(), 2)
			c.do(b, sess, p)
			go func() { // pictures
				for {
					for _, a := range addresses {
						_, port, _ := net.SplitHostPort(a)
						if g := instances.Running(port); g != nil {
							g.Send("rect", "0", "1", "2", "3", "4")
						}
					}
					select {
					case <-p.over:
						return
					case <-time.After(50 * time.Millisecond):
					}
				}
			}()
			p.expectExit(ReasonConnectionLost)
			require.Eventually(t, func() bool { return len(b.endings()) == 1 }, 5*time.Second, time.Millisecond)
			assert.Equal(t, ReasonConnectionLost, b.endings()[0].reason)
			log := s.logged()
			require.Equal(t, 1, strings.Count(log, "panic: "), log)
			require.Contains(t, log, "session "+ready["session_id"].(string)+": panic: ")
			require.NotContains(t, log, unloggable)

			require.Eventually(t, func() bool { return len(instances.Restarts()) == 3 }, 5*time.Second, time.Millisecond, "a new guacd")
			s.m.mu.Lock()
			assert.Equal(t, map[Owner]int{testOwner: 1}, s.m.perUser)
			assert.Equal(t, map[Owner]int{testOwner: 1}, s.m.desktops)
			assert.Equal(t, 1, s.m.openDesktops)
			s.m.mu.Unlock()
			s.open()
			other.typed("3.key,2.98,1.1;")
			other.expectOutput("4.rect,")
		})
	}
}

func TestPanicWhileADesktopOpens(t *testing.T) {
	for _, in := range []string{"Dial", "Read", "Write"} {
		t.Run(in, func(t *testing.T) {
			s := newDesktops(t, Options{MaxPerUser: 3})
			other, _ := s.open()
			b := &brokenBackend{fakeBackend: &fakeBackend{records: &records{}, owner: testOwner, dial: s.dial, plan: s.backend.plan}}
			s.guacd.BeforeDial = func(string) { b.breakIn(in) } // after the certificate was read
			p := s.page(b)
			p.send(desktopFrame())
			p.expectError(CodeInternal)
			require.Equal(t, 1, strings.Count(s.logged(), "panic: "), s.logged())
			require.Eventually(t, func() bool {
				s.m.mu.Lock()
				defer s.m.mu.Unlock()
				return s.m.perUser[testOwner] == 1 && s.m.openDesktops == 1 && s.m.desktops[testOwner] == 1
			}, 5*time.Second, time.Millisecond)
			s.guacd.BeforeDial = nil
			s.open()
			other.typed("3.key,2.98,1.1;")
			s.typed("key", "98", "1")

			b = &brokenBackend{fakeBackend: b.fakeBackend}
			b.breakIn(in)
			p = s.page(b)
			p.send(desktopFrame())
			p.expectError(CodeInternal)
		})
	}
}
