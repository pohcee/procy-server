package connect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/session"
)

// fakeBackend opens sessions as told, and refuses rechecks with recheckErr.
type fakeBackend struct {
	mu         sync.Mutex
	recheckErr error
	rechecks   int

	session    func(req dispatch.SessionRequest) (*dispatch.Session, error)
	streams    int // OpenStream calls
	sessionReq dispatch.SessionRequest
	device     *fakeDevice
	drops      []droppedHeld
}

type droppedHeld struct {
	clientID, person string
	drops            []session.Drop
}

func (b *fakeBackend) DropHeld(_ context.Context, clientID, person string, drops []session.Drop) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.drops = append(b.drops, droppedHeld{clientID, person, drops})
	return nil
}

func (b *fakeBackend) dropped() []droppedHeld {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]droppedHeld(nil), b.drops...)
}

func (b *fakeBackend) Recheck(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rechecks++
	return b.recheckErr
}

func (b *fakeBackend) setRecheck(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recheckErr = err
}

func (b *fakeBackend) OpenSession(_ context.Context, _ string, req dispatch.SessionRequest) (*dispatch.Session, error) {
	b.mu.Lock()
	b.sessionReq = req
	f := b.session
	b.mu.Unlock()
	return f(req)
}

func (b *fakeBackend) OpenStream(context.Context, string, dispatch.StreamRequest) (io.ReadWriteCloser, error) {
	b.mu.Lock()
	b.streams++
	b.mu.Unlock()
	d := newFakeDevice(false)
	b.device = d
	return d.serverEnd, nil
}

func (b *fakeBackend) streamCalls() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.streams
}

// fakeDevice is the device's side of a session over TCP loopback (half-close works there).
type fakeDevice struct {
	serverEnd io.ReadWriteCloser
	deviceEnd *net.TCPConn
}

// plainEnd hides CloseWrite, as a plain session's stream does.
type plainEnd struct{ io.ReadWriteCloser }

func newFakeDevice(halfClose bool) *fakeDevice {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	defer l.Close()
	c := make(chan net.Conn, 1)
	go func() {
		a, _ := l.Accept()
		c <- a
	}()
	s, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		panic(err)
	}
	d := &fakeDevice{deviceEnd: (<-c).(*net.TCPConn)}
	if halfClose {
		d.serverEnd = s.(*net.TCPConn)
	} else {
		d.serverEnd = plainEnd{s}
	}
	return d
}

func deviceSession(b *fakeBackend, encrypted bool) func(dispatch.SessionRequest) (*dispatch.Session, error) {
	return func(dispatch.SessionRequest) (*dispatch.Session, error) {
		d := newFakeDevice(encrypted)
		b.device = d
		if encrypted {
			return &dispatch.Session{ReadWriteCloser: d.serverEnd, Encrypted: true, DeviceKey: "SHA256:dev"}, nil
		}
		return &dispatch.Session{ReadWriteCloser: d.serverEnd, Reason: "device_old"}, nil
	}
}

const personKey = "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"

func testRequest(endToEnd bool) Request {
	return Request{
		Tenant: "org-a", Username: "robin", ClientID: "c1", ClientName: "erp-gateway",
		Session: dispatch.SessionRequest{
			StreamRequest: dispatch.StreamRequest{Host: "127.0.0.1", Port: 22, Scheme: "ssh"},
			Username:      "robin", PersonKey: personKey, EndToEnd: endToEnd,
		},
	}
}

func fastOptions() Options {
	return Options{RecheckEvery: 20 * time.Millisecond, PingEvery: 20 * time.Millisecond, Silence: 300 * time.Millisecond}
}

// serve starts a websocket server serving one connection per request with b; it returns a dialed client.
func serve(t *testing.T, b Backend, req Request, o Options) *websocket.Conn {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := Upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		Serve(r.Context(), ws, b, req, o)
	}))
	t.Cleanup(srv.Close)
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	require.NoError(t, err)
	t.Cleanup(func() { ws.Close() })
	return ws
}

