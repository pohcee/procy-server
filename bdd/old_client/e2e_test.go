// Package old_client_test runs a released rport against this tree's rportd, and this tree's rport against a released
// rportd (plan connections step 1, task I1): devices that can't be updated keep working, and a released client is never
// sent a channel it doesn't know.
//
// The released binaries come from fetch.sh: RPORT_OLD_DIR is the directory it filled (with rport and rportd). Without
// it the tests are skipped. Locally:
//
//	bdd/old_client/fetch.sh latest /tmp/old && RPORT_OLD_DIR=/tmp/old go test ./bdd/old_client/ -v -count=1
package old_client_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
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

	"github.com/pohcee/procy-server/bdd/helpers"
)

const (
	adminPassword = "bdd-admin-password"
	clientAuth    = "bddClient:bdd-client-password"
	personKey     = "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"
)

func oldDir(t *testing.T) string {
	dir := os.Getenv("RPORT_OLD_DIR")
	if dir == "" {
		t.Skip("RPORT_OLD_DIR isn't set: run bdd/old_client/fetch.sh first")
	}
	return dir
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// echoServer serves an echo on a free port of 127.0.0.1.
func echoServer(t *testing.T) int {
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

// pair is a running server and client.
type pair struct {
	t          *testing.T
	dir        string
	api        string // http://127.0.0.1:port/api/v1
	clientLog  string
	ownPort    int // the client's own remote on the server
	echo       int // the echo target of the client's own remote, and of connections
	tunnelEcho int // the echo target of the API tunnel (one tunnel per target)
	clientID   string
	clientData string // the client's data_dir
}

// start writes the configurations and starts server and client from their binaries.
func start(t *testing.T, rportd, rport string) *pair {
	dir := t.TempDir()
	p := &pair{t: t, dir: dir, echo: echoServer(t), tunnelEcho: echoServer(t)}
	srvPort, apiPort := freePort(t), freePort(t)
	p.ownPort = freePort(t)
	p.api = fmt.Sprintf("http://127.0.0.1:%d/api/v1", apiPort)
	p.clientLog = filepath.Join(dir, "client.log")
	p.clientData = filepath.Join(dir, "client-data")
	tunnelLow := 20000 + srvPort%5000
	write(t, filepath.Join(dir, "rportd.conf"), fmt.Sprintf(`[server]
  address = "127.0.0.1:%d"
  key_seed = "bdd-test-key-seed"
  auth = %q
  data_dir = %q
  used_ports = ['%d-%d', '%d']
[logging]
  log_level = "debug"
  log_file = %q
[api]
  address = "127.0.0.1:%d"
  auth = "admin:%s"
  jwt_secret = "bdd-test-jwt-secret-0123456789abcdef"
`, srvPort, clientAuth, filepath.Join(dir, "server-data"), tunnelLow, tunnelLow+50, p.ownPort,
		filepath.Join(dir, "server.log"), apiPort, adminPassword))
	write(t, filepath.Join(dir, "rport.conf"), fmt.Sprintf(`[client]
  server = "127.0.0.1:%d"
  auth = %q
  id = "old-client-test"
  name = "old-client-test"
  data_dir = %q
  remotes = ['%d:127.0.0.1:%d']
[logging]
  log_level = "debug"
  log_file = %q
[remote-commands]
  enabled = true
[remote-scripts]
  enabled = true
[file-reception]
  enabled = true
`, srvPort, clientAuth, p.clientData, p.ownPort, p.echo, p.clientLog))

	run(t, rportd, "-c", filepath.Join(dir, "rportd.conf"))
	p.waitFor("the API", 60*time.Second, func() bool {
		res, err := http.Get(p.api + "/status")
		if err == nil {
			res.Body.Close()
		}
		return err == nil
	})
	run(t, rport, "-c", filepath.Join(dir, "rport.conf"))
	p.waitFor("the client", 60*time.Second, func() bool {
		var clients []struct {
			ID              string `json:"id"`
			ConnectionState string `json:"connection_state"`
		}
		if p.get("/clients?fields[clients]=id,connection_state", &clients) != http.StatusOK {
			return false
		}
		for _, c := range clients {
			if c.ConnectionState == "connected" {
				p.clientID = c.ID
				return true
			}
		}
		return false
	})
	return p
}

func write(t *testing.T, path, s string) {
	require.NoError(t, os.WriteFile(path, []byte(s), 0o600))
}

func run(t *testing.T, bin string, args ...string) {
	cmd := exec.Command(bin, args...)
	out, err := os.Create(filepath.Join(t.TempDir(), filepath.Base(bin)+".out"))
	require.NoError(t, err)
	cmd.Stdout, cmd.Stderr = out, out
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		out.Close()
		if t.Failed() {
			b, _ := os.ReadFile(out.Name())
			t.Logf("%s output:\n%s", bin, b)
		}
	})
}

