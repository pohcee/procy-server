package helpers

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// AdminPassword is the API password of the admin user of a Pair.
const AdminPassword = "bdd-admin-password" //nolint:gosec // a test server's password

const pairClientAuth = "bddClient:bdd-client-password"

// Pair is a running rportd and rport, from any binaries (built from this tree, or released ones).
type Pair struct {
	T          *testing.T
	Dir        string
	API        string // http://127.0.0.1:port/api/v1
	ClientLog  string
	ClientData string // the client's data_dir
	OwnPort    int    // the client's own remote on the server
	Echo       int    // the echo target of the client's own remote, and of connections
	TunnelEcho int    // the echo target of API tunnels (one tunnel per target)
	ClientID   string
	ServerPort int // the client listener's port

	rportd, rport string
	server        *proc
	client        *proc
}

// PairOptions add to the configurations of a Pair.
type PairOptions struct {
	// ServerConf is appended to rportd.conf (whole sections, such as [doors]).
	ServerConf string
	// ClientConf, when set, is called after rportd started and before rport starts (the client's data_dir may be
	// filled then, e.g. with its device.key); what it returns is appended to rport.conf.
	ClientConf func(p *Pair) string
}

// StartPair writes configurations with free ports and starts rportd and rport; it returns once the client is
// connected. clientConf is appended to rport.conf (more sections, e.g. [connections]).
func StartPair(t *testing.T, rportd, rport string, clientConf ...string) *Pair {
	o := PairOptions{}
	if len(clientConf) > 0 {
		o.ClientConf = func(*Pair) string { return strings.Join(clientConf, "\n") }
	}
	return StartPairWith(t, rportd, rport, o)
}

// StartPairWith is StartPair with o's additions to the configurations.
func StartPairWith(t *testing.T, rportd, rport string, o PairOptions) *Pair {
	dir := t.TempDir()
	p := &Pair{T: t, Dir: dir, Echo: EchoServer(t), TunnelEcho: EchoServer(t), rportd: rportd, rport: rport}
	srvPort, apiPort := FreePort(t), FreePort(t)
	p.ServerPort = srvPort
	p.OwnPort = FreeFixedPort(t) // rportd listens there only once the client connects
	p.API = fmt.Sprintf("http://127.0.0.1:%d/api/v1", apiPort)
	p.ClientLog = filepath.Join(dir, "client.log")
	p.ClientData = filepath.Join(dir, "client-data")
	tunnelLow := 20000 + srvPort%5000
	write(t, filepath.Join(dir, "rportd.conf"), fmt.Sprintf(`[server]
  address = "127.0.0.1:%d"
  key_seed = "bdd-test-key-seed"
  auth = %q
  data_dir = %q
  used_ports = ['%d-%d', '%d']
%s[logging]
  log_level = "debug"
  log_file = %q
[api]
  address = "127.0.0.1:%d"
  auth = "admin:%s"
  jwt_secret = "bdd-test-jwt-secret-0123456789abcdef"
`, srvPort, pairClientAuth, filepath.Join(dir, "server-data"), tunnelLow, tunnelLow+50, p.OwnPort,
		allowRoot(), p.ServerLog(), apiPort, AdminPassword)+o.ServerConf)
	clientConf := fmt.Sprintf(`[client]
  server = "127.0.0.1:%d"
  auth = %q
  id = "bdd-pair-client"
  name = "bdd-pair-client"
  data_dir = %q
  remotes = ['%d:127.0.0.1:%d']
%s[logging]
  log_level = "debug"
  log_file = %q
[remote-commands]
  enabled = true
[remote-scripts]
  enabled = true
[file-reception]
  enabled = true
`, srvPort, pairClientAuth, p.ClientData, p.OwnPort, p.Echo, allowRoot(), p.ClientLog)

	p.server = startProc(t, rportd, "-c", filepath.Join(dir, "rportd.conf"))
	p.waitForAPI()
	if o.ClientConf != nil {
		clientConf += o.ClientConf(p)
	}
	write(t, filepath.Join(dir, "rport.conf"), clientConf)
	p.client = startProc(t, rport, "-c", filepath.Join(dir, "rport.conf"))
	p.waitForClient()
	return p
}

func (p *Pair) waitForAPI() {
	p.WaitFor("the API", 60*time.Second, func() bool {
		res, err := http.Get(p.API + "/status")
		if err == nil {
			res.Body.Close()
		}
		return err == nil
	})
}

