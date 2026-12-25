package connect

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/session"
)

// resumableSession opens encrypted sessions that the node offered to make resumable (Session.Resume), and whose
// device answers result (nil: no answer yet).
func resumableSession(b *fakeBackend, result *bool) func(dispatch.SessionRequest) (*dispatch.Session, error) {
	return func(dispatch.SessionRequest) (*dispatch.Session, error) {
		d := newFakeDevice(true)
		b.device = d
		s := &dispatch.Session{ReadWriteCloser: d.serverEnd, Encrypted: true, DeviceKey: "SHA256:dev", Resume: true}
		if result != nil {
			ch := make(chan bool, 1)
			ch <- *result
			close(ch)
			s.SetResumeResult(ch)
		} else {
			s.SetResumeResult(make(chan bool))
		}
		return s, nil
	}
}

func ptr(b bool) *bool { return &b }

func readRaw(t *testing.T, ws *websocket.Conn) string {
	t.Helper()
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		kind, b, err := ws.ReadMessage()
		require.NoError(t, err)
		if kind == websocket.TextMessage {
			return string(b)
		}
	}
}

// Without resuming, the answer is byte for byte as before: an old procy and an old server see nothing new.
func TestAnswerWithoutResumeUnchanged(t *testing.T) {
	for name, tc := range map[string]struct {
		resume  bool
		session func(*fakeBackend) func(dispatch.SessionRequest) (*dispatch.Session, error)
	}{
		"process off": {false, func(b *fakeBackend) func(dispatch.SessionRequest) (*dispatch.Session, error) {
			return resumableSession(b, ptr(true))
		}},
		"node didn't say": {true, func(b *fakeBackend) func(dispatch.SessionRequest) (*dispatch.Session, error) {
			return deviceSession(b, true)
		}},
		"neither": {false, func(b *fakeBackend) func(dispatch.SessionRequest) (*dispatch.Session, error) {
			return deviceSession(b, true)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			b := &fakeBackend{}
			b.session = tc.session(b)
			ws := serve(t, b, testRequest(false), Options{Resume: tc.resume})
			got := readRaw(t, ws)
			want := `{"type":"answer","v":1,"ok":true,"mode":"device","client_id":"c1","client_name":"erp-gateway",` +
				`"user":"jason","device_key":"SHA256:dev","connection_id":"` + b.sessionReq.ConnectionID + `"}`
			assert.Equal(t, want, got)
		})
	}

	// mode server: never resume
	b := &fakeBackend{}
	b.session = func(dispatch.SessionRequest) (*dispatch.Session, error) {
		d := newFakeDevice(false)
		b.device = d
		return &dispatch.Session{ReadWriteCloser: d.serverEnd, Reason: "device_old", Resume: true}, nil
	}
	a := readJSON(t, serve(t, b, testRequest(false), Options{Resume: true}))
	assert.Equal(t, "server", a["mode"])
	assert.NotContains(t, a, "resume")
}

func TestAnswerResume(t *testing.T) {
	b := &fakeBackend{}
	b.session = resumableSession(b, ptr(true))
	a := readJSON(t, serve(t, b, testRequest(false), Options{Resume: true}))
	assert.EqualValues(t, 1, a["resume"])
	assert.NotContains(t, a, "resume_of")
	assert.False(t, b.sessionReq.ResumeOf != "")
}

// The server's stop pauses a connection the device made resumable, and ends the others as before.
func TestStopPausesResumable(t *testing.T) {
	for _, tc := range []struct {
		result *bool
		want   string
	}{{ptr(true), "pause"}, {ptr(false), "end"}, {nil, "end"}} {
		b := &fakeBackend{}
		b.session = resumableSession(b, tc.result)
		stopping := make(chan struct{})
		ws := serve(t, b, testRequest(false), Options{Resume: true, Stopping: stopping})
		readJSON(t, ws)
		time.Sleep(50 * time.Millisecond) // the result is read
		close(stopping)
		m := readJSON(t, ws)
		assert.Equal(t, tc.want, m["type"])
		assert.Equal(t, "server_stopping", m["code"])
		_, _, err := ws.ReadMessage()
		var ce *websocket.CloseError
		require.ErrorAs(t, err, &ce)
		assert.Equal(t, websocket.CloseNormalClosure, ce.Code)
		assert.Empty(t, b.dropped(), "a stop drops nothing")
	}
}

