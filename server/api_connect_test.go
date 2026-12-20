package chserver

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/dispatch"
)

// keyParam is the person key in a query.
var keyParam = url.QueryEscape(connectPersonKey)

const (
	connectPersonKey = "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"
	connectDeviceKey = "SHA256:xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
)

// sessionDispatcher opens sessions to the terminal tests' device: encrypted for clients in encrypted.
type sessionDispatcher struct {
	*dialingDispatcher
	mu        sync.Mutex
	encrypted map[string]bool
	nodeOld   map[string]bool // the node holding the client can't open sessions
	sessions  []dispatch.SessionRequest
}

func (d *sessionDispatcher) SessionsSupported(_ context.Context, clientID string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !d.nodeOld[clientID], nil
}

func (d *sessionDispatcher) OpenSession(ctx context.Context, clientID string, req dispatch.SessionRequest) (*dispatch.Session, error) {
	d.mu.Lock()
	d.sessions = append(d.sessions, req)
	enc := d.encrypted[clientID]
	d.mu.Unlock()
	if req.EndToEnd && !enc {
		return nil, dispatch.ErrDeviceOld
	}
	s, err := d.dialingDispatcher.OpenStream(ctx, clientID, req.StreamRequest)
	if err != nil {
		return nil, err
	}
	if enc {
		return &dispatch.Session{ReadWriteCloser: s, Encrypted: true, DeviceKey: connectDeviceKey}, nil
	}
	return &dispatch.Session{ReadWriteCloser: s, Reason: "device_old"}, nil
}

func (d *sessionDispatcher) opened() []dispatch.SessionRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]dispatch.SessionRequest(nil), d.sessions...)
}

type connectAPI struct {
	*terminalAPI
	sessions *sessionDispatcher
}

func newConnectAPI(t *testing.T, change ...func(*chconfig.Config)) *connectAPI {
	a := newTerminalAPI(t, change...)
	d := &sessionDispatcher{dialingDispatcher: a.device, encrypted: map[string]bool{"c1": true}}
	a.al.dispatcher = d
	c, err := a.al.clientService.GetByID(storageTestCtx(), "c1")
	require.NoError(t, err)
	c.ConnectVersion, c.DeviceKey = 1, connectDeviceKey
	return &connectAPI{terminalAPI: a, sessions: d}
}

// echoTarget makes the device's target an echo server.
func (a *connectAPI) echoTarget() {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(a.t, err)
	a.t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	a.device.mu.Lock()
	a.device.addr = l.Addr().String()
	a.device.mu.Unlock()
}

func (a *connectAPI) preflight(user, query string) (*httptest.ResponseRecorder, map[string]any) {
	a.t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/connect?"+query, nil)
	name, pw, token := strings.Cut(user, ":")
	if !token {
		pw = userPassword
	}
	req.SetBasicAuth(name, pw)
	w := httptest.NewRecorder()
	a.al.router.ServeHTTP(w, req)
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	return w, body
}