// waitForClient waits until the pair's own client is connected.
func (p *Pair) waitForClient() {
	p.WaitFor("the client", 60*time.Second, func() bool {
		var clients []struct {
			ID              string `json:"id"`
			ConnectionState string `json:"connection_state"`
		}
		if p.Get("/clients?fields[clients]=id,connection_state", &clients) != http.StatusOK {
			return false
		}
		for _, c := range clients {
			if c.ID == "bdd-pair-client" && c.ConnectionState == "connected" {
				p.ClientID = c.ID
				return true
			}
		}
		return false
	})
}

// RestartServer stops rportd and starts it again with the same configuration.
func (p *Pair) RestartServer() {
	p.server.stop()
	p.server = startProc(p.T, p.rportd, "-c", filepath.Join(p.Dir, "rportd.conf"))
	p.waitForAPI()
}

// RestartClient stops the pair's own rport and starts it again; it returns once the client is connected again.
func (p *Pair) RestartClient() {
	p.T.Helper()
	p.client.stop()
	// the server must have seen the old connection end, or waitForClient would see it still connected
	p.WaitFor("the client to be disconnected", 60*time.Second, func() bool {
		var cl struct {
			ConnectionState string `json:"connection_state"`
		}
		return p.Get("/clients/bdd-pair-client?fields[clients]=connection_state", &cl) == http.StatusOK &&
			cl.ConnectionState != "connected"
	})
	p.client = startProc(p.T, p.rport, "-c", filepath.Join(p.Dir, "rport.conf"))
	p.waitForClient()
}

// Client is another rport connected to a Pair's rportd.
type Client struct {
	ID, Dir, Data, Log, Conf, bin string
	p                             *Pair
	proc                          *proc
}

// NewClient prepares another rport (binary bin) as client id, with its own directory, data_dir and log; Configure
// writes its rport.conf, and Start starts it.
func (p *Pair) NewClient(bin, id string) *Client {
	dir := p.T.TempDir()
	c := &Client{ID: id, Dir: dir, Data: filepath.Join(dir, "data"), Log: filepath.Join(dir, "client.log"),
		Conf: filepath.Join(dir, "rport.conf"), bin: bin, p: p}
	require.NoError(p.T, os.MkdirAll(c.Data, 0o700))
	return c
}

// Configure writes the client's rport.conf: its connection to the pair's rportd, and extra.
func (c *Client) Configure(extra string) {
	write(c.p.T, c.Conf, fmt.Sprintf(`[client]
  server = "127.0.0.1:%d"
  auth = %q
  id = %q
  name = %q
  data_dir = %q
%s[logging]
  log_level = "debug"
  log_file = %q
`, c.p.ServerPort, pairClientAuth, c.ID, c.ID, c.Data, allowRoot(), c.Log)+extra)
}

// DeviceKey is the fingerprint of the client's device key, as `rport --print-device-key` prints it (it makes the key
// when there is none). Configure must have run.
func (c *Client) DeviceKey() string {
	out, err := exec.Command(c.bin, "--print-device-key", "-c", c.Conf).CombinedOutput()
	require.NoError(c.p.T, err, string(out))
	return strings.TrimSpace(string(out))
}

// Start starts the client (again) and waits until it is connected.
func (c *Client) Start() { c.StartWith() }

// StartWith is Start with the client run by a command (such as faketime and its arguments).
func (c *Client) StartWith(prefix ...string) {
	args := append(append([]string{}, prefix...), c.bin, "-c", c.Conf)
	c.proc = startProc(c.p.T, args[0], args[1:]...)
	c.WaitConnected()
}

// Stop stops the client.
func (c *Client) Stop() { c.proc.stop() }

// Restart stops the client and starts it again; it returns once the new connection is connected. It waits for the
// server to see the old connection end first: right after the stop the server may still list the client as connected,
// and Start would return before the new process connected (after its random wait of up to 10 s).
func (c *Client) Restart(prefix ...string) {
	c.Stop()
	c.WaitDisconnected()
	c.StartWith(prefix...)
}

// WaitDisconnected waits until the server no longer lists the client as connected.
func (c *Client) WaitDisconnected() {
	c.p.WaitFor("client "+c.ID+" to be disconnected", 60*time.Second, func() bool {
		var cl struct {
			ConnectionState string `json:"connection_state"`
		}
		return c.p.Get("/clients/"+c.ID+"?fields[clients]=connection_state", &cl) == http.StatusOK &&
			cl.ConnectionState != "connected"
	})
}

