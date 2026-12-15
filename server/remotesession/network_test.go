package remotesession

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

// Over TCP and with the real clock: a page that keeps losing its connection, from several sides at
// once, while output runs and is typed.
func TestOverRealConnections(t *testing.T) {
	d := &device{keys: []ssh.Signer{newHostKey(t)}, shell: echoShell}
	d.config = d.acceptPasswords(map[string]string{"ubuntu": "right"})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			go d.serve(c)
		}
	}()

	b := &fakeBackend{
		records: &records{}, owner: testOwner, device: d,
		plan: Plan{SignIns: []SignIn{{Username: "ubuntu", Password: "right"}}},
		dial: func(ctx context.Context) (io.ReadWriteCloser, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", listener.Addr().String())
		},
	}
	m := New(Options{AuthorizeEvery: time.Millisecond})
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err == nil {
			m.Serve(conn, b)
		}
	}))
	defer web.Close()
	page := func() *browser {
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(web.URL, "http"), nil)
		require.NoError(t, err)
		served := make(chan struct{})
		close(served)
		p := &browser{t: t, conn: conn, over: make(chan struct{}), changed: make(chan struct{}, 1), served: served}
		go p.readLoop()
		return p
	}

	var all sync.WaitGroup
	for range 4 {
		p := page()
		p.send(openFrame())
		ready := p.expect("ready")
		p.expectOutput("$ ")
		all.Go(func() {
			for range 15 {
				// Two sockets fight for the session. The last one to arrive has it, the other one is
				// told, and either way the session survives.
				var both sync.WaitGroup
				for range 2 {
					both.Go(func() {
						x := page()
						_ = x.conn.WriteJSON(resumeFrame(ready, 0))
						_ = x.conn.WriteMessage(websocket.BinaryMessage, []byte(strings.Repeat("z", 3000)+"\r"))
						time.Sleep(time.Millisecond)
						_ = x.conn.NetConn().Close()
						<-x.over
					})
				}
				both.Wait()
			}
			// The server may still be busy with one of those that are gone. Once the new token is
			// confirmed, it can't take over any more.
			var p *browser
			for confirmed := false; !confirmed; {
				p = page()
				p.send(resumeFrame(ready, 0))
				p.expect("ready")
				_ = p.conn.WriteJSON(map[string]any{"type": "token_received"})
				_ = p.conn.WriteJSON(map[string]any{"type": "ping"})
				p.until("pong", func() bool {
					confirmed = len(p.frames) > 0 && p.frames[0]["type"] == "pong"
					return len(p.frames) > 0
				})
			}
			p.typed("\rlast\r")
			p.expectOutput("<last>")
			p.expect("pong")
			p.typed("exit 4\r")
			assert.EqualValues(t, 4, p.expectExit(ReasonExited)["code"])
		})
	}
	all.Wait()

	p := page()
	p.send(openFrame())
	p.expect("ready")
	b.setAuthorize(errors.New("signed out"))
	p.expectExit(ReasonAccessLost)
	b.setAuthorize(nil)
	p = page()
	p.send(openFrame())
	p.expect("ready")
	m.Close()
	p.expectExit(ReasonServerStopping)
	assert.Len(t, b.started, 6)
	assert.Len(t, b.endings(), 6)
	assert.Empty(t, m.sessions)
	assert.Empty(t, m.perUser)
}
