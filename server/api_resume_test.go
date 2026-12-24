package chserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pohcee/procy-server/share/tenant"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/connect"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/session"
)

// resumeDispatcher opens sessions that the device makes resumable, and records drops.
type resumeDispatcher struct {
	*sessionDispatcher
	unknown bool // the device holds no stream to attach to
	drops   []droppedHeld
}

func (d *resumeDispatcher) OpenSession(ctx context.Context, clientID string, req dispatch.SessionRequest) (*dispatch.Session, error) {
	if req.ResumeOf != "" && d.unknown {
		return nil, dispatch.ErrResumeUnknown
	}
	s, err := d.sessionDispatcher.OpenSession(ctx, clientID, req)
	if err != nil || !s.Encrypted {
		return s, err
	}
	s.Resume = true
	ch := make(chan bool, 1)
	ch <- true
	s.SetResumeResult(ch)
	return s, nil
}

func (d *resumeDispatcher) DropHeld(_ context.Context, clientID, person string, drops []session.Drop) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.drops = append(d.drops, droppedHeld{clientID: clientID, person: person, drops: drops})
	return nil
}

func (d *resumeDispatcher) dropped() []droppedHeld {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]droppedHeld(nil), d.drops...)
}

type droppedHeld struct {
	clientID, person string
	drops            []session.Drop
}

func resumeOn(c *chconfig.Config) { c.Connect.Resume = true }

func newResumeAPI(t *testing.T, change ...func(*chconfig.Config)) (*connectAPI, *resumeDispatcher) {
	a := newConnectAPI(t, change...)
	d := &resumeDispatcher{sessionDispatcher: a.sessions}
	a.al.dispatcher = d
	return a, d
}

func (a *connectAPI) resumeWS(user, query string) (*websocket.Conn, *http.Response, error) {
	u := "ws" + strings.TrimPrefix(a.server.URL, "http") + "/api/v1/ws/resume?" + query
	name, pw, token := strings.Cut(user, ":")
	if !token {
		pw = userPassword
	}
	r := &http.Request{Header: http.Header{}}
	r.SetBasicAuth(name, pw)
	ws, res, err := websocket.DefaultDialer.Dial(u, r.Header)
	if err == nil {
		a.t.Cleanup(func() { ws.Close() })
	}
	return ws, res, err
}

const resumeStream = "0123456789abcdef0123456789abcdef"

func TestConnectAnswerSaysResume(t *testing.T) {
	a, _ := newResumeAPI(t, resumeOn)
	a.echoTarget()
	ws, _, err := a.connectWS("tunnels", "client_id=c1&port=22&key="+keyParam)
	require.NoError(t, err)
	ans := readAnswer(t, ws)
	assert.EqualValues(t, 1, ans["resume"])

	// [connect] resume = false: as before
	a, _ = newResumeAPI(t)
	a.echoTarget()
	ws, _, err = a.connectWS("tunnels", "client_id=c1&port=22&key="+keyParam)
	require.NoError(t, err)
	assert.NotContains(t, readAnswer(t, ws), "resume")
}

func TestResumeWebsocket(t *testing.T) {
	a, d := newResumeAPI(t, resumeOn)
	a.echoTarget()
	ws, res, err := a.resumeWS("tunnels", "client_id=c1&port=22&scheme=ssh&key="+keyParam+"&resume_of="+resumeStream)
	require.NoError(t, err)
	assert.Equal(t, "1", res.Header.Get("Procy-Connect"))
	ans := readAnswer(t, ws)
	assert.Equal(t, true, ans["ok"], ans)
	assert.Equal(t, "device", ans["mode"])
	assert.EqualValues(t, 1, ans["resume"])
	assert.Equal(t, resumeStream, ans["resume_of"])
	got := a.sessions.opened()
	require.Len(t, got, 1)
	assert.Equal(t, resumeStream, got[0].ResumeOf)
	assert.Equal(t, "tunnels", got[0].Username)
	assert.Equal(t, connectPersonKey, got[0].PersonKey)
	assert.NotEqual(t, resumeStream, got[0].ConnectionID)

	// every check of a new connection: no access is refused, and the person's stream is dropped
	ws, _, err = a.resumeWS("tunnels", "client_id=private&port=22&key="+keyParam+"&resume_of="+resumeStream)
	require.NoError(t, err)
	assert.Equal(t, "no_access", readAnswer(t, ws)["code"])
	require.Eventually(t, func() bool { return len(d.dropped()) == 1 }, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, droppedHeld{clientID: "private", person: "tunnels",
		drops: []session.Drop{{ConnectionID: resumeStream, Code: "access_lost"}}}, d.dropped()[0])
	assert.Len(t, a.sessions.opened(), 1)

	// the device holds nothing: resume_unknown, never a new connection
	d.unknown = true
	ws, _, err = a.resumeWS("tunnels", "client_id=c1&port=22&key="+keyParam+"&resume_of="+resumeStream)
	require.NoError(t, err)
	assert.Equal(t, "resume_unknown", readAnswer(t, ws)["code"])
	assert.Len(t, a.sessions.opened(), 1)
}

