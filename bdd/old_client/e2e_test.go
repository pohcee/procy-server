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
	"fmt"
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

// connects says whether a released version has connections step 1 (procy-connect), which came with 0.31.0.
func connects(version string) bool {
	var major, minor int
	_, err := fmt.Sscanf(version, "%d.%d.", &major, &minor)
	return err == nil && (major > 0 || minor >= 31)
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
// over the channel it knows. One that has procy-connect already is reached encrypted to the device.
func TestReleasedClientWithNewServer(t *testing.T) {
	old := oldDir(t)
	newServer := helpers.Build(t, filepath.Join(helpers.FindProjectRoot(t), "cmd/rportd"))
	p := pair{helpers.StartPair(t, newServer, filepath.Join(old, "rport"))}

	checkWhatOldDevicesDo(t, p, "")

	if connects(oldVersion(t, old)) {
		t.Run("connect: encrypted to the device", func(t *testing.T) {
			var pre struct {
				Encrypted bool `json:"encrypted"`
			}
			require.Equal(t, http.StatusOK, p.Get("/connect?client_id="+p.ClientID+"&port="+strconv.Itoa(p.Echo), &pre))
			assert.True(t, pre.Encrypted)
			ws := p.ConnectWS("client_id=" + p.ClientID + "&port=" + strconv.Itoa(p.Echo) + "&scheme=forward&end_to_end=1&key=" +
				url.QueryEscape(personKey))
			a := helpers.ReadAnswer(t, ws)
			assert.Equal(t, true, a["ok"], a)
			assert.Equal(t, "device", a["mode"])
			ws.Close()
		})
		t.Run("connect: a plain connection's half-close", func(t *testing.T) { p.PlainHalfClose(t) })
		return
	}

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

	t.Run("connect: a plain connection's half-close", func(t *testing.T) { p.PlainHalfClose(t) })
}

// This tree's client against a released server: everything as before; the client has its key, and a server from
// before procy-connect never sends it.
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
		if connects(oldVersion(t, old)) {
			assert.Equal(t, http.StatusOK, p.Get("/connect?client_id="+p.ClientID+"&port=22", &pre))
			return
		}
		assert.Equal(t, http.StatusNotFound, p.Get("/connect?client_id="+p.ClientID+"&port=22", &pre), "the released server has no connect route")
	})
}
