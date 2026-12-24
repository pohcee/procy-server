package pgserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/peer"
	pgclientauth "github.com/pohcee/procy-server/server/storage/postgres/clientauth"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// resumeWS is procy's side of a /ws/connect websocket as the stream layer sees it: binary frames are the bytes,
// eof is the end, other control frames are errors.
type resumeWS struct {
	ws *websocket.Conn
	r  io.Reader
	mu sync.Mutex

	seenMu sync.Mutex
	seen   []string // control frames: type, code and message
}

func (c *resumeWS) controls() []string {
	c.seenMu.Lock()
	defer c.seenMu.Unlock()
	return append([]string(nil), c.seen...)
}

func (c *resumeWS) Read(p []byte) (int, error) {
	for {
		if c.r != nil {
			n, err := c.r.Read(p)
			if n > 0 || !errors.Is(err, io.EOF) {
				return n, err
			}
			c.r = nil
		}
		kind, r, err := c.ws.NextReader()
		if err != nil {
			return 0, err
		}
		if kind == websocket.BinaryMessage {
			c.r = r
			continue
		}
		var m struct{ Type, Code, Message string }
		if json.NewDecoder(r).Decode(&m) != nil {
			continue
		}
		c.seenMu.Lock()
		c.seen = append(c.seen, strings.TrimSpace(m.Type+" "+m.Code+" "+m.Message))
		c.seenMu.Unlock()
		if m.Type == "eof" {
			return 0, io.EOF
		}
		return 0, errors.New(m.Type + " " + m.Code)
	}
}

func (c *resumeWS) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ws.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (c *resumeWS) Close() error { return c.ws.Close() }

// closingEcho is an echo server that reports when a connection to it ends.
func closingEcho(t *testing.T) (addr string, ended <-chan struct{}) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	ch := make(chan struct{}, 16)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = io.Copy(c, c)
				ch <- struct{}{}
			}()
		}
	}()
	return l.Addr().String(), ch
}

// A resumable connection through an api process to a device on a device process: the person's path breaks, the
// device holds the connection to the target, the person's access is removed meanwhile; the device's held check,
// answered by the api process over the cluster, ends the held connection.
func TestHeldCheckEndsPausedStream(t *testing.T) {
	d := pgtest.New(t)
	ctx := tenant.WithID(context.Background(), tenant.Default)
	require.NoError(t, AddUser(ctx, d.App, tenant.Default, peerAdmin, testPassword, []string{"Administrators"}))
	require.NoError(t, AddUser(ctx, d.App, tenant.Default, "carol", testPassword, []string{"Administrators"}))
	_, err := pgclientauth.New(d.App).Add(ctx, &clientsauth.ClientAuth{ID: peerAuthID, Password: peerAuthPass})
	require.NoError(t, err)

	resume := "[connect]\n  resume = true\n"
	certs := newPeerCerts(t)
	listenB := freeAddr(t)
	a := startNodeOn(t, d, nodeSettings{nodeID: "node-a", extra: resume, cluster: certs.cluster(t, "node-a", "", peer.RoleAPI)})
	startNodeOn(t, d, nodeSettings{nodeID: "node-b", role: "device", listen: listenB, extra: resume,
		cluster: certs.cluster(t, "node-b", freeAddr(t), peer.RoleDevice)})
	admin := a.login(t, peerAdmin)
	connectClient(t, listenB)
	require.Eventually(t, func() bool { return clientState(t, a, admin) == "connected" }, 20*time.Second, 100*time.Millisecond)

	target, ended := closingEcho(t)
	host, port, err := net.SplitHostPort(target)
	require.NoError(t, err)
	personKey, err := session.LoadOrCreateKey(t.TempDir() + "/k")
	require.NoError(t, err)
	q := url.Values{"client_id": {peerClientID}, "host": {host}, "port": {port}, "key": {personKey.Fingerprint()}}
	header := http.Header{"Authorization": {"Bearer " + a.login(t, "carol")}}
	wsURL := strings.Replace(a.base, "http://", "ws://", 1) + "/ws/connect?" + q.Encode()
	var ws *websocket.Conn
	var answer map[string]any
	// the device may report its key a moment after it shows connected
	require.Eventually(t, func() bool {
		c, res, err := websocket.DefaultDialer.Dial(wsURL, header)
		if res != nil {
			res.Body.Close()
		}
		if err != nil {
			return false
		}
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		m := map[string]any{}
		if c.ReadJSON(&m) != nil || m["ok"] != true || m["resume"] == nil {
			t.Logf("answer: %v", m)
			c.Close()
			return false
		}
		_ = c.SetReadDeadline(time.Time{})
		ws, answer = c, m
		return true
	}, 20*time.Second, 500*time.Millisecond, "a resumable connection through node A")
	defer ws.Close()
	require.EqualValues(t, 1, answer["resume"], answer)
	deviceKey, _ := answer["device_key"].(string)
	require.NotEmpty(t, deviceKey, answer)

	dctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, err := session.Dial(dctx, &resumeWS{ws: ws}, session.DialOptions{
		Key: personKey, PeerKey: deviceKey, ALPN: session.ALPNPerson,
		Hello: session.Hello{Target: net.JoinHostPort(host, port)}, Resume: true,
	})
	require.NoError(t, err)
	s, ok := conn.(*session.Stream)
	require.True(t, ok, "the device made it resumable")
	_, err = s.Write([]byte("ping"))
	require.NoError(t, err)
	got := make([]byte, 4)
	_, err = io.ReadFull(s, got)
	require.NoError(t, err)
	require.Equal(t, "ping", string(got))

	// the path breaks: the device holds the target's connection
	_ = ws.UnderlyingConn().Close()
	select {
	case <-ended:
		t.Fatal("the target's connection ended at the break; it should be held")
	case <-time.After(2 * time.Second):
	}

	// carol's access goes; the device's next held check ends the connection
	code, out := a.do(t, http.MethodDelete, "/users/carol", admin, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	select {
	case <-ended:
	case <-time.After(90 * time.Second):
		t.Fatal("the held connection wasn't ended after the access was removed")
	}
	_ = s.Close()
}
