// Package doors_test runs this tree's rportd with its default [doors] and two rport clients, the entry and the exit,
// with their keys exchanged through `rport --print-device-key`, and checks a door end to end (plan connections step
// 3, task C5): the bytes go through encrypted client to client, the server relays them unread, and the door comes
// back after restarts.
package doors_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/bdd/helpers"
)

const marker = "INVOICE-MARKER"

// site is a pair (rportd and a client that has no door) with an entry and an exit client of this tree.
type site struct {
	*helpers.Pair
	entry, exit *helpers.Client
	listen      string // the entry's LAN address
	target      string // the target behind the exit
}

// door is a door as the API shows it.
type door struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	StatusDetail string `json:"status_detail"`
	Open         int    `json:"open_connections"`
	Today        struct {
		Connections int64 `json:"connections"`
		Bytes       int64 `json:"bytes"`
	} `json:"today"`
}

func entryConf(listen, target, exitKey string) string {
	return fmt.Sprintf(`
[[doors.entry]]
  listen = %q
  target = %q
  exit_key = %q
`, listen, target, exitKey)
}

func exitConf(target, entryKey string) string {
	return fmt.Sprintf(`
[[doors.exit]]
  target = %q
  entry_keys = [%q]
`, target, entryKey)
}

// startSite starts rportd without a [doors] section, an entry and an exit whose configs name each other's key, and an echo target.
// exitExtra, when not empty, replaces the exit's door lines.
func startSite(t *testing.T, exitExtra func(target, entryKey string) string) *site {
	return startSiteTo(t, "", exitExtra)
}

// startSiteTo is startSite with the door's target (host:port); "" makes an echo target.
func startSiteTo(t *testing.T, target string, exitExtra func(target, entryKey string) string) *site {
	return startSiteWith(t, siteOptions{target: target, exitConf: exitExtra})
}

// siteOptions change what startSiteWith starts.
type siteOptions struct {
	target     string                               // the door's target (host:port); "" makes an echo target
	exitConf   func(target, entryKey string) string // replaces the exit's door lines
	serverConf string                               // more rportd.conf sections
	clientConf string                               // more rport.conf sections, for the entry and the exit
	fromServer bool                                 // the clients' files have no door lines: the server sets the door
}

// ownOnly keeps a client to the doors of its own file.
const ownOnly = "\n[doors]\n  from_server = false\n"

func startSiteWith(t *testing.T, o siteOptions) *site {
	root := helpers.FindProjectRoot(t)
	rportd, rport := helpers.Build(t, filepath.Join(root, "cmd/rportd")), helpers.Build(t, filepath.Join(root, "cmd/rport"))
	s := &site{Pair: helpers.StartPairWith(t, rportd, rport, helpers.PairOptions{ServerConf: o.serverConf}),
		target: o.target}
	// the entry listens there only once the door is sent: a port the system could hand out meanwhile may be taken
	// (address_in_use)
	s.listen = "127.0.0.1:" + strconv.Itoa(helpers.FreeFixedPort(t))
	if s.target == "" {
		s.target = "127.0.0.1:" + strconv.Itoa(helpers.EchoServer(t))
	}
	s.entry, s.exit = s.NewClient(rport, "door-entry"), s.NewClient(rport, "door-exit")
	s.entry.Configure("")
	s.exit.Configure("")
	entryKey, exitKey := s.entry.DeviceKey(), s.exit.DeviceKey()
	require.Contains(t, entryKey, "SHA256:")
	if o.fromServer {
		s.entry.Configure(o.clientConf)
		s.exit.Configure(o.clientConf)
	} else {
		s.entry.Configure(ownOnly + entryConf(s.listen, s.target, exitKey) + o.clientConf)
		exitExtra := o.exitConf
		if exitExtra == nil {
			exitExtra = exitConf
		}
		s.exit.Configure(ownOnly + exitExtra(s.target, entryKey) + o.clientConf)
	}
	t.Cleanup(s.logOnFailure)
	s.exit.Start()
	s.entry.Start()
	return s
}

// logOnFailure logs, when the test failed, the doors as the API shows them and the end of the entry's and the exit's
// logs (WaitFor shows only the pair's own client).
func (s *site) logOnFailure() {
	if !s.T.Failed() {
		return
	}
	var list []json.RawMessage
	s.Get("/doors", &list)
	s.T.Logf("doors: %s", list)
	for _, c := range []*helpers.Client{s.entry, s.exit} {
		b, _ := os.ReadFile(c.Log)
		if len(b) > 12000 {
			b = b[len(b)-12000:]
		}
		s.T.Logf("%s log:\n%s", c.ID, b)
	}
}

func (s *site) createDoor() door {
	var d door
	require.Equal(s.T, http.StatusCreated, s.PostJSON("/doors", map[string]any{
		"name": "warehouse to erp", "entry_client_id": s.entry.ID, "listen": s.listen, "sources": []string{"127.0.0.0/8"},
		"exit_client_id": s.exit.ID, "target": s.target,
	}, &d))
	return d
}

