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
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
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

const personKey = "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"

type pair struct{ *helpers.Pair }

func oldDir(t *testing.T) string {
	dir := os.Getenv("RPORT_OLD_DIR")
	if dir == "" {
		t.Skip("RPORT_OLD_DIR isn't set: run bdd/old_client/fetch.sh first")
	}
	return dir
}

// oldVersion is the released version in dir, as fetch.sh wrote it.
func oldVersion(t *testing.T, dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "version"))
	require.NoError(t, err)
	return strings.TrimSpace(string(b))
}

// job runs a command or script and returns its stdout.
func (p pair) job(path string, in any) string {
	var started struct {
		JID string `json:"jid"`
	}
	require.Equal(p.T, http.StatusOK, p.PostJSON(path, in, &started))
	var job struct {
		Status string `json:"status"`
		Result *struct {
			Stdout string `json:"stdout"`
			Stderr string `json:"stderr"`
		} `json:"result"`
	}
	p.WaitFor("job "+started.JID, 30*time.Second, func() bool {
		return p.Get("/clients/"+p.ClientID+"/commands/"+started.JID, &job) == http.StatusOK && job.Status != "running"
	})
	require.Equal(p.T, "successful", job.Status, "%+v", job.Result)
	return job.Result.Stdout
}

// checkWhatOldDevicesDo checks what devices did before connections step 1, against the pair.
func checkWhatOldDevicesDo(t *testing.T, p pair, oldServer string) {
	t.Run("the client's own remote", func(t *testing.T) { helpers.EchoThrough(t, p.OwnPort) })

	t.Run("a tunnel through the API", func(t *testing.T) {
		var tun struct {
			LocalPort string `json:"lport"`
		}
		code := p.Do(http.MethodPut, "/clients/"+p.ClientID+"/tunnels?remote="+url.QueryEscape("127.0.0.1:"+strconv.Itoa(p.TunnelEcho)), nil, "", &tun)
		require.Equal(t, http.StatusOK, code)
		port, err := strconv.Atoi(tun.LocalPort)
		require.NoError(t, err)
		helpers.EchoThrough(t, port)
	})

	t.Run("a command", func(t *testing.T) {
		assert.Contains(t, p.job("/clients/"+p.ClientID+"/commands", map[string]any{"command": "/usr/bin/echo procy-command"}), "procy-command")
	})

	t.Run("a script", func(t *testing.T) {
		script := base64.StdEncoding.EncodeToString([]byte("echo procy-script\n"))
		assert.Contains(t, p.job("/clients/"+p.ClientID+"/scripts", map[string]any{"script": script}), "procy-script")
	})

	t.Run("a file", func(t *testing.T) {
		if strings.HasPrefix(oldServer, "0.9.") {
			// Today's released client (main before step 1) can't receive files from an openrport 0.9.x server
			// either: not caused by step 1, and devices only connect to current servers.
			t.Skip("file reception from an openrport 0.9.x server isn't supported by current clients")
		}
		dest := filepath.Join(p.Dir, "received.txt")
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		require.NoError(t, w.WriteField("client_id", p.ClientID))
		require.NoError(t, w.WriteField("dest", dest))
		f, err := w.CreateFormFile("upload", "received.txt")
		require.NoError(t, err)
		_, _ = f.Write([]byte("procy-file"))
		require.NoError(t, w.Close())
		require.Equal(t, http.StatusOK, p.Do(http.MethodPost, "/files", &b, w.FormDataContentType(), nil))
		p.WaitFor("the file", 30*time.Second, func() bool {
			got, err := os.ReadFile(dest)
			return err == nil && string(got) == "procy-file"
		})
	})

	t.Run("updates status", func(t *testing.T) {
		code := p.Do(http.MethodPost, "/clients/"+p.ClientID+"/updates-status", nil, "", nil)
		assert.Contains(t, []int{http.StatusOK, http.StatusNoContent}, code)
	})
}