// brokenStream is a session whose way through the device breaks with err.
type brokenStream struct {
	r *io.PipeReader
	w *io.PipeWriter
}

func (s brokenStream) Read(p []byte) (int, error)  { return s.r.Read(p) }
func (s brokenStream) Write(p []byte) (int, error) { return len(p), nil }
func (s brokenStream) Close() error                { return s.r.Close() }

// When the way through the device breaks, a resumable connection is paused, and any other ends with device_offline,
// which no procy takes as final (device_gone stopped procy forward before automatic retry).
func TestDeviceBreak(t *testing.T) {
	for _, tc := range []struct {
		result   *bool
		err      error
		kind     string
		code     string
		resume   bool
		encrypts bool
	}{
		{ptr(true), errors.New("stream reset"), "pause", "device_reconnecting", true, true},
		{ptr(true), dispatch.ErrClientNotConnected, "pause", "device_reconnecting", true, true},
		{ptr(false), errors.New("stream reset"), "end", "device_offline", true, true},
		{nil, dispatch.ErrClientNotConnected, "end", "device_offline", false, true},
		{nil, errors.New("stream reset"), "end", "device_offline", false, false},
	} {
		b := &fakeBackend{}
		r, w := io.Pipe()
		b.session = func(dispatch.SessionRequest) (*dispatch.Session, error) {
			s := &dispatch.Session{ReadWriteCloser: brokenStream{r, w}, Encrypted: tc.encrypts, Resume: tc.resume}
			if tc.result != nil {
				ch := make(chan bool, 1)
				ch <- *tc.result
				s.SetResumeResult(ch)
			}
			return s, nil
		}
		ws := serve(t, b, testRequest(false), Options{Resume: true})
		readJSON(t, ws)
		time.Sleep(50 * time.Millisecond)
		_ = w.CloseWithError(tc.err)
		m := readJSON(t, ws)
		assert.Equal(t, tc.kind, m["type"], "%v", tc)
		assert.Equal(t, tc.code, m["code"], "%v", tc)
		assert.NotEmpty(t, m["message"])
	}
}

// A recheck's refusal of a resumable connection ends it, and asks the device to drop the stream.
func TestRecheckDropsHeld(t *testing.T) {
	for _, tc := range []struct {
		result *bool
		person string
	}{{ptr(true), ""}, {nil, "jason"}} {
		b := &fakeBackend{}
		b.session = resumableSession(b, tc.result)
		ws := serve(t, b, testRequest(false), Options{Resume: true, RecheckEvery: 20 * time.Millisecond})
		a := readJSON(t, ws)
		time.Sleep(50 * time.Millisecond)
		b.setRecheck(&Refusal{Code: CodeNoAccess})
		e := readJSON(t, ws)
		assert.Equal(t, "end", e["type"])
		assert.Equal(t, "access_lost", e["code"])
		require.Eventually(t, func() bool { return len(b.dropped()) == 1 }, 2*time.Second, 10*time.Millisecond)
		assert.Equal(t, droppedHeld{"c1", tc.person, []session.Drop{{ConnectionID: a["connection_id"].(string), Code: "access_lost"}}},
			b.dropped()[0], "the person is vouched for only once the device said the stream is this connection's")
	}

	// a connection that isn't resumable drops nothing
	b := &fakeBackend{}
	b.session = deviceSession(b, true)
	ws := serve(t, b, testRequest(false), Options{Resume: true, RecheckEvery: 20 * time.Millisecond})
	readJSON(t, ws)
	b.setRecheck(&Refusal{Code: CodeNoAccess})
	assert.Equal(t, "end", readJSON(t, ws)["type"])
	time.Sleep(50 * time.Millisecond)
	assert.Empty(t, b.dropped())
}

