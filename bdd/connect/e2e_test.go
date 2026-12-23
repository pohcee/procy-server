// Package connect_test runs this tree's rport and rportd and connects through /ws/connect as procy would
// (PROTOCOL.md, section 5) with a small Go client: TLS to the device inside the binary frames, so the server only
// relays bytes it can't read (plan connections step 1, the server half of task I2).
package connect_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/bdd/helpers"
	"github.com/pohcee/procy-server/share/session"
)

const marker = "INVOICE-MARKER"

// wsConn is the binary frames of /ws/connect as a connection: {"type":"eof"} ends a direction.
type wsConn struct {
	ws      *websocket.Conn
	r       io.Reader
	writeMu sync.Mutex
}

func (c *wsConn) Read(b []byte) (int, error) {
	for {
		if c.r != nil {
			n, err := c.r.Read(b)
			if err == io.EOF {
				c.r = nil
				if n > 0 {
					return n, nil
				}
				continue
			}
			return n, err
		}
		kind, r, err := c.ws.NextReader()
		if err != nil {
			return 0, err
		}
		if kind == websocket.BinaryMessage {
			c.r = r
			continue
		}
		var m struct{ Type, Code string }
		if json.NewDecoder(r).Decode(&m) == nil && m.Type == "end" {
			return 0, io.ErrUnexpectedEOF
		}
		return 0, io.EOF // eof
	}
}

func (c *wsConn) Write(b []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	n := 0
	for len(b) > 0 {
		chunk := b[:min(len(b), 32<<10)]
		if err := c.ws.WriteMessage(websocket.BinaryMessage, chunk); err != nil {
			return n, err
		}
		n += len(chunk)
		b = b[len(chunk):]
	}
	return n, nil
}

func (c *wsConn) Close() error { return c.ws.Close() }

func TestEncryptedToAnUpdatedDevice(t *testing.T) {
	root := helpers.FindProjectRoot(t)
	p := helpers.StartPair(t, helpers.Build(t, filepath.Join(root, "cmd/rportd")), helpers.Build(t, filepath.Join(root, "cmd/rport")))
	person, err := session.LoadOrCreateKey(filepath.Join(t.TempDir(), "person.key"))
	require.NoError(t, err)
	deviceKey, err := session.LoadOrCreateKey(filepath.Join(p.ClientData, "device.key"))
	require.NoError(t, err)
	q := "client_id=" + p.ClientID + "&port=" + strconv.Itoa(p.Echo) + "&scheme=forward&key=" + url.QueryEscape(person.Fingerprint())

	var pre struct {
		Encrypted bool   `json:"encrypted"`
		DeviceKey string `json:"device_key"`
	}
	require.Equal(t, http.StatusOK, p.Get("/connect?"+q, &pre))
	assert.True(t, pre.Encrypted)

	for _, endToEnd := range []bool{false, true} {
		t.Run("end_to_end="+strconv.FormatBool(endToEnd), func(t *testing.T) {
			query := q
			if endToEnd {
				query += "&end_to_end=1"
			}
			ws := p.ConnectWS(query)
			a := helpers.ReadAnswer(t, ws)
			require.Equal(t, true, a["ok"], a)
			require.Equal(t, "device", a["mode"])
			require.Equal(t, deviceKey.Fingerprint(), a["device_key"], "the server names the device's key")

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			conn, err := session.Dial(ctx, &wsConn{ws: ws}, session.DialOptions{
				Key: person, PeerKey: deviceKey.Fingerprint(), ALPN: session.ALPNPerson,
				Hello: session.Hello{Target: "127.0.0.1:" + strconv.Itoa(p.Echo)},
			})
			require.NoError(t, err)
			defer conn.Close()

			msg := bytes.Repeat([]byte(marker+" "), (1<<20)/len(marker+" "))
			go func() {
				_, _ = conn.Write(msg)
				_ = conn.CloseWrite()
			}()
			got, err := io.ReadAll(conn)
			require.NoError(t, err)
			assert.True(t, bytes.Equal(msg, got), "1 MiB both ways through the device")
		})
	}

	t.Run("the server never saw the contents, and no tunnel was made", func(t *testing.T) {
		b, err := os.ReadFile(p.ServerLog())
		require.NoError(t, err)
		assert.NotContains(t, string(b), marker)
		var c struct {
			Tunnels []struct {
				LocalPort string `json:"lport"`
			} `json:"tunnels"`
		}
		require.Equal(t, http.StatusOK, p.Get("/clients/"+p.ClientID+"?fields[clients]=tunnels", &c))
		require.Len(t, c.Tunnels, 1, "only the client's own remote")
		assert.Equal(t, strconv.Itoa(p.OwnPort), c.Tunnels[0].LocalPort)
		p.WaitFor("the device's log of both sessions", 10*time.Second, func() bool {
			return p.ClientLogged("encrypted to this device") == 2
		})
	})

	t.Run("a wrong person key is refused by the device", func(t *testing.T) {
		other, err := session.LoadOrCreateKey(filepath.Join(t.TempDir(), "other.key"))
		require.NoError(t, err)
		ws := p.ConnectWS("client_id=" + p.ClientID + "&port=" + strconv.Itoa(p.Echo) + "&key=" + url.QueryEscape(other.Fingerprint()))
		a := helpers.ReadAnswer(t, ws)
		require.Equal(t, true, a["ok"], a)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, err = session.Dial(ctx, &wsConn{ws: ws}, session.DialOptions{
			Key: person, PeerKey: deviceKey.Fingerprint(), ALPN: session.ALPNPerson,
			Hello: session.Hello{Target: "127.0.0.1:" + strconv.Itoa(p.Echo)},
		})
		assert.Error(t, err, "the device checks the key the server vouched for")
	})
}

// A plain connection (here without a person key) can be half-closed: the end reaches the device, and the connection
// ends by itself.
func TestPlainHalfClose(t *testing.T) {
	root := helpers.FindProjectRoot(t)
	p := helpers.StartPair(t, helpers.Build(t, filepath.Join(root, "cmd/rportd")), helpers.Build(t, filepath.Join(root, "cmd/rport")))
	p.PlainHalfClose(t)
}
