package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pohcee/procy-server/share/direct"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/direct/stunserver"
)

func testHost(t *testing.T) *Host {
	h := NewHost("d", t.TempDir(), slog.New(slog.DiscardHandler))
	h.dir = func(dir string) (string, error) { return dir, nil }
	h.addr = "127.0.0.1:0"
	t.Cleanup(h.Close)
	return h
}

func readProgram(t *testing.T, file string) (p direct.Program) {
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSettingsChangeWhileItRuns(t *testing.T) {
	h := testHost(t)
	if s := h.State(); s.State != introduce.StateOff || !s.Peers {
		t.Fatalf("%+v", s)
	}
	set := introduce.Settings{Target: "127.0.0.1:9001", Keys: map[string]string{"k": key}}
	s := h.Apply(set)
	if s.State != introduce.StateReady || s.Target != set.Target || s.ProgramFile != filepath.Join(h.dataDir, direct.ProgramFile) {
		t.Fatalf("%+v", s)
	}
	p := readProgram(t, s.ProgramFile)
	if p.Target != set.Target || p.Fingerprint != s.Fingerprint || p.Device != "d" {
		t.Fatalf("%+v", p)
	}

	// other keys: the same service, which keeps its browsers
	svc := h.web.svc
	set.Keys = map[string]string{"other": key}
	if h.Apply(set); h.web.svc != svc {
		t.Error("new keys ended the connections")
	}
	peers, _ := h.Peers()

	// another port: the program sees it, and links with other devices stay
	set.Target = "127.0.0.1:9002"
	h.Apply(set)
	if q := readProgram(t, s.ProgramFile); q.Target != set.Target || q.Secret != p.Secret || q.Fingerprint != p.Fingerprint {
		t.Errorf("%+v", q)
	}
	if now, _ := h.Peers(); h.web.svc == svc || now != peers {
		t.Error("what a new target changes")
	}

	// something that can't be used turns browsers off, not other devices
	bad := set
	bad.Target = "192.0.2.1:80"
	if s = h.Apply(bad); s.State != introduce.StateError || !s.Peers || h.web != nil {
		t.Errorf("%+v", s)
	}
	set.Target = ""
	if s = h.Apply(set); s.State != introduce.StateOff {
		t.Errorf("%+v", s)
	}
	_, err := h.Offer(t.Context(), introduce.OfferRequest{})
	if e, ok := err.(*direct.Error); !ok || e.Code != direct.CodeNotSetUp {
		t.Errorf("%v", err)
	}
}

func TestAForwardedPortThatIsTaken(t *testing.T) {
	c, err := net.ListenUDP("udp", nil)
	if err != nil {
		t.Fatal(err)
	}
	port := c.LocalAddr().(*net.UDPAddr).Port
	h := testHost(t)
	set := introduce.Settings{Target: "127.0.0.1:9001", Keys: map[string]string{"k": key}, Forwarded: introduce.Forwarded{UDPPort: port}}
	if s := h.Apply(set); s.State != introduce.StateReady || s.Detail == "" || !s.Peers {
		t.Errorf("%+v", s)
	}
	_ = c.Close()
	if s := h.Apply(set); s.State != introduce.StateReady || s.Detail != "" { // tried again
		t.Errorf("%+v", s)
	}
}

func TestCheck(t *testing.T) {
	h := testHost(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var stun []string
	for range 2 {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		go func() { _ = stunserver.Serve(c) }()
		stun = append(stun, c.LocalAddr().String())
	}
	set := introduce.Settings{Target: l.Addr().String(), Keys: map[string]string{"k": key}, STUN: stun}
	h.Apply(set)
	s := h.Check(t.Context())
	if s.Program == nil || !*s.Program || s.STUN == nil || !*s.STUN || s.SamePort == nil || !*s.SamePort || s.At == nil {
		t.Errorf("%+v", s)
	}
	_ = l.Close()
	silent, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	set.STUN = []string{silent.LocalAddr().String()}
	h.Apply(set)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if s = h.Check(ctx); s.Program == nil || *s.Program || s.STUN == nil || *s.STUN || s.SamePort != nil {
		t.Errorf("%+v", s)
	}
}

func TestChild(t *testing.T) {
	inR, in := io.Pipe()
	out, outW := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- Child(inR, outW, slog.New(slog.DiscardHandler)) }()
	lines := bufio.NewReader(out)
	say := func(v, answer any) {
		b, _ := json.Marshal(v)
		if _, err := in.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
		line, err := lines.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(line, answer); err != nil {
			t.Fatal(err)
		}
	}
	var c Control
	say(Start{Device: "d", DataDir: t.TempDir()}, &c)
	var s introduce.State
	say(introduce.Settings{}, &s)
	if s.State != introduce.StateOff || !s.Peers {
		t.Fatalf("%+v", s)
	}
	for secret, want := range map[string]int{c.Secret: http.StatusOK, "wrong": http.StatusUnauthorized} {
		req, _ := http.NewRequest(http.MethodPost, "http://"+c.Address+"/state", bytes.NewReader(nil))
		req.Header.Set("Authorization", "Bearer "+secret)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%d, not %d", res.StatusCode, want)
		}
	}
	_ = in.Close()
	if err := <-done; err != nil {
		t.Error(err)
	}
	if _, err := net.Dial("tcp", c.Address); err == nil {
		t.Error("it still listens")
	}
}
