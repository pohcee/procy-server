package connect

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/session"
)

// wsRaw is procy's side of the websocket as the stream layer sees it: binary frames are the bytes, eof is the end,
// pause and end are recorded.
type wsRaw struct {
	ws   *websocket.Conn
	r    io.Reader
	mu   sync.Mutex
	seen []string // control frames
}

func (c *wsRaw) Read(p []byte) (int, error) {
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
		var m control
		if json.NewDecoder(r).Decode(&m) != nil {
			continue
		}
		c.mu.Lock()
		c.seen = append(c.seen, m.Type+" "+m.Code)
		c.mu.Unlock()
		if m.Type == "eof" {
			return 0, io.EOF
		}
		return 0, errors.New(m.Type + " " + m.Code)
	}
}

func (c *wsRaw) Write(p []byte) (int, error) {
	for done := 0; done < len(p); {
		n := min(len(p)-done, MaxFrame)
		if err := c.ws.WriteMessage(websocket.BinaryMessage, p[done:done+n]); err != nil {
			return done, err
		}
		done += n
	}
	return len(p), nil
}

func (c *wsRaw) Close() error { return c.ws.Close() }

func (c *wsRaw) controls() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.seen...)
}

func streamKey(t *testing.T) session.Key {
	k, err := session.LoadOrCreateKey(t.TempDir() + "/k")
	require.NoError(t, err)
	return k
}

// A resumable stream with real ends that ends cleanly reaches procy whole, close_notify included: procy's stream is
// done, not detached, so it doesn't attach once more; the server sends no pause, and the device holds nothing.
func TestResumableCleanEndNoAttachment(t *testing.T) {
	target, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer target.Close()
	go func() {
		c, err := target.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		b := make([]byte, 5)
		if _, err := io.ReadFull(c, b); err == nil {
			_, _ = c.Write([]byte("world"))
		}
	}()

	deviceKey, personKey := streamKey(t), streamKey(t)
	holder := session.NewHolder(session.HolderOptions{Hold: time.Minute})
	defer holder.Close()
	deviceDone := make(chan error, 1)
	b := &fakeBackend{}
	b.session = func(req dispatch.SessionRequest) (*dispatch.Session, error) {
		d := newFakeDevice(true)
		b.device = d
		result := make(chan bool, 1)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			inner, up, err := session.Accept(ctx, d.deviceEnd, session.AcceptOptions{
				Key: deviceKey, ALPN: session.ALPNPerson, Holder: holder, ConnectionID: req.ConnectionID, Person: "robin",
				Check: func(string, session.Hello) *session.Refused { return nil },
				Dial: func(ctx context.Context, target string) (net.Conn, error) {
					var dl net.Dialer
					return dl.DialContext(ctx, "tcp", target)
				},
			})
			if err != nil {
				close(result)
				deviceDone <- err
				return
			}
			s, resumable := inner.(*session.Stream)
			result <- resumable
			close(result)
			session.Relay(inner, up.(*net.TCPConn))
			if resumable {
				<-s.Done()
				err = s.Err()
			}
			// the stream closes its attachment itself, after END (closing the channel at Done could lose END)
			deviceDone <- err
		}()
		s := &dispatch.Session{ReadWriteCloser: d.serverEnd, Encrypted: true, DeviceKey: deviceKey.Fingerprint(), Resume: true}
		s.SetResumeResult(result)
		return s, nil
	}
	req := testRequest(false)
	req.Session.Host, req.Session.Port = "127.0.0.1", target.Addr().(*net.TCPAddr).Port
	req.Session.PersonKey = personKey.Fingerprint()
	ws := serve(t, b, req, Options{Resume: true})
	a := readJSON(t, ws)
	require.EqualValues(t, 1, a["resume"])

	raw := &wsRaw{ws: ws}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := session.Dial(ctx, raw, session.DialOptions{
		Key: personKey, PeerKey: deviceKey.Fingerprint(), ALPN: session.ALPNPerson,
		Hello: session.Hello{Target: target.Addr().String()}, Resume: true,
	})
	require.NoError(t, err)
	s, ok := conn.(*session.Stream)
	require.True(t, ok, "the device made it resumable")
	_, err = s.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, s.CloseWrite())
	got, err := io.ReadAll(s)
	require.NoError(t, err)
	assert.Equal(t, "world", string(got))
	require.NoError(t, s.Close())
	select {
	case <-s.Done():
	case <-time.After(10 * time.Second):
		var dev error
		select {
		case dev = <-deviceDone:
		default:
		}
		t.Fatalf("the stream didn't end: procy would attach once more (controls %v, stats %+v, device %v, held %v)",
			raw.controls(), s.Stats(), dev, holder.Held())
	}
	assert.NoError(t, s.Err(), "a clean end, not a drop")
	select {
	case err := <-deviceDone:
		assert.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("the device's end didn't end")
	}
	assert.Empty(t, holder.Held(), "nothing is held")
	for _, c := range raw.controls() {
		assert.NotContains(t, c, "pause", "no pause after a clean end")
	}
}