func readJSON(t *testing.T, ws *websocket.Conn) map[string]any {
	t.Helper()
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		kind, b, err := ws.ReadMessage()
		require.NoError(t, err)
		if kind == websocket.TextMessage {
			var m map[string]any
			require.NoError(t, json.Unmarshal(b, &m))
			return m
		}
	}
}

func TestAnswerDevice(t *testing.T) {
	b := &fakeBackend{}
	b.session = deviceSession(b, true)
	ws := serve(t, b, testRequest(false), Options{})
	a := readJSON(t, ws)
	assert.Equal(t, "answer", a["type"])
	assert.EqualValues(t, 1, a["v"])
	assert.Equal(t, true, a["ok"])
	assert.Equal(t, "device", a["mode"])
	assert.Equal(t, "SHA256:dev", a["device_key"])
	assert.Equal(t, "c1", a["client_id"])
	assert.Equal(t, "erp-gateway", a["client_name"])
	assert.Equal(t, "robin", a["user"])
	assert.NotEmpty(t, a["connection_id"])
	assert.Equal(t, a["connection_id"], b.sessionReq.ConnectionID, "the session is recorded under it")

	require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, []byte("to device")))
	got := make([]byte, 9)
	_, err := io.ReadFull(b.device.deviceEnd, got)
	require.NoError(t, err)
	assert.Equal(t, "to device", string(got))
	_, err = b.device.deviceEnd.Write([]byte("to person"))
	require.NoError(t, err)
	kind, msg, err := ws.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, websocket.BinaryMessage, kind)
	assert.Equal(t, "to person", string(msg))
}

func TestAnswerServer(t *testing.T) {
	b := &fakeBackend{}
	b.session = deviceSession(b, false)
	ws := serve(t, b, testRequest(false), Options{})
	a := readJSON(t, ws)
	assert.Equal(t, true, a["ok"])
	assert.Equal(t, "server", a["mode"])
	assert.Equal(t, "device_old", a["reason"])
	assert.Empty(t, a["device_key"])
}

func TestAnswerCodes(t *testing.T) {
	for err, code := range map[error]string{
		dispatch.ErrDeviceOld:          "device_old",
		dispatch.ErrClientNotConnected: "device_offline",
		dispatch.ErrTargetNotAllowed:   "not_allowed",
		dispatch.ErrTargetUnreachable:  "unreachable",

		errors2.APIError{HTTPStatus: http.StatusBadRequest, Message: "invalid host"}:                           "bad_request",
		errors2.APIError{HTTPStatus: http.StatusForbidden, ErrCode: "ERR_CODE_TRANSFER_LIMIT", Message: "cap"}: "transfer_limit",
		&Refusal{Code: CodeNoAccess, Message: "no"}:                                                            "no_access",

		errors.New("database down"): "server_error",
	} {
		b := &fakeBackend{session: func(dispatch.SessionRequest) (*dispatch.Session, error) { return nil, err }}
		ws := serve(t, b, testRequest(false), Options{})
		a := readJSON(t, ws)
		assert.Equal(t, false, a["ok"], code)
		assert.Equal(t, code, a["code"])
		assert.NotEmpty(t, a["message"], code)
		_, _, rerr := ws.ReadMessage()
		var ce *websocket.CloseError
		require.ErrorAs(t, rerr, &ce, code)
		assert.Equal(t, websocket.CloseNormalClosure, ce.Code)
	}

	// a refusal of the first check: nothing is opened
	b := &fakeBackend{recheckErr: &Refusal{Code: CodeRestrictedTunnels, Message: "use procy tunnel"}}
	b.session = func(dispatch.SessionRequest) (*dispatch.Session, error) { panic("opened") }
	a := readJSON(t, serve(t, b, testRequest(false), Options{}))
	assert.Equal(t, "restricted_tunnels", a["code"])

	// end_to_end and a node too old
	b = &fakeBackend{session: func(dispatch.SessionRequest) (*dispatch.Session, error) { return nil, dispatch.ErrStreamUnsupported }}
	a = readJSON(t, serve(t, b, testRequest(true), Options{}))
	assert.Equal(t, "node_updating", a["code"])
}