func (s *site) door(id string) door {
	var d door
	require.Equal(s.T, http.StatusOK, s.Get("/doors/"+id, &d))
	return d
}

// waitStatus waits until the door's status is want.
func (s *site) waitStatus(id, want string, within time.Duration) door {
	var d door
	seen := ""
	s.WaitFor("door status "+want, within, func() bool {
		d = s.door(id)
		if now := d.Status + " (" + d.StatusDetail + ")"; d.Status != want && now != seen {
			seen = now
			s.T.Logf("door status %s", now)
		}
		return d.Status == want
	})
	return d
}

// waitListening waits until the entry takes connections on the door's address.
func (s *site) waitListening(within time.Duration) {
	s.WaitFor("the entry to listen", within, func() bool {
		c, err := net.DialTimeout("tcp", s.listen, time.Second)
		if err != nil {
			return false
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		if _, err := c.Write([]byte("ping")); err != nil {
			return false
		}
		b := make([]byte, 4)
		_, err = io.ReadFull(c, b)
		return err == nil && string(b) == "ping"
	})
}

func payload(n int) []byte {
	b := bytes.Repeat([]byte("order "), n/6+1)[:n]
	for i := 0; i+len(marker) < n; i += 64 << 10 {
		copy(b[i:], marker)
	}
	return b
}

// echoBothWays sends msg through the door and reads it back, then ends the LAN side's writing and expects the end
// back (half-close both ways).
func echoBothWays(t *testing.T, listen string, msg []byte) {
	t.Helper()
	c, err := net.DialTimeout("tcp", listen, 5*time.Second)
	require.NoError(t, err)
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(60 * time.Second))
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = c.Write(msg)
		_ = c.(*net.TCPConn).CloseWrite()
	}()
	got, err := io.ReadAll(c)
	wg.Wait()
	require.NoError(t, err, "the end of the LAN side came back after the echo")
	require.Equal(t, len(msg), len(got))
	require.True(t, bytes.Equal(msg, got))
}

func TestDoorEndToEnd(t *testing.T) {
	s := startSite(t, nil)
	d := s.createDoor()
	s.waitStatus(d.ID, "listening", 30*time.Second)

	capture := startCapture(t, s.ServerPort)
	lanCapture := startCapture(t, portOf(t, s.listen))
	echoBothWays(t, s.listen, payload(1<<20))
	if capture != nil {
		assert.False(t, capture.has(t, marker), "the marker isn't readable on the server's client port")
		assert.True(t, lanCapture.has(t, marker), "the marker is plain on the LAN port (the check can fail)")
	}

	got := s.waitStatus(d.ID, "listening", 10*time.Second)
	s.WaitFor("today's counts", 10*time.Second, func() bool {
		got = s.door(d.ID)
		return got.Today.Connections >= 1 && got.Today.Bytes > 2<<20
	})

	t.Run("the server's log lacks the marker", func(t *testing.T) {
		b, err := os.ReadFile(s.ServerLog())
		require.NoError(t, err)
		assert.NotContains(t, string(b), marker)
	})

	t.Run("restarting the exit", func(_ *testing.T) {
		s.exit.Restart()
		s.waitListening(10 * time.Second)
	})
	t.Run("restarting the entry", func(_ *testing.T) {
		s.entry.Restart()
		s.waitListening(10 * time.Second)
	})
	t.Run("restarting rportd", func(_ *testing.T) {
		s.RestartServer()
		s.entry.WaitConnected()
		s.exit.WaitConnected()
		s.waitListening(10 * time.Second)
	})
	t.Run("turned off, the entry stops listening", func(t *testing.T) {
		require.Equal(t, http.StatusOK, s.Do(http.MethodPut, "/doors/"+d.ID, jsonBody(map[string]any{
			"name": "warehouse to erp", "entry_client_id": s.entry.ID, "listen": s.listen, "sources": []string{"127.0.0.0/8"},
			"exit_client_id": s.exit.ID, "target": s.target, "enabled": false,
		}), "application/json", nil))
		s.WaitFor("the entry to stop listening", 5*time.Second, func() bool {
			c, err := net.DialTimeout("tcp", s.listen, time.Second)
			if err == nil {
				c.Close()
			}
			return err != nil
		})
	})
}

// A client whose clock is years off works: the keys are pinned, certificate dates don't matter.
func TestDoorWrongClock(t *testing.T) {
	faketime, err := exec.LookPath("faketime")
	if err != nil {
		t.Skip("faketime isn't installed")
	}
	s := startSite(t, nil)
	s.exit.Restart(faketime, "2001-01-01 00:00:00")
	d := s.createDoor()
	s.waitStatus(d.ID, "listening", 30*time.Second)
	echoBothWays(t, s.listen, payload(64<<10))
}

func jsonBody(v any) io.Reader {
	b, _ := json.Marshal(v)
	return bytes.NewReader(b)
}

func portOf(t *testing.T, addr string) int {
	_, p, err := net.SplitHostPort(addr)
	require.NoError(t, err)
	n, err := strconv.Atoi(p)
	require.NoError(t, err)
	return n
}

