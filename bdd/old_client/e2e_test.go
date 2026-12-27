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
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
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
func connects(version string) bool { return atLeast(version, 31) }

// knowsRefusals says whether a released version knows what a device refuses (connections step 2), which came with
// 0.32.0: its server then refuses by itself and asks the device nothing.
func knowsRefusals(version string) bool { return atLeast(version, 32) }

// atLeast says whether version is 0.MINOR or later.
func atLeast(version string, minMinor int) bool {
	var major, minor int
	_, err := fmt.Sscanf(version, "%d.%d.", &major, &minor)
	return err == nil && (major > 0 || minor >= minMinor)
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

// hasDoors says whether a released version has tunnels between devices ([doors], off unless the file has enabled =
// true), which came with 0.33.0.
func hasDoors(version string) bool { return atLeast(version, 33) }

// doorsByDefault says whether a released server has them without a setting, and a released client with its lines alone.
func doorsByDefault(version string) bool { return atLeast(version, 34) }

// doorsFromServer says whether a released client takes tunnels between devices from the server, without lines in its file.
func doorsFromServer(version string) bool { return atLeast(version, 46) }

// checkDoorsFromServer sets up a tunnel each way between the released client and this tree's, which have no lines for
// them, and sends something through.
func checkDoorsFromServer(t *testing.T, p pair, newClient *helpers.Client) {
	newClient.Configure("")
	newClient.Start()
	for _, ends := range [][2]string{{p.ClientID, newClient.ID}, {newClient.ID, p.ClientID}} {
		listen := "127.0.0.1:" + strconv.Itoa(helpers.FreeFixedPort(t))
		var d struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		require.Equal(t, http.StatusCreated, p.PostJSON("/doors", map[string]any{
			"name": "door from " + ends[0], "entry_client_id": ends[0], "listen": listen, "sources": []string{"127.0.0.0/8"},
			"exit_client_id": ends[1], "target": "127.0.0.1:" + strconv.Itoa(p.Echo),
		}, &d))
		p.WaitFor("the tunnel from "+ends[0], 30*time.Second, func() bool {
			return p.Get("/doors/"+d.ID, &d) == http.StatusOK && d.Status == "listening"
		})
		conn, err := net.DialTimeout("tcp", listen, 10*time.Second)
		require.NoError(t, err)
		_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
		_, err = conn.Write([]byte("procy-door"))
		require.NoError(t, err)
		got := make([]byte, len("procy-door"))
		_, err = io.ReadFull(conn, got)
		require.NoError(t, err)
		assert.Equal(t, "procy-door", string(got))
		conn.Close()
	}
}

// A released client against this tree's server without a [doors] section, so with doors on: everything as before, people's connections
// reach it plain over the channel it knows (encrypted to the device when it has procy-connect already), and nothing
// of doors is ever sent to it.
func TestReleasedClientWithNewServer(t *testing.T) {
	old := oldDir(t)
	root := helpers.FindProjectRoot(t)
	newServer := helpers.Build(t, filepath.Join(root, "cmd/rportd"))
	p := pair{helpers.StartPair(t, newServer, filepath.Join(old, "rport"))}
	needsUpdate := "needs_update"
	if hasDoors(oldVersion(t, old)) {
		needsUpdate = "not_configured" // new enough, but its file has no doors
	}

	t.Run("doors with the released client as entry and as exit", func(t *testing.T) {
		if doorsFromServer(oldVersion(t, old)) {
			checkDoorsFromServer(t, p, p.NewClient(helpers.Build(t, filepath.Join(root, "cmd/rport")), "doors-new-client"))
			return
		}
		newClient := p.NewClient(helpers.Build(t, filepath.Join(root, "cmd/rport")), "doors-new-client")
		listen := "127.0.0.1:" + strconv.Itoa(helpers.FreeFixedPort(t))
		target := "127.0.0.1:" + strconv.Itoa(p.Echo)
		releasedKey := personKey
		if hasDoors(oldVersion(t, old)) {
			released := p.NewClient(filepath.Join(old, "rport"), p.ClientID)
			released.Data = p.ClientData // only to print its key
			released.Configure("")
			releasedKey = released.DeviceKey()
		}
		newClient.Configure(doorLines(listen, target, releasedKey))
		newClient.Start()
		rejectedBefore := p.ClientLogged("Rejecting stream") + p.ClientLogged("Unsupported protocol")
		streamsBefore := p.ClientLogged("handling connect stream")
		for _, tc := range []struct{ entry, exit, want string }{
			{p.ClientID, newClient.ID, "entry_" + needsUpdate},
			{newClient.ID, p.ClientID, "exit_" + needsUpdate},
		} {
			var d struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			}
			require.Equal(t, http.StatusCreated, p.PostJSON("/doors", map[string]any{
				"name": "door " + tc.want, "entry_client_id": tc.entry, "listen": listen, "sources": []string{"127.0.0.0/8"},
				"exit_client_id": tc.exit, "target": target,
			}, &d))
			assert.Equal(t, tc.want, d.Status)
			require.Equal(t, http.StatusOK, p.Get("/doors/"+d.ID, &d))
			assert.Equal(t, tc.want, d.Status)
		}
		time.Sleep(time.Second)
		assert.Zero(t, p.ClientLogged("put_doors"), "the released client got no put_doors")
		assert.Zero(t, p.ClientLogged("procy-door"), "the released client got no door channel")
		assert.Equal(t, rejectedBefore, p.ClientLogged("Rejecting stream")+p.ClientLogged("Unsupported protocol"),
			"the released client rejected no channel")
		assert.Equal(t, streamsBefore, p.ClientLogged("handling connect stream"), "no channel was read as an address")
	})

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

// This tree's client with a [[doors.entry]] in its file, which turns doors on, against a released server: everything as before; the client has its key,
// is never sent procy-connect by a server from before it, and while the server has no doors, doesn't listen for its
// door, says why once, and opens no door channel. 0.33.0 has them only when turned on (TestDoorsWithReleased). A later
// server has them by default: there the client waits for its door to be created, so nothing listens either.
func TestNewClientWithReleasedServer(t *testing.T) {
	old := oldDir(t)
	newClient := helpers.Build(t, filepath.Join(helpers.FindProjectRoot(t), "cmd/rport"))
	listen := "127.0.0.1:" + strconv.Itoa(helpers.FreeFixedPort(t))
	p := pair{helpers.StartPairWith(t, filepath.Join(old, "rportd"), newClient, helpers.PairOptions{
		ClientConf: func(p *helpers.Pair) string {
			return fmt.Sprintf("\n[[doors.entry]]\n  listen = %q\n  target = '127.0.0.1:%d'\n"+
				"  exit_key = %q\n", listen, p.Echo, personKey)
		},
	})}

	checkWhatOldDevicesDo(t, p, oldVersion(t, old))

	t.Run("doors: no listener, one log line, no door channel", func(t *testing.T) {
		c, err := net.DialTimeout("tcp", listen, time.Second)
		if err == nil {
			_ = c.Close()
		}
		assert.Error(t, err, "nothing listens on the door's address")
		wantLogged := 1
		if doorsByDefault(oldVersion(t, old)) {
			wantLogged = 0
		}
		assert.Equal(t, wantLogged, p.ClientLogged("Tunnels between devices: the server doesn't support them"))
		assert.Zero(t, p.ClientLogged("procy-door"))
		b, _ := os.ReadFile(p.ServerLog())
		assert.NotContains(t, string(b), "procy-door")
	})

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

// doorLines are the lines of a device that is the entry and the exit of tunnels to target; they end in a newline.
func doorLines(listen, target, otherKey string) string {
	return fmt.Sprintf("\n[[doors.entry]]\n  listen = %q\n  target = %q\n  exit_key = %q\n[[doors.exit]]\n  target = %q\n"+
		"  entry_keys = [%q]\n", listen, target, otherKey, target, otherKey)
}

// doorsOn is the section that 0.33.0 needs in rportd.conf and in rport.conf.
const doorsOn = "\n[doors]\n  enabled = true\n"

// From 0.33.0 on, tunnels between devices work in both directions between a released client, with the [doors] section
// it needs, and this tree's client, which has only the lines: through this tree's server without a [doors] section,
// and through the released server with them turned on.
func TestDoorsWithReleased(t *testing.T) {
	old := oldDir(t)
	if !hasDoors(oldVersion(t, old)) {
		t.Skip("the released version has no tunnels between devices")
	}
	root := helpers.FindProjectRoot(t)
	newClient, oldClient := helpers.Build(t, filepath.Join(root, "cmd/rport")), filepath.Join(old, "rport")
	t.Run("this tree's server", func(t *testing.T) {
		checkDoors(t, helpers.StartPair(t, helpers.Build(t, filepath.Join(root, "cmd/rportd")), oldClient), oldClient, newClient)
	})
	t.Run("the released server", func(t *testing.T) {
		checkDoors(t, helpers.StartPairWith(t, filepath.Join(old, "rportd"), newClient, helpers.PairOptions{ServerConf: doorsOn}),
			oldClient, newClient)
	})
}

// checkDoors sends bytes through a tunnel from a released to a current client of p's server, and through one back.
func checkDoors(t *testing.T, p *helpers.Pair, oldClient, newClient string) {
	released, current := p.NewClient(oldClient, "doors-released"), p.NewClient(newClient, "doors-current")
	released.Configure("")
	current.Configure("")
	releasedKey, currentKey := released.DeviceKey(), current.DeviceKey()
	target := "127.0.0.1:" + strconv.Itoa(helpers.EchoServer(t))
	toCurrent, toReleased := helpers.FreeFixedPort(t), helpers.FreeFixedPort(t)
	listen := func(port int) string { return "127.0.0.1:" + strconv.Itoa(port) }
	released.Configure(doorsOn + doorLines(listen(toCurrent), target, currentKey))
	current.Configure(doorLines(listen(toReleased), target, releasedKey))
	released.Start()
	current.Start()
	for _, tc := range []struct {
		entry, exit string
		port        int
	}{{released.ID, current.ID, toCurrent}, {current.ID, released.ID, toReleased}} {
		var d struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		require.Equal(t, http.StatusCreated, p.PostJSON("/doors", map[string]any{
			"name": tc.entry, "entry_client_id": tc.entry, "listen": listen(tc.port),
			"sources": []string{"127.0.0.0/8"}, "exit_client_id": tc.exit, "target": target,
		}, &d))
		p.WaitFor("the tunnel from "+tc.entry, 30*time.Second, func() bool {
			return p.Get("/doors/"+d.ID, &d) == http.StatusOK && d.Status == "listening"
		})
		helpers.EchoThrough(t, tc.port)
	}
}

// This tree's client refusing both ([connections]) against a released server; commands still work. A server from
// before 0.32.0 knows nothing of it: the device itself rejects the server's channels with the prefix. A newer one
// refuses by itself, and nothing reaches the device.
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
	if knowsRefusals(oldVersion(t, old)) {
		t.Run("the server refuses by itself", func(t *testing.T) {
			tunnel := "/clients/" + p.ClientID + "/tunnels?remote=" + url.QueryEscape("127.0.0.1:"+strconv.Itoa(p.TunnelEcho))
			assert.Equal(t, http.StatusConflict, p.Do(http.MethodPut, tunnel, nil, "", nil))
			assert.Equal(t, http.StatusForbidden, p.Get("/connect?client_id="+p.ClientID+"&port=22", nil))
			q := "client_id=" + p.ClientID + "&port=" + strconv.Itoa(p.Echo) + "&scheme=forward"
			for _, query := range []string{q + "&key=" + url.QueryEscape(personKey), q} {
				a := helpers.ReadAnswer(t, p.ConnectWS(query))
				assert.Equal(t, false, a["ok"], a)
				assert.Equal(t, "device_refuses", a["code"], a)
			}
			assert.Zero(t, p.ClientLogged("not allowed: [connections]"), "no tunnel was asked of the device")
			assert.Zero(t, p.ClientLogged("Rejecting a "), "no channel reached the device")
		})
		return
	}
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

// putPublicPorts sends PUT /organization/public-ports as admin and returns the status and the decoded body.
func (p pair) putPublicPorts(mode, confirm string) (int, map[string]any) {
	b, err := json.Marshal(map[string]string{"mode": mode, "confirm": confirm})
	require.NoError(p.T, err)
	req, err := http.NewRequest(http.MethodPut, p.API+"/organization/public-ports", bytes.NewReader(b))
	require.NoError(p.T, err)
	req.SetBasicAuth("admin", helpers.AdminPassword)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	require.NoError(p.T, err)
	defer res.Body.Close()
	out := map[string]any{}
	require.NoError(p.T, json.NewDecoder(res.Body).Decode(&out))
	return res.StatusCode, out
}

// listening says whether something accepts connections on a port of 127.0.0.1.
func listening(port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// A released client against this tree's server in an organization that turns public ports off (connections step 2,
// task I1): its tunnels close, it stays connected and keeps doing everything else, and when it connects again with
// its own remote configured, the remote is skipped and the client connects.
func TestReleasedClientWithPortsOff(t *testing.T) {
	old := oldDir(t)
	newServer := helpers.Build(t, filepath.Join(helpers.FindProjectRoot(t), "cmd/rportd"))
	p := pair{helpers.StartPair(t, newServer, filepath.Join(old, "rport"))}

	var ports struct {
		Mode string `json:"mode"`
	}
	require.Equal(t, http.StatusOK, p.Get("/organization/public-ports", &ports))
	require.Equal(t, "open", ports.Mode, "an organization keeps today's public ports")
	helpers.EchoThrough(t, p.OwnPort)

	// an API tunnel with an open connection
	var tun struct {
		LocalPort string `json:"lport"`
	}
	require.Equal(t, http.StatusOK, p.Do(http.MethodPut, "/clients/"+p.ClientID+"/tunnels?remote="+
		url.QueryEscape("127.0.0.1:"+strconv.Itoa(p.TunnelEcho)), nil, "", &tun))
	apiPort, err := strconv.Atoi(tun.LocalPort)
	require.NoError(t, err)
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", tun.LocalPort), 5*time.Second)
	require.NoError(t, err)
	defer conn.Close()
	_, err = conn.Write([]byte("ping"))
	require.NoError(t, err)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, err = io.ReadFull(conn, make([]byte, 4))
	require.NoError(t, err)

	t.Run("a changed IP list ends the connection it no longer allows (#55); the client keeps running", func(t *testing.T) {
		var acl struct {
			ID        string `json:"id"`
			LocalPort string `json:"lport"`
		}
		require.Equal(t, http.StatusOK, p.Do(http.MethodPut, "/clients/"+p.ClientID+"/tunnels?remote="+
			url.QueryEscape("127.0.0.1:"+strconv.Itoa(helpers.EchoServer(t)))+"&acl=127.0.0.1", nil, "", &acl))
		c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", acl.LocalPort), 5*time.Second)
		require.NoError(t, err)
		defer c.Close()
		_, err = c.Write([]byte("ping"))
		require.NoError(t, err)
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, err = io.ReadFull(c, make([]byte, 4))
		require.NoError(t, err)

		require.Equal(t, http.StatusNoContent, p.Do(http.MethodPut, "/clients/"+p.ClientID+"/tunnels/"+acl.ID+"/acl",
			strings.NewReader(`{"acl":"192.0.2.1"}`), "application/json", nil))
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, err = c.Read(make([]byte, 1))
		var ne net.Error
		require.Error(t, err)
		assert.False(t, errors.As(err, &ne) && ne.Timeout(), "the connection from 127.0.0.1 ended: %v", err)
		helpers.EchoThrough(t, p.OwnPort)
		require.Equal(t, http.StatusNoContent, p.Do(http.MethodDelete, "/clients/"+p.ClientID+"/tunnels/"+acl.ID, nil, "", nil))
	})

	t.Run("turning ports off asks for the confirmation, then closes the tunnels", func(t *testing.T) {
		code, out := p.putPublicPorts("off", "")
		require.Equal(t, http.StatusConflict, code, out)
		impact := out["meta"].(map[string]any)["impact"].(map[string]any)
		assert.Len(t, impact["tunnels"], 2, "the client's own remote and the API tunnel: %v", impact)
		code, out = p.putPublicPorts("off", impact["etag"].(string))
		require.Equal(t, http.StatusOK, code, out)
		assert.Len(t, out["data"].(map[string]any)["closed"], 2)

		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, err := conn.Read(make([]byte, 1))
		var ne net.Error
		require.Error(t, err)
		assert.False(t, errors.As(err, &ne) && ne.Timeout(), "the open connection ended: %v", err)
		p.WaitFor("the ports to close", 10*time.Second, func() bool { return !listening(p.OwnPort) && !listening(apiPort) })
	})

	checkWithPortsOff := func(t *testing.T) {
		t.Run("still connected", func(t *testing.T) {
			var c struct {
				ConnectionState string `json:"connection_state"`
			}
			require.Equal(t, http.StatusOK, p.Get("/clients/"+p.ClientID, &c))
			assert.Equal(t, "connected", c.ConnectionState)
		})
		t.Run("a command", func(t *testing.T) {
			assert.Contains(t, p.job("/clients/"+p.ClientID+"/commands", map[string]any{"command": "/usr/bin/echo procy-command"}), "procy-command")
		})
		t.Run("a script", func(t *testing.T) {
			script := base64.StdEncoding.EncodeToString([]byte("echo procy-script\n"))
			assert.Contains(t, p.job("/clients/"+p.ClientID+"/scripts", map[string]any{"script": script}), "procy-script")
		})
		t.Run("a tunnel through the API is refused", func(t *testing.T) {
			code := p.Do(http.MethodPut, "/clients/"+p.ClientID+"/tunnels?remote="+
				url.QueryEscape("127.0.0.1:"+strconv.Itoa(helpers.EchoServer(t))), nil, "", nil)
			assert.Equal(t, http.StatusForbidden, code)
		})
		t.Run("a connection without a public port works", func(t *testing.T) {
			// without a person's key: plain, also to a released client that has procy-connect
			ws := p.ConnectWS("client_id=" + p.ClientID + "&port=" + strconv.Itoa(p.Echo) + "&scheme=forward")
			a := helpers.ReadAnswer(t, ws)
			require.Equal(t, true, a["ok"], a)
			require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, []byte("procy-connect")))
			_ = ws.SetReadDeadline(time.Now().Add(10 * time.Second))
			_, msg, err := ws.ReadMessage()
			require.NoError(t, err)
			assert.Equal(t, "procy-connect", string(msg))
			ws.Close()
		})
		t.Run("no port opened, nothing rejected by the client", func(t *testing.T) {
			assert.False(t, listening(p.OwnPort))
			assert.False(t, listening(apiPort))
			assert.Zero(t, p.ClientLogged("Rejecting stream"))
			assert.Zero(t, p.ClientLogged("Unsupported protocol"))
			assert.Zero(t, p.ClientLogged("unknown request"))
		})
	}
	t.Run("after turning off", checkWithPortsOff)

	p.RestartClient()
	t.Run("connects again with its own remote configured", func(t *testing.T) {
		// the server logs it while it starts the client's tunnels, which can be after it lists the client connected
		p.WaitFor("the remote skipped", 10*time.Second, func() bool {
			b, err := os.ReadFile(p.ServerLog())
			require.NoError(t, err)
			return strings.Contains(string(b), "not started: Public ports are off in this organization.")
		})
		checkWithPortsOff(t)
	})
}

// A released client against this tree's server, which keeps tags and labels (#107): the client's configured tags are
// taken when the server first sees it; an edit on the website, also while it is offline and without an attributes
// file to send them to, is kept over what it reports at the next connect, also after the server restarted.
func TestReleasedClientKeepsServerTags(t *testing.T) {
	old := oldDir(t)
	newServer := helpers.Build(t, filepath.Join(helpers.FindProjectRoot(t), "cmd/rportd"))
	p := pair{helpers.StartPair(t, newServer, filepath.Join(old, "rport"))}
	c := p.NewClient(filepath.Join(old, "rport"), "tagged-client")
	c.Configure("") // the [client] section is written whole; tags go into it below
	conf, err := os.ReadFile(c.Conf)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(c.Conf, []byte(strings.Replace(string(conf), "[client]\n", //nolint:gosec // the test's own temporary file
		"[client]\n  tags = [\"from-device\"]\n", 1)), 0o600))
	c.Start()

	type attributes struct {
		Tags   []string          `json:"tags"`
		Labels map[string]string `json:"labels"`
	}
	path := "/clients/" + c.ID + "/attributes"
	var got attributes
	require.Equal(t, http.StatusOK, p.Get(path, &got))
	assert.Equal(t, []string{"from-device"}, got.Tags, "a new device's tags are what it reports")

	// online, without an attributes file: saved, the device just doesn't take them
	require.Equal(t, http.StatusOK, p.Do(http.MethodPut, path, strings.NewReader(`{"tags":["online-edit"],"labels":{}}`),
		"application/json", nil))
	c.WaitConnected() // the client keeps running

	c.Stop()
	p.WaitFor("the client to be offline", 60*time.Second, func() bool {
		var cl struct {
			ConnectionState string `json:"connection_state"`
		}
		return p.Get("/clients/"+c.ID+"?fields[clients]=connection_state", &cl) == http.StatusOK && cl.ConnectionState != "connected"
	})
	require.Equal(t, http.StatusOK, p.Do(http.MethodPut, path, strings.NewReader(`{"tags":["ci","linux"],"labels":{"site":"lab-1"}}`),
		"application/json", nil), "edited while offline")

	p.RestartServer()
	c.Start()
	got = attributes{}
	require.Equal(t, http.StatusOK, p.Get(path, &got))
	assert.Equal(t, attributes{Tags: []string{"ci", "linux"}, Labels: map[string]string{"site": "lab-1"}}, got,
		"the server's tags win over what the device reports")
}