func TestNodeOldFallsBackPlain(t *testing.T) {
	b := &fakeBackend{session: func(dispatch.SessionRequest) (*dispatch.Session, error) { return nil, dispatch.ErrStreamUnsupported }}
	ws := serve(t, b, testRequest(false), Options{})
	a := readJSON(t, ws)
	assert.Equal(t, true, a["ok"])
	assert.Equal(t, "server", a["mode"])
	assert.Equal(t, "node_old", a["reason"])
	assert.Equal(t, 1, b.streamCalls())
}

func TestEndToEndNeverPlain(t *testing.T) {
	for _, s := range []func(*fakeBackend) func(dispatch.SessionRequest) (*dispatch.Session, error){
		func(*fakeBackend) func(dispatch.SessionRequest) (*dispatch.Session, error) {
			return func(dispatch.SessionRequest) (*dispatch.Session, error) { return nil, dispatch.ErrStreamUnsupported }
		},
		func(*fakeBackend) func(dispatch.SessionRequest) (*dispatch.Session, error) {
			return func(dispatch.SessionRequest) (*dispatch.Session, error) { return nil, dispatch.ErrDeviceOld }
		},
		func(b *fakeBackend) func(dispatch.SessionRequest) (*dispatch.Session, error) {
			return deviceSession(b, false) // a node that answers plain anyway
		},
	} {
		b := &fakeBackend{}
		b.session = s(b)
		a := readJSON(t, serve(t, b, testRequest(true), Options{}))
		assert.Equal(t, false, a["ok"])
		assert.Contains(t, []string{"node_updating", "device_old"}, a["code"])
		assert.Equal(t, 0, b.streamCalls())
		assert.True(t, b.sessionReq.EndToEnd)
	}
}

func TestRecheckEnds(t *testing.T) {
	for in, want := range map[error]string{
		&Refusal{Code: CodeUnauthorized}:      "signed_out",
		&Refusal{Code: CodeForbidden}:         "access_lost",
		&Refusal{Code: CodeNoAccess}:          "access_lost",
		&Refusal{Code: CodeRestrictedTunnels}: "access_lost",
		&Refusal{Code: CodeTransferLimit}:     "transfer_limit",
		&Refusal{Code: CodeDeviceOffline}:     "device_offline",
	} {
		b := &fakeBackend{}
		b.session = deviceSession(b, true)
		ws := serve(t, b, testRequest(false), fastOptions())
		require.Equal(t, true, readJSON(t, ws)["ok"])
		start := time.Now()
		b.setRecheck(in)
		e := readJSON(t, ws)
		assert.Equal(t, "end", e["type"])
		assert.Equal(t, want, e["code"])
		assert.Less(t, time.Since(start), time.Second)
		_, _, err := ws.ReadMessage()
		var ce *websocket.CloseError
		require.ErrorAs(t, err, &ce)
		assert.Equal(t, websocket.CloseNormalClosure, ce.Code)
		// the device's end is closed
		_ = b.device.deviceEnd.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, err = b.device.deviceEnd.Read(make([]byte, 1))
		assert.ErrorIs(t, err, io.EOF)
	}
}

// A check that fails for another reason (the database is away) a few times doesn't end the connection.
func TestRecheckTransientKeeps(t *testing.T) {
	b := &fakeBackend{}
	b.session = deviceSession(b, true)
	o := fastOptions()
	o.RecheckEvery = 50 * time.Millisecond
	ws := serve(t, b, testRequest(false), o)
	require.Equal(t, true, readJSON(t, ws)["ok"])
	for i := 0; i < 3; i++ { // one or two failures, then a success: the count starts again
		b.setRecheck(errors.New("database down"))
		time.Sleep(60 * time.Millisecond)
		b.setRecheck(nil)
		time.Sleep(70 * time.Millisecond)
		require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, []byte("k"))) // within Silence
		_ = b.device.deviceEnd.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, err := io.ReadFull(b.device.deviceEnd, make([]byte, 1))
		require.NoError(t, err)
	}
	require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, []byte("x")))
	got := make([]byte, 1)
	_ = b.device.deviceEnd.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, err := io.ReadFull(b.device.deviceEnd, got)
	require.NoError(t, err)
}