// An exit that is new but whose config lacks the door: exit_not_configured, and the target is never dialed.
func TestExitNotConfigured(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	var dials atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			dials.Add(1)
			_ = c.Close()
		}
	}()
	s := startSiteTo(t, l.Addr().String(), func(_, entryKey string) string {
		return exitConf("127.0.0.1:1", entryKey) // another target
	})
	d := s.createDoor()
	got := s.waitStatus(d.ID, "exit_not_configured", 30*time.Second)
	t.Log(got.StatusDetail)

	// the entry listens (its config has the door), but the exit refuses: the LAN connection ends, nothing is dialed
	s.WaitFor("the entry to listen", 10*time.Second, func() bool {
		c, err := net.DialTimeout("tcp", s.listen, time.Second)
		if err != nil {
			return false
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		_, _ = c.Write([]byte("hello"))
		_, err = io.ReadAll(c) // ends (EOF or reset) once the exit refused
		var ne net.Error
		return !errors.As(err, &ne) || !ne.Timeout()
	})
	time.Sleep(500 * time.Millisecond)
	assert.Equal(t, int32(0), dials.Load())
	s.WaitFor("the failure in today's counts", 10*time.Second, func() bool {
		var v struct {
			Today struct {
				Failed int64 `json:"failed"`
			} `json:"today"`
		}
		return s.Get("/doors/"+d.ID, &v) == http.StatusOK && v.Today.Failed > 0
	})
}

// Neither client's file says anything about the door: it is made, changed and turned off in Procy only, without a
// restart of a client.
func TestDoorFromServer(t *testing.T) {
	s := startSiteWith(t, siteOptions{fromServer: true})
	s.entry.WaitConnected()
	s.exit.WaitConnected()
	d := s.createDoor()
	s.waitStatus(d.ID, "listening", 30*time.Second)
	capture := startCapture(t, s.ServerPort)
	echoBothWays(t, s.listen, payload(1<<20))
	if capture != nil {
		assert.False(t, capture.has(t, marker), "the marker isn't readable on the server's client port")
	}

	var all struct {
		Devices []struct {
			Role   string `json:"role"`
			Status string `json:"status"`
			From   string `json:"from_server"`
		} `json:"devices"`
	}
	require.Equal(t, http.StatusOK, s.Get("/doors/"+d.ID, &all))
	require.Len(t, all.Devices, 2)
	for _, x := range all.Devices {
		assert.Equal(t, "on", x.From, x.Role)
	}

	put := func(listen, target string, enabled bool) {
		t.Helper()
		require.Equal(t, http.StatusOK, s.Do(http.MethodPut, "/doors/"+d.ID, jsonBody(map[string]any{
			"name": "warehouse to erp", "entry_client_id": s.entry.ID, "listen": listen, "sources": []string{"127.0.0.0/8"},
			"exit_client_id": s.exit.ID, "target": target, "enabled": enabled,
		}), "application/json", nil))
	}
	closed := func(addr string) {
		t.Helper()
		s.WaitFor("the entry to stop listening on "+addr, 10*time.Second, func() bool {
			c, err := net.DialTimeout("tcp", addr, time.Second)
			if err == nil {
				c.Close()
			}
			return err != nil
		})
	}
	old := s.listen
	s.listen = "127.0.0.1:" + strconv.Itoa(helpers.FreeFixedPort(t))
	put(s.listen, "127.0.0.1:"+strconv.Itoa(helpers.EchoServer(t)), true)
	s.waitListening(10 * time.Second)
	closed(old)

	s.entry.Restart()
	s.waitListening(10 * time.Second)
	s.RestartServer()
	s.entry.WaitConnected()
	s.exit.WaitConnected()
	s.waitListening(10 * time.Second)

	put(s.listen, s.target, false)
	closed(s.listen)
}

// The exit's tunnel_allowed applies to a door that the server sets.
func TestDoorFromServerTunnelAllowed(t *testing.T) {
	s := startSiteWith(t, siteOptions{fromServer: true})
	s.exit.Configure("")
	b, err := os.ReadFile(s.exit.Conf)
	require.NoError(t, err)
	b = bytes.Replace(b, []byte("[client]\n"), []byte("[client]\n  tunnel_allowed = ['127.0.0.1:1']\n"), 1)
	require.Contains(t, string(b), "tunnel_allowed")
	require.NoError(t, os.WriteFile(s.exit.Conf, b, 0o600)) //nolint:gosec // the test's own temporary file
	s.exit.Restart()
	d := s.createDoor()
	got := s.waitStatus(d.ID, "exit_not_configured", 30*time.Second)
	assert.Contains(t, got.StatusDetail, "tunnel_allowed")
	s.WaitFor("the entry to listen", 10*time.Second, func() bool {
		c, err := net.DialTimeout("tcp", s.listen, time.Second)
		if err != nil {
			return false
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		_, _ = c.Write([]byte("hello"))
		got, _ := io.ReadAll(c)
		assert.Empty(t, got)
		return true
	})
}
