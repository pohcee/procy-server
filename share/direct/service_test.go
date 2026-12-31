package direct

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"github.com/pohcee/procy-server/share/direct/introduce"
)

const testSecret = "0123456789abcdef0123456789abcdef"

// echo is the program on the device: it checks the preamble and sends back what it gets.
func echo(t *testing.T) (addr string, seen chan Preamble) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	seen = make(chan Preamble, 100)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				line, _ := r.ReadBytes('\n')
				var p Preamble
				_ = json.Unmarshal(line, &p)
				seen <- p
				_, _ = io.Copy(c, r)
			}()
		}
	}()
	return l.Addr().String(), seen
}

func newService(t *testing.T, change func(*Config)) *Service {
	t.Helper()
	id, err := NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Identity: id, Target: "127.0.0.1:1", Secret: testSecret}
	if change != nil {
		change(&cfg)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// browser is a small one: what web/ does, for the tests that don't need Chrome.
type browser struct {
	t       *testing.T
	pc      *webrtc.PeerConnection
	offer   string
	control chan message
}

func newBrowser(t *testing.T) *browser {
	t.Helper()
	var se webrtc.SettingEngine
	se.DetachDataChannels() // or what comes before a handler is set would be lost
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	b := &browser{t: t, pc: pc, control: make(chan message, 10)}
	dc, err := pc.CreateDataChannel(ControlLabel, nil)
	if err != nil {
		t.Fatal(err)
	}
	dc.OnOpen(func() {
		go read(dc, func(data []byte, _ bool) {
			var msg message
			_ = json.Unmarshal(data, &msg)
			b.control <- msg
		})
	})
	o, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if err = pc.SetLocalDescription(o); err != nil {
		t.Fatal(err)
	}
	<-gathered
	b.offer = pc.LocalDescription().SDP
	return b
}

func (b *browser) connect(s *Service) string {
	b.t.Helper()
	answers, id, err := s.Answer(context.Background(), "", []string{b.offer})
	if err != nil {
		b.t.Fatal(err)
	}
	if err = b.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answers[0]}); err != nil {
		b.t.Fatal(err)
	}
	if m := b.next(); m.Hello != Version {
		b.t.Fatalf("no hello: %+v", m)
	}
	return id
}

func (b *browser) next() message {
	b.t.Helper()
	select {
	case m := <-b.control:
		return m
	case <-time.After(20 * time.Second):
		b.t.Fatal("nothing on the control channel")
		return message{}
	}
}

func read(dc *webrtc.DataChannel, on func(b []byte, text bool)) {
	raw, err := dc.Detach()
	if err != nil {
		return
	}
	buf := make([]byte, 1<<16)
	for {
		n, text, err := raw.ReadDataChannel(buf)
		if err != nil {
			_ = raw.Close()
			return
		}
		on(buf[:n], text)
	}
}

type testStream struct {
	dc   *webrtc.DataChannel
	mu   sync.Mutex
	got  bytes.Buffer
	msgs chan message
}

func (b *browser) open() *testStream {
	b.t.Helper()
	dc, err := b.pc.CreateDataChannel(StreamLabel, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	s := &testStream{dc: dc, msgs: make(chan message, 1000)}
	open := make(chan struct{})
	dc.OnOpen(func() {
		close(open)
		go read(dc, func(data []byte, text bool) {
			if text {
				var msg message
				_ = json.Unmarshal(data, &msg)
				s.msgs <- msg
				return
			}
			s.mu.Lock()
			s.got.Write(data)
			s.mu.Unlock()
		})
	})
	select {
	case <-open:
	case <-time.After(20 * time.Second):
		b.t.Fatal("the stream didn't open")
	}
	return s
}

func (s *testStream) size() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.got.Len()
}