func TestResumeWebsocketRefusedBeforeUpgrade(t *testing.T) {
	a, _ := newResumeAPI(t, resumeOn)
	for q, status := range map[string]int{
		"client_id=c1&port=22&key=" + keyParam:                               http.StatusBadRequest, // no resume_of
		"client_id=c1&port=22&key=" + keyParam + "&resume_of=a/b":            http.StatusBadRequest,
		"client_id=c1&port=22&resume_of=" + resumeStream:                     http.StatusBadRequest, // no key
		"client_id=c1&port=0&key=" + keyParam + "&resume_of=" + resumeStream: http.StatusBadRequest,
	} {
		_, res, err := a.resumeWS("tunnels", q)
		require.Error(t, err, q)
		assert.Equal(t, status, res.StatusCode, q)
		assert.Equal(t, "1", res.Header.Get("Procy-Connect"), q)
	}
	q := "client_id=c1&port=22&key=" + keyParam + "&resume_of=" + resumeStream
	for user, status := range map[string]int{"tunnels:wrong": http.StatusUnauthorized, "vault": http.StatusForbidden} {
		_, res, err := a.resumeWS(user, q)
		require.Error(t, err, user)
		assert.Equal(t, status, res.StatusCode, user)
	}
	var created struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodPost, "/me/tokens",
		map[string]any{"scope": authorization.APITokenRead, "name": "read"}), &created))
	_, res, err := a.resumeWS("tunnels:"+created.Token, q)
	require.Error(t, err)
	assert.Equal(t, http.StatusForbidden, res.StatusCode, "a read-only token can't attach")
	assert.Empty(t, a.sessions.opened())
}

// [connect] resume = false: /ws/resume answers 404 with Procy-Connect (procy ends its streams); [connect] disabled:
// without it, as an old server.
func TestResumeOff(t *testing.T) {
	q := "client_id=c1&port=22&key=" + keyParam + "&resume_of=" + resumeStream
	a, _ := newResumeAPI(t)
	_, res, err := a.resumeWS("tunnels", q)
	require.Error(t, err)
	assert.Equal(t, http.StatusNotFound, res.StatusCode)
	assert.Equal(t, "1", res.Header.Get("Procy-Connect"))
	var body map[string]any
	require.NoError(t, json.NewDecoder(res.Body).Decode(&body))
	assert.Equal(t, "resume_unknown", errorCode(body))

	a, _ = newResumeAPI(t, resumeOn, func(c *chconfig.Config) { c.Connect.Disabled = true })
	_, res, err = a.resumeWS("tunnels", q)
	require.Error(t, err)
	assert.Equal(t, http.StatusNotFound, res.StatusCode)
	assert.Empty(t, res.Header.Get("Procy-Connect"))
}

// An answer of 500 or more on the connect routes has a code (server_error), which command line clients before
// automatic retry don't take as final; refusals keep theirs.
func TestConnectServerErrorsHaveACode(t *testing.T) {
	a, _ := newResumeAPI(t)
	for name, tc := range map[string]struct {
		h    http.HandlerFunc
		code string
		st   int
	}{
		"no code": {func(w http.ResponseWriter, _ *http.Request) {
			a.al.jsonErrorResponse(w, http.StatusInternalServerError, errors.New("database down"))
		}, "server_error", 500},
		"plain text": {func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "boom", http.StatusBadGateway)
		}, "server_error", 502},
		"a code": {func(w http.ResponseWriter, _ *http.Request) {
			a.al.jsonErrorResponseWithErrCode(w, http.StatusServiceUnavailable, "node_updating", "later")
		}, "node_updating", 503},
		"a refusal": {func(w http.ResponseWriter, _ *http.Request) {
			a.al.jsonErrorResponse(w, http.StatusForbidden, errors.New("no"))
		}, "", 403},
	} {
		w := httptest.NewRecorder()
		connectHeader(tc.h).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		assert.Equal(t, tc.st, w.Code, name)
		assert.Equal(t, "1", w.Header().Get("Procy-Connect"), name)
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), name)
		assert.Equal(t, tc.code, errorCode(body), name)
		assert.NotContains(t, w.Body.String(), "database down", name)
	}
}