// WaitConnected waits until the server lists the client as connected.
func (c *Client) WaitConnected() {
	c.p.WaitFor("client "+c.ID, 60*time.Second, func() bool {
		var cl struct {
			ConnectionState string `json:"connection_state"`
		}
		return c.p.Get("/clients/"+c.ID+"?fields[clients]=connection_state", &cl) == http.StatusOK &&
			cl.ConnectionState == "connected"
	})
}

// Logged is how often the client's log has s.
func (c *Client) Logged(s string) int {
	b, _ := os.ReadFile(c.Log)
	return strings.Count(string(b), s)
}

// ServerLog is the path of rportd's log.
func (p *Pair) ServerLog() string { return filepath.Join(p.Dir, "server.log") }

// FreePort is a TCP port of 127.0.0.1 that was free a moment ago.
func FreePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// FreeFixedPort is a TCP port of 127.0.0.1 that was free a moment ago, for another process to listen on later. It is
// outside the ports the system hands out by itself (ephemeral: 32768 and up on Linux, 49152 and up on Windows and
// macOS), the used_ports of a Pair's rportd (20000-25050) and the fixed ports other tests use (11112, 11113, 12345):
// a port of FreePort is in the ephemeral range, and anything that listens on port 0 or connects meanwhile, in this
// test or another program, may get it first.
func FreeFixedPort(t *testing.T) int {
	for range 1000 {
		port := 13000 + rand.IntN(7000) //nolint:gosec // a test's port
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err == nil {
			l.Close()
			return port
		}
	}
	t.Fatal("no free port in 13000-19999")
	return 0
}

// EchoServer serves an echo on a free port of 127.0.0.1 until the test ends.
func EchoServer(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func write(t *testing.T, path, s string) {
	require.NoError(t, os.WriteFile(path, []byte(s), 0o600))
}

// proc is a running binary of a test.
type proc struct {
	cmd     *exec.Cmd
	stopped bool
}

func startProc(t *testing.T, bin string, args ...string) *proc {
	cmd := exec.Command(bin, args...)
	out, err := os.Create(filepath.Join(t.TempDir(), filepath.Base(bin)+".out"))
	require.NoError(t, err)
	cmd.Stdout, cmd.Stderr = out, out
	require.NoError(t, cmd.Start())
	p := &proc{cmd: cmd}
	t.Cleanup(func() {
		p.stop()
		out.Close()
		if t.Failed() {
			b, _ := os.ReadFile(out.Name())
			t.Logf("%s output:\n%s", bin, b)
		}
	})
	return p
}

func (p *proc) stop() {
	if p.stopped {
		return
	}
	p.stopped = true
	_ = p.cmd.Process.Kill()
	_ = p.cmd.Wait()
}

// WaitFor waits until ok, or fails the test with the end of both logs.
func (p *Pair) WaitFor(what string, d time.Duration, ok func() bool) {
	p.T.Helper()
	deadline := time.Now().Add(d)
	for !ok() {
		if time.Now().After(deadline) {
			s, _ := os.ReadFile(p.ServerLog())
			c, _ := os.ReadFile(p.ClientLog)
			p.T.Fatalf("waiting for %s: timeout\nserver log:\n%s\nclient log:\n%s", what, tail(s), tail(c))
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func tail(b []byte) string {
	if len(b) > 8000 {
		b = b[len(b)-8000:]
	}
	return string(b)
}

// Do calls the API as admin and decodes the response's data into out (when the status is below 300).
func (p *Pair) Do(method, path string, body io.Reader, contentType string, out any) int {
	req, err := http.NewRequest(method, p.API+path, body)
	require.NoError(p.T, err)
	req.SetBasicAuth("admin", AdminPassword)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if out != nil && res.StatusCode < 300 {
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		require.NoError(p.T, json.Unmarshal(b, &env), string(b))
		require.NoError(p.T, json.Unmarshal(env.Data, out), string(b))
	}
	if res.StatusCode >= 300 {
		p.T.Logf("%s %s: %d %s", method, path, res.StatusCode, b)
	}
	return res.StatusCode
}

// Get is Do with GET.
func (p *Pair) Get(path string, out any) int { return p.Do(http.MethodGet, path, nil, "", out) }

// PostJSON is Do with POST and in as JSON.
func (p *Pair) PostJSON(path string, in, out any) int {
	b, err := json.Marshal(in)
	require.NoError(p.T, err)
	return p.Do(http.MethodPost, path, bytes.NewReader(b), "application/json", out)
}

// ClientLogged is how often the client's log has s.
func (p *Pair) ClientLogged(s string) int {
	b, _ := os.ReadFile(p.ClientLog)
	return strings.Count(string(b), s)
}

// ConnectWS opens /ws/connect?query as admin.
func (p *Pair) ConnectWS(query string) *websocket.Conn {
	h := http.Header{}
	h.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("admin:"+AdminPassword)))
	ws, res, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(p.API, "http")+"/ws/connect?"+query, h)
	require.NoError(p.T, err)
	assert.Equal(p.T, "1", res.Header.Get("Procy-Connect"))
	p.T.Cleanup(func() { ws.Close() })
	return ws
}

// ReadAnswer reads the first frame of /ws/connect.
func ReadAnswer(t *testing.T, ws *websocket.Conn) map[string]any {
	t.Helper()
	_ = ws.SetReadDeadline(time.Now().Add(20 * time.Second))
	kind, b, err := ws.ReadMessage()
	require.NoError(t, err)
	require.Equal(t, websocket.TextMessage, kind)
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m))
	return m
}