// A released client against this tree's server: everything as before, and people's connections reach it plain,
// over the channel it knows.
func TestReleasedClientWithNewServer(t *testing.T) {
	old := oldDir(t)
	newServer := helpers.Build(t, filepath.Join(helpers.FindProjectRoot(t), "cmd/rportd"))
	p := pair{helpers.StartPair(t, newServer, filepath.Join(old, "rport"))}

	checkWhatOldDevicesDo(t, p, "")

	t.Run("connect: plain, over today's channel", func(t *testing.T) {
		var pre struct {
			Encrypted bool `json:"encrypted"`
		}
		require.Equal(t, http.StatusOK, p.Get("/connect?client_id="+p.ClientID+"&port="+strconv.Itoa(p.Echo), &pre))
		assert.False(t, pre.Encrypted)

		streamsBefore := p.ClientLogged("handling connect stream")
		rejectedBefore := p.ClientLogged("Rejecting stream") + p.ClientLogged("Unsupported protocol")
		q := "client_id=" + p.ClientID + "&port=" + strconv.Itoa(p.Echo) + "&scheme=forward&key=" + url.QueryEscape(personKey)
		ws := p.ConnectWS(q)
		a := helpers.ReadAnswer(t, ws)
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
		streams := p.ClientLogged("handling connect stream")
		assert.Greater(t, streams, streamsBefore, "the plain connection came over today's rport channel")

		ws = p.ConnectWS(q + "&end_to_end=1")
		a = helpers.ReadAnswer(t, ws)
		assert.Equal(t, false, a["ok"])
		assert.Equal(t, "device_old", a["code"])
		time.Sleep(500 * time.Millisecond)
		assert.Equal(t, streams, p.ClientLogged("handling connect stream"), "with end_to_end the client saw no channel")
		assert.Equal(t, rejectedBefore, p.ClientLogged("Rejecting stream")+p.ClientLogged("Unsupported protocol"),
			"the client rejected no channel")
		assert.Zero(t, p.ClientLogged("procy-connect"), "the client was never sent a procy-connect channel")
	})
}

// This tree's client against a released server: everything as before; the client has its key, and is never sent
// procy-connect (the server doesn't know it).
func TestNewClientWithReleasedServer(t *testing.T) {
	old := oldDir(t)
	newClient := helpers.Build(t, filepath.Join(helpers.FindProjectRoot(t), "cmd/rport"))
	p := pair{helpers.StartPair(t, filepath.Join(old, "rportd"), newClient)}

	checkWhatOldDevicesDo(t, p, oldVersion(t, old))

	t.Run("the client has its key, and no procy-connect channel came", func(t *testing.T) {
		_, err := os.Stat(filepath.Join(p.ClientData, "device.key"))
		assert.NoError(t, err)
		assert.Zero(t, p.ClientLogged("procy-connect"))
		var pre map[string]any
		assert.Equal(t, http.StatusNotFound, p.Get("/connect?client_id="+p.ClientID+"&port=22", &pre), "the released server has no connect route")
	})
}

// This tree's client refusing both ([connections]) against a released server, which knows nothing of it: the
// device itself rejects the server's channels with the prefix, and commands still work.
func TestNewRefusingClientWithReleasedServer(t *testing.T) {
	old := oldDir(t)
	newClient := helpers.Build(t, filepath.Join(helpers.FindProjectRoot(t), "cmd/rport"))
	p := pair{helpers.StartPair(t, filepath.Join(old, "rportd"), newClient,
		"[connections]\n  accept_from_server = false\n  accept_people = false\n")}

	t.Run("a command", func(t *testing.T) {
		assert.Contains(t, p.job("/clients/"+p.ClientID+"/commands", map[string]any{"command": "/usr/bin/echo procy-command"}), "procy-command")
	})
	t.Run("its own remote is ignored", func(t *testing.T) {
		assert.Equal(t, 1, p.ClientLogged("remotes are ignored: [connections] accept_from_server = false"))
	})
	t.Run("a tunnel through the API is not allowed by the device", func(t *testing.T) {
		code := p.Do(http.MethodPut, "/clients/"+p.ClientID+"/tunnels?remote="+url.QueryEscape("127.0.0.1:"+strconv.Itoa(p.TunnelEcho)), nil, "", nil)
		assert.NotEqual(t, http.StatusOK, code)
		assert.Positive(t, p.ClientLogged("not allowed: [connections] accept_from_server = false"))
	})
	t.Run("people's connections and plain streams are rejected by the device", func(t *testing.T) {
		var pre map[string]any
		if p.Get("/connect?client_id="+p.ClientID+"&port=22", &pre) == http.StatusNotFound {
			t.Skip("the released server has no connect route")
		}
		q := "client_id=" + p.ClientID + "&port=" + strconv.Itoa(p.Echo) + "&scheme=forward"
		a := helpers.ReadAnswer(t, p.ConnectWS(q+"&key="+url.QueryEscape(personKey)))
		if a["ok"] == true {
			assert.Equal(t, "device", a["mode"], "only encrypted to the device, which then rejects it")
		}
		p.WaitFor("the device's rejection of people", 10*time.Second, func() bool {
			return p.ClientLogged("Rejecting a procy-connect channel: [connections] accept_people = false") > 0
		})
		a = helpers.ReadAnswer(t, p.ConnectWS(q))
		assert.Equal(t, false, a["ok"], a)
		p.WaitFor("the device's rejection of the server", 10*time.Second, func() bool {
			return p.ClientLogged("Rejecting a rport channel: [connections] accept_from_server = false") > 0
		})
	})
}