func (s *testStream) wait(t *testing.T, match func(message) bool) message {
	t.Helper()
	for {
		select {
		case m := <-s.msgs:
			if match(m) {
				return m
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the message didn't come")
		}
	}
}

func TestStream(t *testing.T) {
	addr, seen := echo(t)
	s := newService(t, func(c *Config) { c.Target = addr })
	b := newBrowser(t)
	id := b.connect(s)
	st := b.open()
	st.wait(t, func(m message) bool { return m.More == Window })

	p := <-seen
	want, _ := introduce.OfferFingerprint([]string{b.offer})
	if p.V != Version || p.Secret != testSecret || p.Connection != id || p.Fingerprint != want {
		t.Fatalf("preamble %+v", p)
	}
	data := make([]byte, 300_000)
	_, _ = rand.Read(data)
	for off := 0; off < len(data); off += 30_000 {
		if err := st.dc.Send(data[off : off+30_000]); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if n := st.size(); n != 0 {
		t.Fatalf("%d bytes without credit", n)
	}
	_ = st.dc.SendText(message{More: 100_000}.encode())
	time.Sleep(500 * time.Millisecond)
	if n := st.size(); n != 100_000 {
		t.Fatalf("%d bytes for a credit of 100000", n)
	}
	_ = st.dc.SendText(message{More: 1 << 20}.encode())
	_ = st.dc.SendText(message{End: true}.encode())
	st.wait(t, func(m message) bool { return m.End })
	if !bytes.Equal(st.got.Bytes(), data) {
		t.Fatal("other bytes came back")
	}
	_ = st.dc.Close()

	list := s.Sessions()
	if len(list) != 1 || list[0].ID != id || list[0].Sent != 300_000 || list[0].Received != 300_000 || list[0].Links != 1 {
		t.Fatalf("%+v", list)
	}
	if !s.End(id) || s.End(id) {
		t.Fatal("End")
	}
	if m := b.next(); m.Error != CodeClosed {
		t.Fatalf("%+v", m)
	}
	if list = s.Sessions(); len(list) != 1 || list[0].Ended == nil || list[0].Code != CodeClosed || list[0].Links != 0 {
		t.Fatalf("%+v", list)
	}
}

func TestStreamFailures(t *testing.T) {
	t.Run("nobody listens", func(t *testing.T) {
		b := newBrowser(t)
		b.connect(newService(t, nil))
		b.open().wait(t, func(m message) bool { return m.Error == CodeUnavailable })
	})
	t.Run("more than allowed", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0") // takes nothing
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		b := newBrowser(t)
		b.connect(newService(t, func(c *Config) { c.Target = l.Addr().String() }))
		st := b.open()
		for range 400 {
			_ = st.dc.Send(make([]byte, 32<<10))
		}
		st.wait(t, func(m message) bool { return m.Error == CodeBadRequest })
	})
	t.Run("the program resets", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		go func() {
			if c, err := l.Accept(); err == nil {
				_ = c.(*net.TCPConn).SetLinger(0)
				_ = c.Close()
			}
		}()
		b := newBrowser(t)
		b.connect(newService(t, func(c *Config) { c.Target = l.Addr().String() }))
		st := b.open()
		_ = st.dc.SendText(message{More: 1000}.encode())
		st.wait(t, func(m message) bool { return m.Error == CodeUnavailable })
	})
	t.Run("idle", func(t *testing.T) {
		if testing.Short() {
			t.Skip()
		}
		b := newBrowser(t)
		b.connect(newService(t, func(c *Config) { c.Idle = time.Second }))
		if m := b.next(); m.Error != CodeIdle {
			t.Fatalf("%+v", m)
		}
	})
}

func TestAnswerRefuses(t *testing.T) {
	b := newBrowser(t)
	code := func(s *Service, offers ...string) string {
		_, _, err := s.Answer(context.Background(), "tok", offers)
		var e *Error
		if !errors.As(err, &e) {
			t.Fatalf("%v", err)
		}
		return e.Code
	}
	other := strings.Replace(b.offer, "a=fingerprint:sha-256 ", "a=fingerprint:sha-256 00:", 1)
	s := newService(t, func(c *Config) { c.MaxSessions = 1 })
	for name, offers := range map[string][]string{
		"none": {}, "too many": make([]string, introduce.MaxOffers+1), "no key": {"v=0\r\n"}, "two keys": {b.offer, other},
		"sha-1": {strings.ReplaceAll(b.offer, "sha-256", "sha-1")},
	} {
		if c := code(s, offers...); c != CodeBadRequest {
			t.Errorf("%s: %s", name, c)
		}
	}
	b.connect(s)
	if c := code(s, newBrowser(t).offer); c != CodeBusy {
		t.Errorf("a browser too many: %s", c)
	}
	picky := newService(t, func(c *Config) {
		c.CheckToken = func(token, fp string) error {
			if want, _ := introduce.OfferFingerprint([]string{b.offer}); token != "tok" || fp != want {
				t.Errorf("checked %q %q", token, fp)
			}
			return errors.New("no")
		}
	})
	if c := code(picky, b.offer); c != CodeRefused {
		t.Errorf("a bad token: %s", c)
	}
}