func errorCode(body map[string]any) string {
	errs, _ := body["errors"].([]any)
	if len(errs) == 0 {
		return ""
	}
	e, _ := errs[0].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func errorTitle(body map[string]any) string {
	errs, _ := body["errors"].([]any)
	if len(errs) == 0 {
		return ""
	}
	e, _ := errs[0].(map[string]any)
	title, _ := e["title"].(string)
	return title
}

func TestConnectPreflight(t *testing.T) {
	a := newConnectAPI(t)
	w, body := a.preflight("tunnels", "client_id=c1&port=22")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "1", w.Header().Get("Procy-Connect"))
	data := body["data"].(map[string]any)
	assert.EqualValues(t, 1, data["version"])
	assert.Equal(t, "c1", data["client_id"])
	assert.Equal(t, "name of c1", data["client_name"])
	assert.Equal(t, "tunnels", data["user"])
	assert.Equal(t, true, data["encrypted"])
	assert.Equal(t, connectDeviceKey, data["device_key"])
	assert.Contains(t, data, "online")

	assert.NotContains(t, data, "reason", "encrypted: no reason")

	_, body = a.preflight("tunnels", "client_id=c2&port=22")
	data = body["data"].(map[string]any)
	assert.Equal(t, false, data["encrypted"])
	assert.Equal(t, "", data["device_key"])
	assert.Equal(t, "device_old", data["reason"])

	// why not: the device's client has no key, or the node holding the device is too old (a rolling update)
	c2, err := a.al.clientService.GetByID(storageTestCtx(), "c2")
	require.NoError(t, err)
	c2.ConnectVersion = 1
	_, body = a.preflight("tunnels", "client_id=c2&port=22")
	assert.Equal(t, "device_key_missing", body["data"].(map[string]any)["reason"])
	c2.ConnectVersion = 0
	a.sessions.mu.Lock()
	a.sessions.nodeOld = map[string]bool{"c2": true}
	a.sessions.mu.Unlock()
	_, body = a.preflight("tunnels", "client_id=c2&port=22")
	assert.Equal(t, "node_old", body["data"].(map[string]any)["reason"])

	// unknown and another's device answer the same
	w1, unknown := a.preflight("tunnels", "client_id=nope&port=22")
	w2, private := a.preflight("tunnels", "client_id=private&port=22")
	for _, w := range []*httptest.ResponseRecorder{w1, w2} {
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Equal(t, "1", w.Header().Get("Procy-Connect"))
	}
	assert.Equal(t, "no_access", errorCode(unknown))
	assert.Equal(t, errorTitle(unknown), errorTitle(private))
	assert.Equal(t, errorCode(unknown), errorCode(private))

	w, _ = a.preflight("vault", "client_id=c1&port=22")
	assert.Equal(t, http.StatusForbidden, w.Code, "no tunnels permission")
	assert.Equal(t, "1", w.Header().Get("Procy-Connect"))
	w, _ = a.preflight("tunnels:wrong", "client_id=c1&port=22")
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Equal(t, "1", w.Header().Get("Procy-Connect"))

	for _, q := range []string{"client_id=c1", "client_id=c1&port=0", "client_id=c1&port=70000", "port=22", "client_id=c1&port=22&host=a/b"} {
		w, body = a.preflight("tunnels", q)
		assert.Equal(t, http.StatusBadRequest, w.Code, q)
		assert.Equal(t, "bad_request", errorCode(body), q)
	}

	// a read-only token couldn't open the connection, so the preflight refuses it as the websocket does
	var created struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodPost, "/me/tokens",
		map[string]any{"scope": authorization.APITokenRead, "name": "read"}), &created))
	w, body = a.preflight("tunnels:"+created.Token, "client_id=c1&port=22")
	assert.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	assert.Equal(t, "forbidden", errorCode(body))
	assert.Equal(t, "1", w.Header().Get("Procy-Connect"))
	// a token that may write may ask
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodPost, "/me/tokens",
		map[string]any{"scope": authorization.APITokenReadWrite, "name": "write"}), &created))
	w, _ = a.preflight("tunnels:"+created.Token, "client_id=c1&port=22")
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

// connectWS dials /ws/connect as user (name or name:password-or-token).
func (a *connectAPI) connectWS(user, query string) (*websocket.Conn, *http.Response, error) {
	u := "ws" + strings.TrimPrefix(a.server.URL, "http") + "/api/v1/ws/connect?" + query
	header := http.Header{}
	name, pw, token := strings.Cut(user, ":")
	if !token {
		pw = userPassword
	}
	r := &http.Request{Header: header}
	r.SetBasicAuth(name, pw)
	ws, res, err := websocket.DefaultDialer.Dial(u, header)
	if err == nil {
		a.t.Cleanup(func() { ws.Close() })
	}
	return ws, res, err
}

func readAnswer(t *testing.T, ws *websocket.Conn) map[string]any {
	t.Helper()
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	kind, b, err := ws.ReadMessage()
	require.NoError(t, err)
	require.Equal(t, websocket.TextMessage, kind)
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m))
	return m
}

func TestConnectWebsocket(t *testing.T) {
	a := newConnectAPI(t)
	a.echoTarget()
	ws, res, err := a.connectWS("tunnels", "client_id=c1&port=22&key="+keyParam+"&scheme=ssh")
	require.NoError(t, err)
	assert.Equal(t, "1", res.Header.Get("Procy-Connect"))
	ans := readAnswer(t, ws)
	assert.Equal(t, true, ans["ok"], ans)
	assert.Equal(t, "device", ans["mode"])
	assert.Equal(t, connectDeviceKey, ans["device_key"])
	assert.Equal(t, "tunnels", ans["user"])
	require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, []byte("ping")))
	kind, msg, err := ws.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, websocket.BinaryMessage, kind)
	assert.Equal(t, "ping", string(msg))

	got := a.sessions.opened()
	require.Len(t, got, 1)
	assert.Equal(t, "127.0.0.1", got[0].Host, "host defaults to 127.0.0.1")
	assert.Equal(t, 22, got[0].Port)
	assert.Equal(t, "ssh", got[0].Scheme)
	assert.Equal(t, "tunnels", got[0].Username)
	assert.Equal(t, connectPersonKey, got[0].PersonKey)
	assert.Equal(t, ans["connection_id"], got[0].ConnectionID)
	assert.NotEmpty(t, got[0].SourceIP)

	// an old device, plain, and with end_to_end refused
	ws, _, err = a.connectWS("tunnels", "client_id=c2&port=22&key="+keyParam+"&scheme=ssh")
	require.NoError(t, err)
	ans = readAnswer(t, ws)
	assert.Equal(t, "server", ans["mode"])
	assert.Equal(t, "device_old", ans["reason"])
	ws, _, err = a.connectWS("tunnels", "client_id=c2&port=22&key="+keyParam+"&scheme=ssh&end_to_end=1")
	require.NoError(t, err)
	ans = readAnswer(t, ws)
	assert.Equal(t, false, ans["ok"])
	assert.Equal(t, "device_old", ans["code"])

	// no access: refused in the answer, nothing opened
	n := len(a.sessions.opened())
	ws, _, err = a.connectWS("tunnels", "client_id=private&port=22&key="+keyParam)
	require.NoError(t, err)
	assert.Equal(t, "no_access", readAnswer(t, ws)["code"])
	assert.Len(t, a.sessions.opened(), n)
}