func TestCheckHeld(t *testing.T) {
	a, _ := newResumeAPI(t, resumeOn)
	ctx := storageTestCtx()
	held := []session.HeldStream{
		{ConnectionID: "s1", Person: "tunnels", Target: "127.0.0.1:22"},
		{ConnectionID: "s2", Person: "tunnels", Target: "127.0.0.1:22"},
		{ConnectionID: "s3", Person: "vault", Target: "127.0.0.1:22"},  // no tunnels permission
		{ConnectionID: "s4", Person: "nobody", Target: "127.0.0.1:22"}, // not in this organization
		{ConnectionID: "s5", Person: "tunnels", Target: "nowhere"},     // the device's word, invalid
		{ConnectionID: "s6", Person: "", Target: "127.0.0.1:22"},
		{ConnectionID: "not/an id", Person: "vault", Target: "127.0.0.1:22"}, // not a stream id: ignored
	}
	drops, err := a.al.CheckHeld(ctx, "c1", held)
	require.NoError(t, err)
	assert.ElementsMatch(t, []session.Drop{ // one code, whatever the reason
		{ConnectionID: "s3", Code: "access_lost"},
		{ConnectionID: "s4", Code: "access_lost"},
		{ConnectionID: "s5", Code: "access_lost"},
		{ConnectionID: "s6", Code: "access_lost"},
	}, drops)

	// a device without access for the person: every stream of theirs on it ends
	drops, err = a.al.CheckHeld(ctx, "private", held[:1])
	require.NoError(t, err)
	assert.Equal(t, []session.Drop{{ConnectionID: "s1", Code: "access_lost"}}, drops)

	// bounded work: past the people it checks, streams are kept this time
	var many []session.HeldStream
	for i := 0; i < heldMaxPeople+10; i++ {
		many = append(many, session.HeldStream{ConnectionID: "s" + strings.Repeat("x", i%5) + string(rune('a'+i%26)),
			Person: "person-" + string(rune('a'+i/26)) + string(rune('a'+i%26)), Target: "127.0.0.1:22"})
	}
	drops, err = a.al.CheckHeld(ctx, "c1", many)
	require.NoError(t, err)
	assert.Len(t, drops, heldMaxPeople)
}

// One process runs only so many held checks at once, and one organization only a share of them.
func TestCheckHeldSlots(t *testing.T) {
	var h heldSlots
	var releases []func()
	for i := 0; i < heldPerTenant; i++ {
		r, ok := h.take("org-a")
		require.True(t, ok)
		releases = append(releases, r)
	}
	_, ok := h.take("org-a")
	assert.False(t, ok, "one organization's share")
	for i := 0; len(releases) < heldRunning; i++ {
		r, took := h.take(tenant.ID("org-" + strconv.Itoa(i)))
		require.True(t, took)
		releases = append(releases, r)
	}
	_, ok = h.take("org-z")
	assert.False(t, ok, "the process's limit")
	for _, r := range releases {
		r()
	}
	_, ok = h.take("org-a")
	assert.True(t, ok)

	// full: the streams are kept (an error, no drops)
	a, _ := newResumeAPI(t, resumeOn)
	ctx := storageTestCtx()
	tid, _ := tenant.FromContext(ctx)
	for i := 0; i < heldPerTenant; i++ {
		_, ok := a.al.heldSlots.take(tid)
		require.True(t, ok)
	}
	drops, err := a.al.CheckHeld(ctx, "private", []session.HeldStream{{ConnectionID: "s1", Person: "tunnels", Target: "127.0.0.1:22"}})
	assert.ErrorIs(t, err, errHeldBusy)
	assert.Empty(t, drops)
}