func TestWithoutRelays(t *testing.T) {
	const host, relay = "a=candidate:1 1 udp 1 192.0.2.1 1 typ host\r\n", "a=candidate:2 1 udp 1 192.0.2.2 1 typ relay raddr 0.0.0.0 rport 0\r\n"
	if got := withoutRelays("v=0\r\n" + host + relay); got != "v=0\r\n"+host {
		t.Fatalf("%q", got)
	}
}

func TestConfig(t *testing.T) {
	id, _ := NewIdentity()
	good := Config{Identity: id, Target: "127.0.0.1:80", Secret: testSecret}
	for name, change := range map[string]func(*Config){
		"another host": func(c *Config) { c.Target = "192.0.2.1:80" }, "a name": func(c *Config) { c.Target = "example.com:80" },
		"no port": func(c *Config) { c.Target = "127.0.0.1" }, "short secret": func(c *Config) { c.Secret = "x" },
		"no identity": func(c *Config) { c.Identity = nil }, "a relay": func(c *Config) { c.STUN = []string{"turn:192.0.2.1"} },
	} {
		c := good
		change(&c)
		if _, err := New(c); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	if _, err := New(good); err != nil {
		t.Error(err)
	}
}

func TestIdentityFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "direct.key")
	a, err := LoadOrCreateIdentity(p)
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadOrCreateIdentity(p)
	if err != nil || a.Fingerprint() != b.Fingerprint() || len(a.Fingerprint()) != 95 {
		t.Fatal(a.Fingerprint(), b, err)
	}
	if fi, _ := os.Stat(p); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatal(fi.Mode())
	}
	if err = os.WriteFile(p, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = LoadOrCreateIdentity(p); err == nil {
		t.Fatal("a damaged file was taken")
	}
}

func TestAPI(t *testing.T) {
	addr, _ := echo(t)
	s := newService(t, func(c *Config) { c.Target = addr })
	srv := httptest.NewServer(s.API())
	defer srv.Close()
	do := func(method, path, body string, change func(*http.Request)) (int, map[string]any) {
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+testSecret)
		req.Header.Set("Content-Type", "application/json")
		if change != nil {
			change(req)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out := map[string]any{}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	for name, change := range map[string]func(*http.Request){
		"no secret": func(r *http.Request) { r.Header.Del("Authorization") }, "a web page": func(r *http.Request) { r.Header.Set("Origin", "null") },
		"another host": func(r *http.Request) { r.Host = "example.com" },
	} {
		if st, _ := do("GET", "/v1/identity", "", change); st != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, st)
		}
	}
	if _, m := do("GET", "/v1/identity", "", nil); m["fingerprint"] != s.Fingerprint() {
		t.Error(m)
	}
	b := newBrowser(t)
	body, _ := json.Marshal(introduce.OfferRequest{Offers: []string{b.offer}})
	st, m := do("POST", "/v1/offer", string(body), nil)
	if st != 200 || m["connection"] == "" {
		t.Fatal(st, m)
	}
	if st, _ = do("DELETE", "/v1/connections", "", nil); st != 400 {
		t.Error(st)
	}
	if st, _ = do("DELETE", "/v1/connections/none", "", nil); st != 404 {
		t.Error(st)
	}
	if st, m = do("DELETE", "/v1/connections?all=true", "", nil); st != 200 || m["ended"] != 1.0 {
		t.Error(st, m)
	}
	if st, m = do("POST", "/v1/offer", `{"offers":["x"]}`, nil); st != 400 || m["code"] != CodeBadRequest {
		t.Error(st, m)
	}
}

func TestProgramFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "program.json")
	a, err := WriteProgram(path, "", Program{V: 1, Device: "d", Fingerprint: "AB"})
	if err != nil || len(a.Secret) < MinSecret {
		t.Fatal(a, err)
	}
	b, err := WriteProgram(path, "", Program{V: 1, Device: "e", Fingerprint: "AB"})
	if err != nil || b.Secret != a.Secret {
		t.Fatal(b, err)
	}
	raw, err := os.ReadFile(path)
	var c Program
	if err != nil || json.Unmarshal(raw, &c) != nil || c != b || c.Device != "e" {
		t.Fatal(string(raw), err)
	}
	if fi, _ := os.Stat(path); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatal(fi.Mode())
	}
	if _, err = WriteProgram(path, "no such group here", b); err == nil {
		t.Error("an unknown group was taken")
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Error("files are left", left)
	}
	if err = os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = WriteProgram(path, "", b); err == nil {
		t.Error("a damaged file was replaced")
	}
}