func TestConnectWebsocketRefusedBeforeUpgrade(t *testing.T) {
	a := newConnectAPI(t)
	for user, status := range map[string]int{"tunnels:wrong": http.StatusUnauthorized, "vault": http.StatusForbidden} {
		_, res, err := a.connectWS(user, "client_id=c1&port=22")
		require.Error(t, err, user)
		require.NotNil(t, res, user)
		assert.Equal(t, status, res.StatusCode, user)
		assert.Equal(t, "1", res.Header.Get("Procy-Connect"), user)
	}
	var created struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodPost, "/me/tokens",
		map[string]any{"scope": authorization.APITokenRead, "name": "read"}), &created))
	_, res, err := a.connectWS("tunnels:"+created.Token, "client_id=c1&port=22")
	require.Error(t, err)
	assert.Equal(t, http.StatusForbidden, res.StatusCode, "a read-only token can't connect")
	assert.Equal(t, "1", res.Header.Get("Procy-Connect"))
	var refused map[string]any
	require.NoError(t, json.NewDecoder(res.Body).Decode(&refused))
	assert.Equal(t, "forbidden", errorCode(refused))
	assert.Empty(t, a.sessions.opened())

	// bad parameters: before the upgrade
	for _, q := range []string{"client_id=c1&port=0", "client_id=c1&port=22&key=sha256:x", "client_id=c1&port=22&scheme=" + strings.Repeat("s", 51)} {
		_, res, err := a.connectWS("tunnels", q)
		require.Error(t, err, q)
		assert.Equal(t, http.StatusBadRequest, res.StatusCode, q)
	}
}

func TestConnectDisabledLooksOld(t *testing.T) {
	a := newConnectAPI(t, func(c *chconfig.Config) { c.Connect.Disabled = true })
	w, _ := a.preflight("tunnels", "client_id=c1&port=22")
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Empty(t, w.Header().Get("Procy-Connect"))
	_, res, err := a.connectWS("tunnels", "client_id=c1&port=22")
	require.Error(t, err)
	assert.Equal(t, http.StatusNotFound, res.StatusCode)
	assert.Empty(t, res.Header.Get("Procy-Connect"))
}

// Losing the tunnels permission ends an open connection at the next check.
func TestConnectRecheckEnds(t *testing.T) {
	a := newConnectAPI(t)
	a.echoTarget()
	a.al.connectOptions.RecheckEvery = 50 * time.Millisecond
	ws, _, err := a.connectWS("tunnels", "client_id=c1&port=22&key="+keyParam)
	require.NoError(t, err)
	require.Equal(t, true, readAnswer(t, ws)["ok"])
	a.users.mu.Lock()
	a.users.groups["tunnels"] = []string{"vault"}
	a.users.mu.Unlock()
	end := readAnswer(t, ws)
	assert.Equal(t, "end", end["type"])
	assert.Equal(t, "access_lost", end["code"])
}

// A connection open past its sign-in's lifetime goes on while the sign-in is valid: the check extends it (as for
// terminals), also for an organization's token that procy got from POST /me/organization.
func TestConnectOutlivesTheToken(t *testing.T) {
	a := newConnectAPI(t)
	a.echoTarget()
	a.al.connectOptions.RecheckEvery = 50 * time.Millisecond
	token, id := a.login("tunnels") // a minute of life
	u := "ws" + strings.TrimPrefix(a.server.URL, "http") + "/api/v1/ws/connect?client_id=c1&port=22&key=" + keyParam
	ws, _, err := websocket.DefaultDialer.Dial(u, http.Header{"Authorization": {"Bearer " + token}})
	require.NoError(t, err)
	defer ws.Close()
	require.Equal(t, true, readAnswer(t, ws)["ok"])
	time.Sleep(300 * time.Millisecond)
	require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, []byte("still")))
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	kind, msg, err := ws.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, websocket.BinaryMessage, kind)
	assert.Equal(t, "still", string(msg))
	found, s, err := a.al.apiSessions.Get(storageTestCtx(), id)
	require.NoError(t, err)
	require.True(t, found)
	assert.Greater(t, time.Until(s.ExpiresAt), 9*time.Minute, "the check extended the sign-in past its minute")
	// a sign-out ends it
	require.NoError(t, a.al.apiSessions.Delete(storageTestCtx(), id))
	for {
		_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
		kind, b, err := ws.ReadMessage()
		require.NoError(t, err)
		if kind == websocket.TextMessage {
			assert.Contains(t, string(b), `"signed_out"`)
			break
		}
	}
}