// Checks that keep failing end the connection with server_error after RecheckFailures in a row.
func TestRecheckFailingEnds(t *testing.T) {
	b := &fakeBackend{}
	b.session = deviceSession(b, true)
	ws := serve(t, b, testRequest(false), fastOptions())
	require.Equal(t, true, readJSON(t, ws)["ok"])
	b.setRecheck(errors.New("database down"))
	e := readJSON(t, ws)
	assert.Equal(t, "end", e["type"])
	assert.Equal(t, CodeServerError, e["code"])
	b.mu.Lock()
	assert.GreaterOrEqual(t, b.rechecks, 1+RecheckFailures)
	b.mu.Unlock()
}

// hangingBackend's rechecks after the first hang until their context ends.
type hangingBackend struct {
	*fakeBackend
	calls atomic.Int32
}

func (b *hangingBackend) Recheck(ctx context.Context) error {
	if b.calls.Add(1) == 1 {
		return nil
	}
	if _, ok := ctx.Deadline(); !ok {
		select {} // hangs: no deadline
	}
	<-ctx.Done()
	return ctx.Err()
}

// A recheck that hangs is given up after RecheckTimeout, and counts as a failure; pings and stopping keep working.
func TestRecheckHangingEnds(t *testing.T) {
	fb := &fakeBackend{}
	fb.session = deviceSession(fb, true)
	b := &hangingBackend{fakeBackend: fb}
	o := fastOptions()
	o.RecheckTimeout = 30 * time.Millisecond
	ws := serve(t, b, testRequest(false), o)
	require.Equal(t, true, readJSON(t, ws)["ok"])
	e := readJSON(t, ws)
	assert.Equal(t, CodeServerError, e["code"])
}

func TestEOF(t *testing.T) {
	t.Run("device", func(t *testing.T) {
		b := &fakeBackend{}
		b.session = deviceSession(b, true)
		ws := serve(t, b, testRequest(false), Options{})
		readJSON(t, ws)
		require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, []byte("last")))
		require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"eof"}`)))
		got, err := io.ReadAll(b.device.deviceEnd)
		require.NoError(t, err)
		assert.Equal(t, "last", string(got), "the end reached the device")
		big := bytes.Repeat([]byte("y"), 1<<20)
		go func() { _, _ = b.device.deviceEnd.Write(big); _ = b.device.deviceEnd.CloseWrite() }()
		var back []byte
		for {
			kind, msg, err := ws.ReadMessage()
			require.NoError(t, err)
			if kind == websocket.TextMessage {
				assert.JSONEq(t, `{"type":"eof"}`, string(msg))
				break
			}
			back = append(back, msg...)
		}
		assert.Equal(t, big, back)
	})
	t.Run("plain", func(t *testing.T) {
		b := &fakeBackend{}
		b.session = deviceSession(b, false)
		ws := serve(t, b, testRequest(false), Options{})
		readJSON(t, ws)
		require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, []byte("last")))
		require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"eof"}`)))
		got := make([]byte, 4)
		_, err := io.ReadFull(b.device.deviceEnd, got)
		require.NoError(t, err)
		_, err = b.device.deviceEnd.Write([]byte("answer"))
		require.NoError(t, err, "the device's end stays open")
		kind, msg, err := ws.ReadMessage()
		require.NoError(t, err)
		assert.Equal(t, websocket.BinaryMessage, kind)
		assert.Equal(t, "answer", string(msg))
	})
}