func TestHeldChecksBounded(t *testing.T) {
	var h heldChecks
	now := time.Now()
	assert.True(t, h.begin("c1", now))
	assert.False(t, h.begin("c1", now.Add(time.Minute)), "one at a time")
	h.end("c1")
	assert.False(t, h.begin("c1", now.Add(time.Second)), "too soon")
	assert.True(t, h.begin("c1", now.Add(heldCheckEvery)))
	h.end("c1")
	assert.True(t, h.begin("c2", now.Add(time.Hour)))
	assert.NotContains(t, h.last, "c1", "forgotten")

	assert.Equal(t, []session.Drop{{ConnectionID: "a", Code: "x"}},
		onlyHeld([]session.Drop{{ConnectionID: "a", Code: "x"}, {ConnectionID: "a", Code: "y"}, {ConnectionID: "b", Code: "x"}},
			[]session.HeldStream{{ConnectionID: "a"}}), "only the device's own streams, once")
}

// put_capabilities says ResumeVersion only with [connect] resume on; else it is as before.
func TestCapabilitiesResume(t *testing.T) {
	caps := &models.Capabilities{MonitoringVersion: 1}
	cfg := &chconfig.Config{}
	off := &ClientListener{logger: testLog, server: &listenerServices{capabilities: caps, config: cfg}}
	b, err := off.capabilitiesPayload()
	require.NoError(t, err)
	before, err := json.Marshal(caps)
	require.NoError(t, err)
	assert.Equal(t, string(before), string(b))

	cfg = &chconfig.Config{}
	cfg.Connect.Resume = true
	on := &ClientListener{logger: testLog, server: &listenerServices{capabilities: caps, config: cfg}}
	b, err = on.capabilitiesPayload()
	require.NoError(t, err)
	var got models.Capabilities
	require.NoError(t, json.Unmarshal(b, &got))
	assert.Equal(t, session.ResumeVersion, got.ResumeVersion)
	assert.Equal(t, 0, caps.ResumeVersion)

	cfg.Connect.Disabled = true
	b, err = on.capabilitiesPayload()
	require.NoError(t, err)
	assert.Equal(t, string(before), string(b))
}

// An attachment of a paused connection whose person lost the tunnels permission, or the access to the device, is
// told so plainly; the status and code are those of before. A new connection keeps its messages.
func TestResumeRefusedPlainly(t *testing.T) {
	a, _ := newResumeAPI(t, resumeOn)
	q := "client_id=c1&port=22&key=" + keyParam + "&resume_of=" + resumeStream
	_, res, err := a.resumeWS("vault", q)
	require.Error(t, err)
	assert.Equal(t, http.StatusForbidden, res.StatusCode)
	var body struct {
		Errors []struct{ Code, Title string } `json:"errors"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&body))
	require.Len(t, body.Errors, 1)
	assert.Equal(t, msgNoPermissionAnymore, body.Errors[0].Title)

	ws, _, err := a.resumeWS("tunnels", "client_id=private&port=22&key="+keyParam+"&resume_of="+resumeStream)
	require.NoError(t, err)
	ans := readAnswer(t, ws)
	assert.Equal(t, "no_access", ans["code"])
	assert.Equal(t, msgNoAccessAnymore, ans["message"])

	ws, _, err = a.resumeWS("tunnels", "client_id=nosuch&port=22&key="+keyParam+"&resume_of="+resumeStream)
	require.NoError(t, err)
	ans = readAnswer(t, ws)
	assert.Equal(t, "no_access", ans["code"])
	assert.Equal(t, errConnectNoAccess.Message, ans["message"], "a device that doesn't exist isn't said to be one")

	ws, _, err = a.connectWS("tunnels", "client_id=private&port=22&key="+keyParam)
	require.NoError(t, err)
	assert.Equal(t, errConnectNoAccess.Message, readAnswer(t, ws)["message"])

	// a person without the permission, past the route (a recheck of a running attachment)
	_, _, err = a.al.connectPerson(storageTestCtx(), "vault")
	var r *connect.Refusal
	require.ErrorAs(t, attachmentRefusal(err), &r)
	assert.Equal(t, connect.CodeForbidden, r.Code)
	assert.Equal(t, msgNoPermissionAnymore, r.Message)
}