func (p *pair) waitFor(what string, d time.Duration, ok func() bool) {
	p.t.Helper()
	deadline := time.Now().Add(d)
	for !ok() {
		if time.Now().After(deadline) {
			b, _ := os.ReadFile(filepath.Join(p.dir, "server.log"))
			c, _ := os.ReadFile(p.clientLog)
			p.t.Fatalf("waiting for %s: timeout\nserver log:\n%s\nclient log:\n%s", what, tail(b), tail(c))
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

func (p *pair) do(method, path string, body io.Reader, contentType string, out any) int {
	req, err := http.NewRequest(method, p.api+path, body)
	require.NoError(p.t, err)
	req.SetBasicAuth("admin", adminPassword)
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
		require.NoError(p.t, json.Unmarshal(b, &env), string(b))
		require.NoError(p.t, json.Unmarshal(env.Data, out), string(b))
	}
	if res.StatusCode >= 300 {
		p.t.Logf("%s %s: %d %s", method, path, res.StatusCode, b)
	}
	return res.StatusCode
}

func (p *pair) get(path string, out any) int { return p.do(http.MethodGet, path, nil, "", out) }

func (p *pair) postJSON(path string, in, out any) int {
	b, err := json.Marshal(in)
	require.NoError(p.t, err)
	return p.do(http.MethodPost, path, bytes.NewReader(b), "application/json", out)
}

// echoThrough checks an echo through a TCP port of the server.
func echoThrough(t *testing.T, port int) {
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

// job runs a command or script and returns its stdout.
func (p *pair) job(path string, in any) string {
	var started struct {
		JID string `json:"jid"`
	}
	require.Equal(p.t, http.StatusOK, p.postJSON(path, in, &started))
	var job struct {
		Status string `json:"status"`
		Result *struct {
			Stdout string `json:"stdout"`
			Stderr string `json:"stderr"`
		} `json:"result"`
	}
	p.waitFor("job "+started.JID, 30*time.Second, func() bool {
		return p.get("/clients/"+p.clientID+"/commands/"+started.JID, &job) == http.StatusOK && job.Status != "running"
	})
	require.Equal(p.t, "successful", job.Status, "%+v", job.Result)
	return job.Result.Stdout
}

// checkWhatOldDevicesDo checks what devices did before connections step 1, against the pair.
func checkWhatOldDevicesDo(t *testing.T, p *pair) {
	t.Run("the client's own remote", func(t *testing.T) { echoThrough(t, p.ownPort) })

	t.Run("a tunnel through the API", func(t *testing.T) {
		var tun struct {
			LocalPort string `json:"lport"`
		}
		code := p.do(http.MethodPut, "/clients/"+p.clientID+"/tunnels?remote="+url.QueryEscape("127.0.0.1:"+strconv.Itoa(p.tunnelEcho)), nil, "", &tun)
		require.Equal(t, http.StatusOK, code)
		port, err := strconv.Atoi(tun.LocalPort)
		require.NoError(t, err)
		echoThrough(t, port)
	})

	t.Run("a command", func(t *testing.T) {
		assert.Contains(t, p.job("/clients/"+p.clientID+"/commands", map[string]any{"command": "/usr/bin/echo procy-command"}), "procy-command")
	})

	t.Run("a script", func(t *testing.T) {
		script := base64.StdEncoding.EncodeToString([]byte("echo procy-script\n"))
		assert.Contains(t, p.job("/clients/"+p.clientID+"/scripts", map[string]any{"script": script}), "procy-script")
	})

	t.Run("a file", func(t *testing.T) {
		dest := filepath.Join(p.dir, "received.txt")
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		require.NoError(t, w.WriteField("client_id", p.clientID))
		require.NoError(t, w.WriteField("dest", dest))
		f, err := w.CreateFormFile("upload", "received.txt")
		require.NoError(t, err)
		_, _ = f.Write([]byte("procy-file"))
		require.NoError(t, w.Close())
		require.Equal(t, http.StatusOK, p.do(http.MethodPost, "/files", &b, w.FormDataContentType(), nil))
		p.waitFor("the file", 30*time.Second, func() bool {
			got, err := os.ReadFile(dest)
			return err == nil && string(got) == "procy-file"
		})
	})

	t.Run("updates status", func(t *testing.T) {
		code := p.do(http.MethodPost, "/clients/"+p.clientID+"/updates-status", nil, "", nil)
		assert.Contains(t, []int{http.StatusOK, http.StatusNoContent}, code)
	})
}

// clientLogged returns how often the client's log has s.
func (p *pair) clientLogged(s string) int {
	b, _ := os.ReadFile(p.clientLog)
	return strings.Count(string(b), s)
}

func (p *pair) connectWS(query string) *websocket.Conn {
	h := http.Header{}
	h.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("admin:"+adminPassword)))
	ws, res, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(p.api, "http")+"/ws/connect?"+query, h)
	require.NoError(p.t, err)
	assert.Equal(p.t, "1", res.Header.Get("Procy-Connect"))
	p.t.Cleanup(func() { ws.Close() })
	return ws
}

