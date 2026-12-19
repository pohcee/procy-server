package chshare

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

// The device link must read the same bytes whatever the buffer sizes on either end, so that clients
// with 1 KiB buffers (released ones) and new ones with 64 KiB buffers work with any server.
func TestWebSocketConnReadAcrossMessages(t *testing.T) {
	msgs := [][]byte{{}, []byte("a"), bytes.Repeat([]byte("b"), 5000), {}, bytes.Repeat([]byte("c"), 200000), []byte("end")}
	var want []byte
	for _, m := range msgs {
		want = append(want, m...)
	}
	for _, sizes := range []struct {
		name           string
		server, client int
	}{
		{"old client, new server", 64 << 10, 1024},
		{"new client, old server", 1024, 64 << 10},
		{"both new", 64 << 10, 64 << 10},
	} {
		t.Run(sizes.name, func(t *testing.T) {
			up := websocket.Upgrader{ReadBufferSize: sizes.server, WriteBufferSize: sizes.server}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ws, err := up.Upgrade(w, r, nil)
				if err != nil {
					return
				}
				conn := NewWebSocketConn(ws)
				for _, m := range msgs {
					if _, err := conn.Write(m); err != nil {
						return
					}
				}
				_ = conn.Close()
			}))
			defer srv.Close()
			d := websocket.Dialer{ReadBufferSize: sizes.client, WriteBufferSize: sizes.client}
			ws, _, err := d.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
			require.NoError(t, err)
			conn := NewWebSocketConn(ws)
			var got []byte
			buf := make([]byte, 777) // smaller than most messages, not a divisor of any
			for {
				n, err := conn.Read(buf)
				got = append(got, buf[:n]...)
				if err != nil {
					break
				}
				require.NotZero(t, n, "Read must not return 0 bytes without an error")
			}
			require.Equal(t, want, got)
		})
	}
}