// A plain session that can be half-closed: the answer says half_close, procy's eof becomes the device's end of
// writing, and the device's bytes keep coming until its side ends; then eof, and close 1000. Without it (a node before
// half-close, or a stream without CloseWrite) the answer doesn't say half_close.
func TestPlainHalfClose(t *testing.T) {
	b := &fakeBackend{}
	b.session = func(dispatch.SessionRequest) (*dispatch.Session, error) {
		d := newFakeDevice(true)
		b.device = d
		return &dispatch.Session{ReadWriteCloser: d.serverEnd, Reason: "device_old", HalfClose: true}, nil
	}
	ws := serve(t, b, testRequest(false), Options{})
	a := readJSON(t, ws)
	require.Equal(t, "server", a["mode"])
	assert.Equal(t, true, a["half_close"])
	require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, []byte("last")))
	require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"eof"}`)))
	got, err := io.ReadAll(b.device.deviceEnd)
	require.NoError(t, err)
	assert.Equal(t, "last", string(got), "the end reached the device")
	big := bytes.Repeat([]byte("y"), 1<<20)
	go func() { _, _ = b.device.deviceEnd.Write(big); _ = b.device.deviceEnd.Close() }()
	var back []byte
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		kind, msg, err := ws.ReadMessage()
		require.NoError(t, err)
		if kind == websocket.TextMessage {
			assert.JSONEq(t, `{"type":"eof"}`, string(msg))
			break
		}
		back = append(back, msg...)
	}
	assert.Equal(t, big, back, "everything the device sent after procy's eof")
	_, _, err = ws.ReadMessage()
	var ce *websocket.CloseError
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, websocket.CloseNormalClosure, ce.Code)

	for name, sess := range map[string]func(d *fakeDevice) *dispatch.Session{
		"a node before half-close": func(d *fakeDevice) *dispatch.Session {
			return &dispatch.Session{ReadWriteCloser: d.serverEnd, Reason: "node_old"}
		},
		"no CloseWrite": func(d *fakeDevice) *dispatch.Session {
			return &dispatch.Session{ReadWriteCloser: plainEnd{d.serverEnd}, Reason: "device_old", HalfClose: true}
		},
	} {
		b := &fakeBackend{}
		b.session = func(dispatch.SessionRequest) (*dispatch.Session, error) {
			d := newFakeDevice(true)
			b.device = d
			return sess(d), nil
		}
		a := readJSON(t, serve(t, b, testRequest(false), Options{}))
		require.Equal(t, "server", a["mode"], name)
		assert.NotContains(t, a, "half_close", name)
	}
	// a device session carries its end inside TLS
	bd := &fakeBackend{}
	bd.session = deviceSession(bd, true)
	assert.NotContains(t, readJSON(t, serve(t, bd, testRequest(false), Options{})), "half_close")
}

// A plain stream ends when procy closes the websocket, after its eof as well as without one: the device's end is
// closed, and with it the stream's activity record.
// A load balancer may drop what it hasn't passed on yet when the server hangs up first: after its close the server
// waits for procy's, but not forever.
func TestHangsUpAfterProcysClose(t *testing.T) {
	ended := func(t *testing.T, o Options) *websocket.Conn { // the device's side ended, after procy's eof
		b := &fakeBackend{}
		b.session = func(dispatch.SessionRequest) (*dispatch.Session, error) {
			d := newFakeDevice(true)
			b.device = d
			return &dispatch.Session{ReadWriteCloser: d.serverEnd, Reason: "device_old", HalfClose: true}, nil
		}
		ws := serve(t, b, testRequest(false), o)
		readJSON(t, ws)
		require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"eof"}`)))
		_, err := io.ReadAll(b.device.deviceEnd)
		require.NoError(t, err)
		require.NoError(t, b.device.deviceEnd.Close())
		assert.Equal(t, "eof", readJSON(t, ws)["type"])
		return ws
	}
	rechecked := func(t *testing.T, o Options) *websocket.Conn { // procy is still sending
		b := &fakeBackend{session: nil}
		b.session = deviceSession(b, false)
		o.RecheckEvery = 20 * time.Millisecond
		ws := serve(t, b, testRequest(false), o)
		readJSON(t, ws)
		b.setRecheck(&Refusal{Code: CodeForbidden})
		assert.Equal(t, "end", readJSON(t, ws)["type"])
		return ws
	}
	refused := func(t *testing.T, o Options) *websocket.Conn {
		b := &fakeBackend{}
		b.setRecheck(&Refusal{Code: CodeForbidden})
		ws := serve(t, b, testRequest(false), o)
		assert.Equal(t, false, readJSON(t, ws)["ok"])
		return ws
	}
	for name, start := range map[string]func(*testing.T, Options) *websocket.Conn{
		"done": ended, "end": rechecked, "refused": refused,
	} {
		t.Run(name, func(t *testing.T) {
			closed := func(ws *websocket.Conn, within time.Duration) error { // reads the network connection after the close frame
				ws.SetCloseHandler(func(int, string) error { return nil }) // no answer yet
				_, _, err := ws.ReadMessage()
				require.True(t, websocket.IsCloseError(err, websocket.CloseNormalClosure), "%v", err)
				_ = ws.NetConn().SetReadDeadline(time.Now().Add(within))
				_, err = ws.NetConn().Read(make([]byte, 1))
				return err
			}
			ws := start(t, Options{CloseWait: 30 * time.Second})
			var ne net.Error
			require.ErrorAs(t, closed(ws, 200*time.Millisecond), &ne, "the server hung up before procy's close")
			require.True(t, ne.Timeout(), "the server hung up before procy's close")
			require.NoError(t, ws.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second)))
			_ = ws.NetConn().SetReadDeadline(time.Now().Add(5 * time.Second))
			_, err := ws.NetConn().Read(make([]byte, 1))
			assert.ErrorIs(t, err, io.EOF, "the server hangs up at procy's close")

			ws = start(t, Options{CloseWait: 100 * time.Millisecond})
			assert.ErrorIs(t, closed(ws, 5*time.Second), io.EOF, "a procy that never closes isn't waited for forever")
		})
	}
}