func resumeRequest(of string) Request {
	r := testRequest(false)
	r.Session.ResumeOf = of
	return r
}

const streamID = "0123456789abcdef0123456789abcdef"

func TestResume(t *testing.T) {
	b := &fakeBackend{}
	b.session = resumableSession(b, ptr(true))
	ws := serve(t, b, resumeRequest(streamID), Options{Resume: true})
	a := readJSON(t, ws)
	assert.Equal(t, true, a["ok"])
	assert.Equal(t, "device", a["mode"])
	assert.EqualValues(t, 1, a["resume"])
	assert.Equal(t, streamID, a["resume_of"])
	assert.NotEqual(t, streamID, a["connection_id"], "an attachment has an id of its own")
	assert.Equal(t, a["connection_id"], b.sessionReq.ConnectionID)
	assert.Equal(t, streamID, b.sessionReq.ResumeOf)
}

func TestResumeRefusals(t *testing.T) {
	refused := func(t *testing.T, b *fakeBackend, req Request, o Options) map[string]any {
		t.Helper()
		ws := serve(t, b, req, o)
		a := readJSON(t, ws)
		assert.Equal(t, false, a["ok"])
		return a
	}
	never := func(dispatch.SessionRequest) (*dispatch.Session, error) { panic("opened") }
	on := Options{Resume: true}

	a := refused(t, &fakeBackend{session: never}, resumeRequest(streamID), Options{})
	assert.Equal(t, "resume_unknown", a["code"], "a process that doesn't serve resumes")
	a = refused(t, &fakeBackend{session: never}, resumeRequest("not/an id"), on)
	assert.Equal(t, "bad_request", a["code"])
	noKey := resumeRequest(streamID)
	noKey.Session.PersonKey = ""
	a = refused(t, &fakeBackend{session: never}, noKey, on)
	assert.Equal(t, "bad_request", a["code"])

	// never a new connection, never plain
	b := &fakeBackend{session: func(dispatch.SessionRequest) (*dispatch.Session, error) { return nil, dispatch.ErrStreamUnsupported }}
	a = refused(t, b, resumeRequest(streamID), on)
	assert.Equal(t, "node_updating", a["code"])
	assert.Equal(t, 0, b.streamCalls())
	b = &fakeBackend{session: func(dispatch.SessionRequest) (*dispatch.Session, error) { return nil, dispatch.ErrResumeUnknown }}
	assert.Equal(t, "resume_unknown", refused(t, b, resumeRequest(streamID), on)["code"])
	b = &fakeBackend{}
	b.session = deviceSession(b, true) // a node that didn't make it an attachment
	assert.Equal(t, "resume_unknown", refused(t, b, resumeRequest(streamID), on)["code"])
	b = &fakeBackend{}
	b.session = deviceSession(b, false)
	assert.Equal(t, "resume_unknown", refused(t, b, resumeRequest(streamID), on)["code"])
	assert.Empty(t, b.dropped())
}

// A refused attempt drops the stream only for refusals of the person, and only of this person's streams; other
// refusals leave it to the held check.
func TestResumeRefusedDrops(t *testing.T) {
	never := func(dispatch.SessionRequest) (*dispatch.Session, error) { panic("opened") }
	for refusal, drop := range map[error]string{
		&Refusal{Code: CodeNoAccess}:          "access_lost",
		&Refusal{Code: CodeUnauthorized}:      "signed_out",
		&Refusal{Code: CodeRestrictedTunnels}: "access_lost",
		&Refusal{Code: CodeTransferLimit}:     "transfer_limit",
		&Refusal{Code: CodeDevicePaused}:      "device_paused",
		&Refusal{Code: CodeDeviceOffline}:     "",
		errors.New("database down"):           "",
	} {
		b := &fakeBackend{session: never, recheckErr: refusal}
		ws := serve(t, b, resumeRequest(streamID), Options{Resume: true})
		assert.Equal(t, false, readJSON(t, ws)["ok"])
		_, _, _ = ws.ReadMessage()
		if drop == "" {
			assert.Empty(t, b.dropped(), "%v", refusal)
			continue
		}
		require.Eventually(t, func() bool { return len(b.dropped()) == 1 }, 2*time.Second, 10*time.Millisecond)
		assert.Equal(t, droppedHeld{"c1", "jason", []session.Drop{{ConnectionID: streamID, Code: drop}}}, b.dropped()[0],
			"only if the device knows the stream as this person's")
	}
}