func readAnswer(t *testing.T, ws *websocket.Conn) map[string]any {
	t.Helper()
	_ = ws.SetReadDeadline(time.Now().Add(20 * time.Second))
	kind, b, err := ws.ReadMessage()
	require.NoError(t, err)
	require.Equal(t, websocket.TextMessage, kind)
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m))
	return m
}

// A released client against this tree's server: everything as before, and people's connections reach it plain,
// over the channel it knows.
func TestReleasedClientWithNewServer(t *testing.T) {
	old := oldDir(t)
	newServer := helpers.Build(t, filepath.Join(helpers.FindProjectRoot(t), "cmd/rportd"))
	p := start(t, newServer, filepath.Join(old, "rport"))

	checkWhatOldDevicesDo(t, p)

	t.Run("connect: plain, over today's channel", func(t *testing.T) {
		var pre struct {
			Encrypted bool `json:"encrypted"`
		}
		require.Equal(t, http.StatusOK, p.get("/connect?client_id="+p.clientID+"&port="+strconv.Itoa(p.echo), &pre))
		assert.False(t, pre.Encrypted)

		streamsBefore := p.clientLogged("handling connect stream")
		rejectedBefore := p.clientLogged("Rejecting stream") + p.clientLogged("Unsupported protocol")
		q := "client_id=" + p.clientID + "&port=" + strconv.Itoa(p.echo) + "&scheme=forward&key=" + url.QueryEscape(personKey)
		ws := p.connectWS(q)
		a := readAnswer(t, ws)
		require.Equal(t, true, a["ok"], a)
		assert.Equal(t, "server", a["mode"])
		assert.Equal(t, "device_old", a["reason"])
		require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, []byte("procy-connect")))
		_ = ws.SetReadDeadline(time.Now().Add(10 * time.Second))
		kind, msg, err := ws.ReadMessage()
		require.NoError(t, err)
		assert.Equal(t, websocket.BinaryMessage, kind)
		assert.Equal(t, "procy-connect", string(msg))
		ws.Close()
		streams := p.clientLogged("handling connect stream")
		assert.Greater(t, streams, streamsBefore, "the plain connection came over today's rport channel")

		ws = p.connectWS(q + "&end_to_end=1")
		a = readAnswer(t, ws)
		assert.Equal(t, false, a["ok"])
		assert.Equal(t, "device_old", a["code"])
		time.Sleep(500 * time.Millisecond)
		assert.Equal(t, streams, p.clientLogged("handling connect stream"), "with end_to_end the client saw no channel")
		assert.Equal(t, rejectedBefore, p.clientLogged("Rejecting stream")+p.clientLogged("Unsupported protocol"),
			"the client rejected no channel")
		assert.Zero(t, p.clientLogged("procy-connect"), "the client was never sent a procy-connect channel")
	})
}

// This tree's client against a released server: everything as before; the client has its key, and is never sent
// procy-connect (the server doesn't know it).
func TestNewClientWithReleasedServer(t *testing.T) {
	old := oldDir(t)
	newClient := helpers.Build(t, filepath.Join(helpers.FindProjectRoot(t), "cmd/rport"))
	p := start(t, filepath.Join(old, "rportd"), newClient)

	checkWhatOldDevicesDo(t, p)

	t.Run("the client has its key, and no procy-connect channel came", func(t *testing.T) {
		_, err := os.Stat(filepath.Join(p.clientData, "device.key"))
		assert.NoError(t, err)
		assert.Zero(t, p.clientLogged("procy-connect"))
		var pre map[string]any
		assert.Equal(t, http.StatusNotFound, p.get("/connect?client_id="+p.clientID+"&port=22", &pre), "the released server has no connect route")
	})
}