func TestPlainEndsWithTheWebsocket(t *testing.T) {
	for name, eof := range map[string]bool{"after eof": true, "without eof": false} {
		t.Run(name, func(t *testing.T) {
			b := &fakeBackend{}
			b.session = deviceSession(b, false)
			ws := serve(t, b, testRequest(false), Options{})
			require.Equal(t, "server", readJSON(t, ws)["mode"])
			require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, []byte("last")))
			if eof {
				require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"eof"}`)))
			}
			got := make([]byte, 4)
			_, err := io.ReadFull(b.device.deviceEnd, got)
			require.NoError(t, err)
			require.NoError(t, ws.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second)))
			require.NoError(t, ws.Close())
			_ = b.device.deviceEnd.SetReadDeadline(time.Now().Add(2 * time.Second))
			_, err = b.device.deviceEnd.Read(make([]byte, 1))
			assert.ErrorIs(t, err, io.EOF, "the plain stream was closed")
		})
	}
}

func TestLimits(t *testing.T) {
	l := NewLimits(2, 3)
	b := &fakeBackend{}
	b.session = deviceSession(b, true)
	o := Options{Limits: l}
	user := func(name string) Request { r := testRequest(false); r.Username = name; return r }
	w1 := serve(t, b, user("a"), o)
	require.Equal(t, true, readJSON(t, w1)["ok"])
	require.Equal(t, true, readJSON(t, serve(t, b, user("a"), o))["ok"])
	assert.Equal(t, "limit", readJSON(t, serve(t, b, user("a"), o))["code"], "the user's third")
	require.Equal(t, true, readJSON(t, serve(t, b, user("b"), o))["ok"])
	assert.Equal(t, "limit", readJSON(t, serve(t, b, user("c"), o))["code"], "the organization's fourth")
	other := user("c")
	other.Tenant = "org-b"
	require.Equal(t, true, readJSON(t, serve(t, b, other, o))["ok"])

	w1.Close()
	require.Eventually(t, func() bool { return l.open("org-a", "a") == 1 }, 2*time.Second, 10*time.Millisecond)
	require.Equal(t, true, readJSON(t, serve(t, b, user("a"), o))["ok"], "a closed one frees its slot")
}

func TestSilence(t *testing.T) {
	b := &fakeBackend{}
	b.session = deviceSession(b, true)
	o := fastOptions()
	ws := serve(t, b, testRequest(false), o)
	readJSON(t, ws)
	// reading answers the server's pings: it stays for many silences
	readErr := make(chan error, 1)
	var stop atomic.Bool
	go func() {
		for !stop.Load() {
			_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
			if _, _, err := ws.ReadMessage(); err != nil {
				readErr <- err
				return
			}
		}
	}()
	select {
	case err := <-readErr:
		t.Fatalf("ended while pings were answered: %v", err)
	case <-time.After(5 * o.Silence):
	}

	// a person who answers nothing: ended after Silence
	b2 := &fakeBackend{}
	b2.session = deviceSession(b2, true)
	silent := serve(t, b2, testRequest(false), o)
	silent.SetPingHandler(func(string) error { return nil })
	readJSON(t, silent)
	start := time.Now()
	_ = b2.device.deviceEnd.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, err := b2.device.deviceEnd.Read(make([]byte, 1))
	assert.ErrorIs(t, err, io.EOF)
	assert.Less(t, time.Since(start), 3*o.Silence)
	stop.Store(true)
}

func TestBinaryFrameSize(t *testing.T) {
	b := &fakeBackend{}
	b.session = deviceSession(b, true)
	ws := serve(t, b, testRequest(false), Options{})
	readJSON(t, ws)
	require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, make([]byte, MaxFrame)))
	got := make([]byte, MaxFrame)
	_, err := io.ReadFull(b.device.deviceEnd, got)
	require.NoError(t, err)
	require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, make([]byte, MaxFrame+1)))
	_ = b.device.deviceEnd.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, err = io.ReadAll(b.device.deviceEnd)
	require.NoError(t, err, "ended")
}

// The server stopping ends every connection with server_stopping.
func TestServerStopping(t *testing.T) {
	b := &fakeBackend{}
	b.session = deviceSession(b, true)
	stopping := make(chan struct{})
	o := Options{Stopping: stopping}
	ws := serve(t, b, testRequest(false), o)
	readJSON(t, ws)
	close(stopping)
	assert.Equal(t, "server_stopping", readJSON(t, ws)["code"])
}

// timedBackend's access ends at ends (an approved access request).
type timedBackend struct {
	*fakeBackend
	ends time.Time
}

func (b *timedBackend) Recheck(ctx context.Context) error {
	_ = b.fakeBackend.Recheck(ctx)
	if !time.Now().Before(b.ends) {
		return &Refusal{Code: CodeNoAccess, Message: "Your approved access ended."}
	}
	return nil
}

func (b *timedBackend) AccessEnds() time.Time { return b.ends }

// A connection whose access is an approval ends at its end time, not at the next recheck.
func TestApprovalEndsOnTime(t *testing.T) {
	b := &timedBackend{fakeBackend: &fakeBackend{}, ends: time.Now().Add(400 * time.Millisecond)}
	b.session = deviceSession(b.fakeBackend, true)
	o := fastOptions()
	o.RecheckEvery, o.Silence = time.Hour, time.Hour
	o.PingEvery = time.Hour
	ws := serve(t, b, testRequest(false), o)
	require.Equal(t, true, readJSON(t, ws)["ok"])
	e := readJSON(t, ws)
	assert.Equal(t, "end", e["type"])
	assert.Equal(t, "access_lost", e["code"])
	assert.WithinDuration(t, b.ends, time.Now(), 200*time.Millisecond)
}

// failingTimedBackend's checks fail (not a refusal) from the end of its approval on.
type failingTimedBackend struct {
	*fakeBackend
	ends time.Time
}

func (b *failingTimedBackend) Recheck(ctx context.Context) error {
	_ = b.fakeBackend.Recheck(ctx)
	if !time.Now().Before(b.ends) {
		return errors.New("the store is down")
	}
	return nil
}

func (b *failingTimedBackend) AccessEnds() time.Time { return b.ends }

// Past the end time of the approval, a check that fails ends the connection: no retries.
func TestApprovalEndedAndCheckFails(t *testing.T) {
	b := &failingTimedBackend{fakeBackend: &fakeBackend{}, ends: time.Now().Add(300 * time.Millisecond)}
	b.session = deviceSession(b.fakeBackend, true)
	o := fastOptions()
	o.RecheckEvery, o.Silence, o.PingEvery = time.Hour, time.Hour, time.Hour
	ws := serve(t, b, testRequest(false), o)
	require.Equal(t, true, readJSON(t, ws)["ok"])
	e := readJSON(t, ws)
	assert.Equal(t, "end", e["type"])
	assert.Equal(t, "access_lost", e["code"])
	assert.WithinDuration(t, b.ends, time.Now(), 200*time.Millisecond)
	b.mu.Lock()
	defer b.mu.Unlock()
	assert.Equal(t, 2, b.rechecks, "at the start and once at the end time")
}