func TestResumeAttempts(t *testing.T) {
	att := NewAttempts(3, 0)
	now := time.Now()
	att.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		assert.True(t, att.allow("org-a", "jason", "s1"))
	}
	assert.False(t, att.allow("org-a", "jason", "s1"))
	assert.True(t, att.allow("org-a", "jason", "s2"), "per stream")
	assert.True(t, att.allow("org-a", "ann", "s1"), "per person")
	assert.True(t, att.allow("org-b", "jason", "s1"), "per organization")
	now = now.Add(time.Minute)
	assert.True(t, att.allow("org-a", "jason", "s1"), "a new minute")

	// a person may try only so many streams a minute; others aren't affected
	for i := 1; i < attemptsPerUser; i++ {
		require.True(t, att.allow("org-a", "jason", streamN(i)))
	}
	assert.False(t, att.allow("org-a", "jason", "one-more"))
	assert.True(t, att.allow("org-a", "jason", "s1"), "a stream counted already")
	assert.True(t, att.allow("org-a", "ann", "s9"))
	assert.LessOrEqual(t, len(att.counts), attemptsMax)

	// through Serve: counted once the checks passed; limit then
	b := &fakeBackend{session: func(dispatch.SessionRequest) (*dispatch.Session, error) { return nil, dispatch.ErrResumeUnknown }}
	o := Options{Resume: true, Attempts: NewAttempts(2, 0)}
	for i := 0; i < 2; i++ {
		assert.Equal(t, "resume_unknown", readJSON(t, serve(t, b, resumeRequest(streamID), o))["code"])
	}
	assert.Equal(t, "limit", readJSON(t, serve(t, b, resumeRequest(streamID), o))["code"])
}

// The server's stop waits until the connections said so and procy closed; connections after it are refused.
func TestStopperWaits(t *testing.T) {
	b := &fakeBackend{}
	b.session = resumableSession(b, ptr(true))
	st := NewStopper()
	o := Options{Resume: true, Stopper: st}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := Upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		Serve(r.Context(), ws, b, testRequest(false), o)
	}))
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	ws, _, err := websocket.DefaultDialer.Dial(url, nil)
	require.NoError(t, err)
	defer ws.Close()
	readJSON(t, ws)
	time.Sleep(50 * time.Millisecond)

	stopped := make(chan struct{})
	go func() {
		st.Stop(5 * time.Second)
		close(stopped)
	}()
	m := readJSON(t, ws)
	assert.Equal(t, "pause", m["type"])
	assert.Equal(t, "server_stopping", m["code"])
	select {
	case <-stopped:
		t.Fatal("the stop didn't wait for procy's close")
	case <-time.After(100 * time.Millisecond):
	}
	_, _, err = ws.ReadMessage() // the server's close
	require.Error(t, err)
	_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("the stop still waits")
	}

	ws2, _, err := websocket.DefaultDialer.Dial(url, nil)
	require.NoError(t, err)
	defer ws2.Close()
	a := readJSON(t, ws2)
	assert.Equal(t, false, a["ok"])
	assert.Equal(t, "server_stopping", a["code"])

	// a stop with nothing open, and twice, returns at once
	start := time.Now()
	NewStopper().Stop(time.Second)
	st.Stop(time.Second)
	assert.Less(t, time.Since(start), 500*time.Millisecond)
}
