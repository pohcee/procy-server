package connect_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/bdd/helpers"
	"github.com/pohcee/procy-server/share/session"
)

// apiError calls the API as admin and returns the status and the first error's code and title.
func apiError(t *testing.T, p *helpers.Pair, method, path string) (int, string, string) {
	t.Helper()
	req, err := http.NewRequest(method, p.API+path, nil)
	require.NoError(t, err)
	req.SetBasicAuth("admin", helpers.AdminPassword)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	var body struct {
		Errors []struct {
			Code  string `json:"code"`
			Title string `json:"title"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(b, &body)
	if len(body.Errors) == 0 {
		return res.StatusCode, "", ""
	}
	return res.StatusCode, body.Errors[0].Code, body.Errors[0].Title
}

func connections(t *testing.T, p *helpers.Pair) map[string]any {
	t.Helper()
	var c struct {
		Connections map[string]any `json:"connections"`
	}
	require.Equal(t, http.StatusOK, p.Get("/clients/"+p.ClientID+"?fields[clients]=connections", &c))
	return c.Connections
}

func command(t *testing.T, p *helpers.Pair) {
	t.Helper()
	line := "/usr/bin/echo procy-command"
	if runtime.GOOS == "windows" {
		line = `C:\Windows\System32\whoami.exe`
	}
	var started struct {
		JID string `json:"jid"`
	}
	require.Equal(t, http.StatusOK, p.PostJSON("/clients/"+p.ClientID+"/commands",
		map[string]any{"command": line}, &started))
	var job struct {
		Status string `json:"status"`
	}
	p.WaitFor("the command", 30*time.Second, func() bool {
		return p.Get("/clients/"+p.ClientID+"/commands/"+started.JID, &job) == http.StatusOK && job.Status != "running"
	})
	assert.Equal(t, "successful", job.Status)
}

// A device with accept_from_server = false: it connects and runs commands; its own remotes are ignored; the server
// opens no port for it; procy reaches it only encrypted to the device.
func TestDeviceRefusesServer(t *testing.T) {
	root := helpers.FindProjectRoot(t)
	p := helpers.StartPair(t, helpers.Build(t, filepath.Join(root, "cmd/rportd")), helpers.Build(t, filepath.Join(root, "cmd/rport")),
		"[connections]\n  accept_from_server = false\n")

	assert.Equal(t, map[string]any{"accept_from_server": false, "accept_people": true, "reported": true}, connections(t, p))
	assert.Equal(t, 1, p.ClientLogged("remotes are ignored: [connections] accept_from_server = false"))
	_, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(p.OwnPort), time.Second)
	assert.Error(t, err, "no port for the client's own remote")

	t.Run("a command", func(t *testing.T) { command(t, p) })

	t.Run("a port tunnel is refused with its code", func(t *testing.T) {
		status, code, title := apiError(t, p, http.MethodPut,
			"/clients/"+p.ClientID+"/tunnels?remote="+url.QueryEscape("127.0.0.1:"+strconv.Itoa(p.TunnelEcho)))
		assert.Equal(t, http.StatusConflict, status)
		assert.Equal(t, "ERR_CODE_DEVICE_REFUSES_SERVER", code)
		assert.Equal(t, "bdd-pair-client doesn't accept connections made by the Procy server (its [connections] accept_from_server setting).", title)
	})

	t.Run("procy forward works encrypted to the device", func(t *testing.T) {
		person, err := session.LoadOrCreateKey(filepath.Join(t.TempDir(), "person.key"))
		require.NoError(t, err)
		deviceKey, err := session.LoadOrCreateKey(filepath.Join(p.ClientData, "device.key"))
		require.NoError(t, err)
		ws := p.ConnectWS("client_id=" + p.ClientID + "&port=" + strconv.Itoa(p.Echo) + "&scheme=forward&key=" + url.QueryEscape(person.Fingerprint()))
		a := helpers.ReadAnswer(t, ws)
		require.Equal(t, true, a["ok"], a)
		require.Equal(t, "device", a["mode"])
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		conn, err := session.Dial(ctx, &wsConn{ws: ws}, session.DialOptions{
			Key: person, PeerKey: deviceKey.Fingerprint(), ALPN: session.ALPNPerson,
			Hello: session.Hello{Target: "127.0.0.1:" + strconv.Itoa(p.Echo)},
		})
		require.NoError(t, err)
		defer conn.Close()
		go func() { _, _ = conn.Write([]byte(marker)); _ = conn.CloseWrite() }()
		got, err := io.ReadAll(conn)
		require.NoError(t, err)
		assert.True(t, bytes.Equal([]byte(marker), got))
	})

	t.Run("without a person key: refused, never plain", func(t *testing.T) {
		ws := p.ConnectWS("client_id=" + p.ClientID + "&port=" + strconv.Itoa(p.Echo) + "&scheme=forward")
		a := helpers.ReadAnswer(t, ws)
		assert.Equal(t, false, a["ok"])
		assert.Equal(t, "device_refuses", a["code"])
		assert.Zero(t, p.ClientLogged("handling connect stream"), "no rport channel reached the device")
	})
}

// A device with accept_people = false: no person's connection of any kind; the server's tunnels work as before.
func TestDeviceRefusesPeople(t *testing.T) {
	root := helpers.FindProjectRoot(t)
	p := helpers.StartPair(t, helpers.Build(t, filepath.Join(root, "cmd/rportd")), helpers.Build(t, filepath.Join(root, "cmd/rport")),
		"[connections]\n  accept_people = false\n")

	assert.Equal(t, map[string]any{"accept_from_server": true, "accept_people": false, "reported": true}, connections(t, p))
	helpers.EchoThrough(t, p.OwnPort)
	status, code, title := apiError(t, p, http.MethodGet, "/connect?client_id="+p.ClientID+"&port="+strconv.Itoa(p.Echo))
	assert.Equal(t, http.StatusForbidden, status)
	assert.Equal(t, "device_refuses", code)
	assert.Equal(t, "bdd-pair-client doesn't accept connections from people's procy (its [connections] accept_people setting).", title)

	streams := p.ClientLogged("handling connect stream") // the own remote's
	ws := p.ConnectWS("client_id=" + p.ClientID + "&port=" + strconv.Itoa(p.Echo) + "&scheme=forward&key=" +
		url.QueryEscape("SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"))
	a := helpers.ReadAnswer(t, ws)
	assert.Equal(t, false, a["ok"])
	assert.Equal(t, "device_refuses", a["code"])
	time.Sleep(300 * time.Millisecond)
	assert.Zero(t, p.ClientLogged("Rejecting a procy-connect channel"), "the server sent no channel")
	assert.Equal(t, streams, p.ClientLogged("handling connect stream"), "nor a plain one")

	var tun struct {
		LocalPort string `json:"lport"`
	}
	require.Equal(t, http.StatusOK, p.Do(http.MethodPut, "/clients/"+p.ClientID+"/tunnels?remote="+
		url.QueryEscape("127.0.0.1:"+strconv.Itoa(p.TunnelEcho)), nil, "", &tun))
	port, err := strconv.Atoi(tun.LocalPort)
	require.NoError(t, err)
	helpers.EchoThrough(t, port)
}