// EchoThrough checks an echo through a TCP port of 127.0.0.1.
func EchoThrough(t *testing.T, port int) {
	t.Helper()
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 5*time.Second)
	require.NoError(t, err)
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	msg := bytes.Repeat([]byte("procy-old-client "), 1000)
	go func() { _, _ = c.Write(msg) }()
	got := make([]byte, len(msg))
	_, err = io.ReadFull(c, got)
	require.NoError(t, err)
	assert.Equal(t, msg, got)
}

// allowRoot is the line that lets rportd and rport run as root, which they refuse by default: only when the tests
// run as root (e.g. in `unshare -rn` for the speed test). It's empty otherwise, so released binaries see their usual
// configuration.
func allowRoot() string {
	if os.Geteuid() == 0 {
		return "  allow_root = true\n"
	}
	return ""
}

// PlainHalfClose checks a plain connection's half-close through p's client (PROTOCOL.md, "Half-close of a plain
// stream"): the answer offers half_close, what the target sent arrives, procy's eof reaches the device (every client
// then ends the rport channel both ways, so the target sees its connection end), and the connection ends with eof and
// close 1000 instead of waiting for an end that never comes.
func (p *Pair) PlainHalfClose(t *testing.T) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	answer := bytes.Repeat([]byte("procy-answer "), (256<<10)/len("procy-answer "))
	sawEnd := make(chan struct{})
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = c.Write(answer)
		_, _ = io.Copy(io.Discard, c)
		close(sawEnd)
	}()
	// no person key: plain, also from an updated client
	ws := p.ConnectWS("client_id=" + p.ClientID + "&port=" + strconv.Itoa(l.Addr().(*net.TCPAddr).Port) + "&scheme=forward")
	a := ReadAnswer(t, ws)
	require.Equal(t, true, a["ok"], a)
	require.Equal(t, "server", a["mode"])
	require.Equal(t, true, a["half_close"], "the server offers half-close")

	_ = ws.SetReadDeadline(time.Now().Add(20 * time.Second))
	var got []byte
	for len(got) < len(answer) {
		kind, b, err := ws.ReadMessage()
		require.NoError(t, err)
		require.Equal(t, websocket.BinaryMessage, kind, string(b))
		got = append(got, b...)
	}
	assert.Equal(t, answer, got, "what the target sent")
	require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, bytes.Repeat([]byte("q"), 64<<10)))
	require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"eof"}`)))
	select {
	case <-sawEnd:
	case <-time.After(20 * time.Second):
		t.Fatal("the end didn't reach the target")
	}
	sawEOF := false
	for {
		kind, b, err := ws.ReadMessage()
		if err != nil {
			var ce *websocket.CloseError
			require.ErrorAs(t, err, &ce, "the connection ends by itself")
			assert.Equal(t, websocket.CloseNormalClosure, ce.Code)
			break
		}
		if kind == websocket.TextMessage {
			assert.JSONEq(t, `{"type":"eof"}`, string(b))
			sawEOF = true
		}
	}
	assert.True(t, sawEOF, "the device's end came as eof")
}
