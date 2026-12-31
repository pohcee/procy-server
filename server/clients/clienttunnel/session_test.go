package clienttunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/session"
)

const (
	testPersonKey = "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"
	testDeviceKey = "SHA256:xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
	marker        = "INVOICE-MARKER"
)

// openedChannel is what a fake device saw of one channel.
type openedChannel struct {
	Type string
	Data []byte
}

// recordingDevice records every channel the server opens. rport channels are served as rport clients do (newDevice);
// procy-connect channels by connect, or rejected as UnknownChannelType when it is nil.
type recordingDevice struct {
	*device
	mu     sync.Mutex
	opened []openedChannel
}

func (d *recordingDevice) channels() []openedChannel {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]openedChannel(nil), d.opened...)
}

func newRecordingDevice(t *testing.T, connect func(ssh.NewChannel)) *recordingDevice {
	t.Helper()
	r := &recordingDevice{}
	r.device = newDevice(t, func(ch ssh.NewChannel) {
		r.mu.Lock()
		r.opened = append(r.opened, openedChannel{ch.ChannelType(), append([]byte(nil), ch.ExtraData()...)})
		r.mu.Unlock()
		switch {
		case ch.ChannelType() == session.ChannelType && connect != nil:
			go connect(ch)
		case ch.ChannelType() == "rport":
			serveRport(ch)
		default:
			_ = ch.Reject(ssh.UnknownChannelType, "unknown channel type")
		}
	})
	return r
}

// serveRport is what rport clients do with an rport channel.
func serveRport(ch ssh.NewChannel) {
	remote := string(ch.ExtraData())
	if _, port, _ := net.SplitHostPort(remote); port == "1" {
		_ = ch.Reject(ssh.Prohibited, `not allowed with "tunnel_allowed" config`)
		return
	}
	s, reqs, err := ch.Accept()
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	go func() {
		dst, err := net.Dial("tcp", remote)
		if err != nil {
			s.Close()
			return
		}
		go func() { _, _ = io.Copy(dst, s); dst.Close() }()
		_, _ = io.Copy(s, dst)
		s.Close()
	}()
}

// echoConnect plays an updated device: it accepts the channel, sends result, and echoes (standing in for TLS, which
// the server never looks into).
func echoConnect(result session.Result) func(ssh.NewChannel) {
	return func(ch ssh.NewChannel) {
		s, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		b, _ := json.Marshal(result)
		_, _ = s.SendRequest(session.ResultRequest, false, b)
		_, _ = io.Copy(s, s)
		_ = s.CloseWrite()
	}
}

func sessionRequest(req StreamRequest, personKey string, endToEnd bool) SessionRequest {
	return SessionRequest{StreamRequest: req, Username: "jason", PersonKey: personKey, EndToEnd: endToEnd, ConnectionID: "conn-1"}
}

func TestOldClientNeverGetsConnectChannel(t *testing.T) {
	req := target(t, greetAndEcho)
	addr := net.JoinHostPort(req.Host, strconv.Itoa(req.Port))
	for name, dev := range map[string]DeviceConnect{
		"before procy-connect": {},
		"no device key":        {Version: session.Version},
		"key but no version":   {DeviceKey: testDeviceKey},
		"version 0 explicitly": {Version: 0, DeviceKey: testDeviceKey},
	} {
		for _, personKey := range []string{"", testPersonKey} {
			t.Run(name+"/person key "+strconv.FormatBool(personKey != ""), func(t *testing.T) {
				d := newRecordingDevice(t, echoConnect(session.Result{OK: true}))
				s, err := OpenSession(context.Background(), d.conn, dev, sessionRequest(req, personKey, false), StreamOptions{})
				require.NoError(t, err)
				readGreeting(t, s)
				require.NoError(t, s.Close())
				assert.False(t, s.Encrypted)
				assert.NotEmpty(t, s.Reason)
				for _, ch := range d.channels() {
					assert.Equal(t, "rport", ch.Type)
					assert.Equal(t, addr, string(ch.Data), "the data of an rport channel is host:port")
				}
				assert.Len(t, d.channels(), 1)
			})
		}
	}
}

func TestSessionReasons(t *testing.T) {
	req := target(t, greetAndEcho)
	for want, c := range map[string]struct {
		dev       DeviceConnect
		personKey string
	}{
		ReasonDeviceOld:        {DeviceConnect{}, testPersonKey},
		ReasonDeviceKeyMissing: {DeviceConnect{Version: session.Version}, testPersonKey},
		ReasonNoPersonKey:      {DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey}, ""},
	} {
		d := newRecordingDevice(t, echoConnect(session.Result{OK: true}))
		s, err := OpenSession(context.Background(), d.conn, c.dev, sessionRequest(req, c.personKey, false), StreamOptions{})
		require.NoError(t, err, want)
		assert.Equal(t, want, s.Reason)
		s.Close()
	}
}

func TestSessionDevice(t *testing.T) {
	req := target(t, nil)
	d := newRecordingDevice(t, echoConnect(session.Result{OK: true}))
	dev := DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey}
	noLeaks(t, func() {
		s, err := OpenSession(context.Background(), d.conn, dev, sessionRequest(req, testPersonKey, false), StreamOptions{})
		require.NoError(t, err)
		assert.True(t, s.Encrypted)
		assert.Equal(t, testDeviceKey, s.DeviceKey)
		assert.Empty(t, s.Reason)
		_, err = s.Write([]byte("abc"))
		require.NoError(t, err)
		got := make([]byte, 3)
		_, err = io.ReadFull(s, got)
		require.NoError(t, err)
		assert.Equal(t, "abc", string(got))
		require.NoError(t, s.Close())
	})

	chs := d.channels()
	require.Len(t, chs, 1)
	assert.Equal(t, session.ChannelType, chs[0].Type)
	var cr session.ChannelRequest
	dec := json.NewDecoder(bytes.NewReader(chs[0].Data))
	dec.DisallowUnknownFields()
	require.NoError(t, dec.Decode(&cr))
	assert.Equal(t, session.ChannelRequest{
		V: session.Version, ALPN: session.ALPNPerson, Person: "jason", PersonKey: testPersonKey,
		Target: net.JoinHostPort(req.Host, strconv.Itoa(req.Port)), ConnectionID: "conn-1",
	}, cr)
}

// The device's half-close passes on, and the person can still send afterwards (and the reverse).
func TestSessionDeviceHalfClose(t *testing.T) {
	req := target(t, nil)
	got := make(chan []byte, 1)
	d := newRecordingDevice(t, func(ch ssh.NewChannel) {
		s, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		_, _ = s.Write([]byte("bye"))
		_ = s.CloseWrite()
		b, _ := io.ReadAll(s)
		got <- b
		s.Close()
	})
	dev := DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey}
	s, err := OpenSession(context.Background(), d.conn, dev, sessionRequest(req, testPersonKey, false), StreamOptions{})
	require.NoError(t, err)
	defer s.Close()
	b, err := io.ReadAll(s)
	require.NoError(t, err)
	assert.Equal(t, "bye", string(b))
	big := bytes.Repeat([]byte("x"), 1<<20)
	_, err = s.Write(big)
	require.NoError(t, err)
	hc, ok := s.ReadWriteCloser.(interface{ CloseWrite() error })
	require.True(t, ok, "a device session can be half-closed")
	require.NoError(t, hc.CloseWrite())
	select {
	case b := <-got:
		assert.Len(t, b, 1<<20)
	case <-time.After(5 * time.Second):
		t.Fatal("the device didn't get the end")
	}
}

// clientRport serves an rport channel exactly as every client does, from 0.26.0 (and openrport) to today:
// chshare.HandleTCPStream, which ends both directions at the end of either.
func clientRport(ch ssh.NewChannel) {
	s, reqs, err := ch.Accept()
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	go chshare.HandleTCPStream(logger.NewLogger("client", logger.LogOutput{}, logger.LogLevelError), &chshare.ConnStats{},
		s, string(ch.ExtraData()))
}

// A plain session's half-close reaches the device as the channel's EOF (PROTOCOL.md, "Half-close of a plain
// stream"). A client before procy-connect then ends both ways: what it sent before still arrives, and the session
// ends as at an end, never as a target that couldn't be reached, also when the target sent nothing.
func TestSessionPlainHalfClose(t *testing.T) {
	for _, size := range []int{64 << 10, 0} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			sawEnd := make(chan struct{})
			req := target(t, func(c net.Conn) {
				_, _ = c.Write(bytes.Repeat([]byte("y"), size))
				_, _ = io.Copy(io.Discard, c)
				close(sawEnd)
			})
			d := newDevice(t, clientRport)
			s, err := OpenSession(context.Background(), d.conn, DeviceConnect{}, sessionRequest(req, testPersonKey, false), StreamOptions{})
			require.NoError(t, err)
			defer s.Close()
			assert.True(t, s.HalfClose, "a plain session can be half-closed")
			hc, ok := s.ReadWriteCloser.(interface{ CloseWrite() error })
			require.True(t, ok)
			got := make([]byte, size)
			_, err = io.ReadFull(s, got)
			require.NoError(t, err)
			require.NoError(t, hc.CloseWrite())
			select {
			case <-sawEnd:
			case <-time.After(5 * time.Second):
				t.Fatal("the target didn't see the end")
			}
			within(t, "the session's end", func() {
				_, err = s.Read(make([]byte, 1))
				assert.ErrorIs(t, err, io.EOF)
			})
		})
	}
}

func TestSessionRelaySeesNoContents(t *testing.T) {
	req := target(t, nil)
	d := newRecordingDevice(t, echoConnect(session.Result{OK: true}))
	dev := DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey}
	s, err := OpenSession(context.Background(), d.conn, dev, sessionRequest(req, testPersonKey, false), StreamOptions{})
	require.NoError(t, err)
	defer s.Close()
	// the bytes are TLS in reality; here the relay must pass them unchanged and keep nothing
	cipher := bytes.Repeat([]byte{0x17, 0x03, 0x03}, 1000)
	_, err = s.Write(cipher)
	require.NoError(t, err)
	got := make([]byte, len(cipher))
	_, err = io.ReadFull(s, got)
	require.NoError(t, err)
	assert.Equal(t, cipher, got)
	assert.NotContains(t, string(got), marker)
}

func TestSessionEndToEndOldDevice(t *testing.T) {
	req := target(t, greetAndEcho)
	for name, c := range map[string]struct {
		dev       DeviceConnect
		personKey string
	}{
		"old device":    {DeviceConnect{}, testPersonKey},
		"no device key": {DeviceConnect{Version: session.Version}, testPersonKey},
		"no person key": {DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			d := newRecordingDevice(t, echoConnect(session.Result{OK: true}))
			rec, w, act := sessionActivity(req)
			s, err := OpenSession(context.Background(), d.conn, c.dev, sessionRequest(req, c.personKey, true), StreamOptions{Activity: act})
			assert.ErrorIs(t, err, ErrDeviceOld)
			assert.Nil(t, s)
			time.Sleep(50 * time.Millisecond)
			assert.Empty(t, d.channels(), "no channel of any type")
			assert.Empty(t, w.ended(rec))
		})
	}
}

func TestSessionActivity(t *testing.T) {
	req := target(t, greetAndEcho)
	dev := DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey}

	t.Run("device", func(t *testing.T) {
		d := newRecordingDevice(t, echoConnect(session.Result{OK: true}))
		rec, w, act := sessionActivity(req)
		s, err := OpenSession(context.Background(), d.conn, dev, sessionRequest(req, testPersonKey, false), StreamOptions{Activity: act})
		require.NoError(t, err)
		_, _ = s.Write([]byte("12345"))
		_, _ = io.ReadFull(s, make([]byte, 5))
		require.NoError(t, s.Close())
		var ended []tunnelactivity.Connection
		require.Eventually(t, func() bool { ended = w.ended(rec); return len(ended) == 1 }, 3*time.Second, 10*time.Millisecond)
		g := ended[0]
		assert.Equal(t, "conn-1", g.Key)
		assert.Equal(t, tunnelactivity.ProtocolConnect, g.Protocol)
		assert.Equal(t, tunnelactivity.StatusAllowed, g.Status)
		assert.Equal(t, "jason", g.Username)
		assert.Equal(t, tunnelactivity.EncryptionDevice, g.Encryption)
		assert.Equal(t, "", g.TunnelID)
		assert.Equal(t, 0, g.LocalPort)
		assert.Equal(t, "ssh", g.Scheme)
		assert.Equal(t, net.JoinHostPort(req.Host, strconv.Itoa(req.Port)), g.Remote)
		assert.Equal(t, "203.0.113.9", g.SourceIP)
		assert.Equal(t, 4711, g.SourcePort)
		assert.EqualValues(t, 5, g.BytesToDevice)
		assert.EqualValues(t, 5, g.BytesToUser)
	})

	t.Run("direct", func(t *testing.T) {
		d := newRecordingDevice(t, func(ch ssh.NewChannel) {
			s, reqs, err := ch.Accept()
			if err != nil {
				return
			}
			go ssh.DiscardRequests(reqs)
			send := func(name string, v any) {
				b, _ := json.Marshal(v)
				_, _ = s.SendRequest(name, false, b)
			}
			send(session.PathRequest, session.PathReport{Path: session.PathDirect, Sent: 100, Received: 10})
			send(session.ResultRequest, session.Result{OK: true})
			_, _ = io.Copy(io.Discard, s)
			send(session.PathRequest, session.PathReport{Path: session.PathDirect, Sent: 3000, Received: 2000})
			_ = s.Close()
		})
		rec, w, act := sessionActivity(req)
		s, err := OpenSession(context.Background(), d.conn, dev, sessionRequest(req, testPersonKey, false), StreamOptions{Activity: act})
		require.NoError(t, err)
		_, _ = s.Write([]byte("12345"))
		require.NoError(t, s.ReadWriteCloser.(interface{ CloseWrite() error }).CloseWrite())
		_, _ = io.ReadAll(s)
		require.NoError(t, s.Close())
		var ended []tunnelactivity.Connection
		require.Eventually(t, func() bool { ended = w.ended(rec); return len(ended) == 1 }, 3*time.Second, 10*time.Millisecond)
		assert.Equal(t, tunnelactivity.PathDirect, ended[0].Path)
		assert.EqualValues(t, 2005, ended[0].BytesToDevice)
		assert.EqualValues(t, 3000, ended[0].BytesToUser)
	})

	t.Run("device refuses", func(t *testing.T) {
		d := newRecordingDevice(t, echoConnect(session.Result{OK: false, Code: session.CodeWrongKey}))
		rec, w, act := sessionActivity(req)
		s, err := OpenSession(context.Background(), d.conn, dev, sessionRequest(req, testPersonKey, false), StreamOptions{Activity: act})
		require.NoError(t, err)
		_, _ = s.Write([]byte("x"))
		_, _ = io.ReadFull(s, make([]byte, 1))
		require.NoError(t, s.Close())
		var ended []tunnelactivity.Connection
		require.Eventually(t, func() bool { ended = w.ended(rec); return len(ended) == 1 }, 3*time.Second, 10*time.Millisecond)
		assert.Equal(t, tunnelactivity.StatusFailed, ended[0].Status)
		assert.Equal(t, session.CodeWrongKey, ended[0].Reason)
	})

	t.Run("plain", func(t *testing.T) {
		d := newRecordingDevice(t, nil)
		rec, w, act := sessionActivity(req)
		s, err := OpenSession(context.Background(), d.conn, DeviceConnect{}, sessionRequest(req, testPersonKey, false), StreamOptions{Activity: act})
		require.NoError(t, err)
		readGreeting(t, s)
		require.NoError(t, s.Close())
		var ended []tunnelactivity.Connection
		require.Eventually(t, func() bool { ended = w.ended(rec); return len(ended) == 1 }, 3*time.Second, 10*time.Millisecond)
		g := ended[0]
		assert.Equal(t, tunnelactivity.ProtocolConnect, g.Protocol)
		assert.Equal(t, tunnelactivity.EncryptionServer, g.Encryption)
		assert.Equal(t, "jason", g.Username)
		assert.Equal(t, "conn-1", g.Key)
		assert.Equal(t, "", g.TunnelID)
		assert.Equal(t, 0, g.LocalPort)
	})
}

func TestSessionMetered(t *testing.T) {
	req := target(t, nil)
	d := newRecordingDevice(t, echoConnect(session.Result{OK: true}))
	count := &metering.TunnelBytes{}
	dev := DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey}
	s, err := OpenSession(context.Background(), d.conn, dev, sessionRequest(req, testPersonKey, false), StreamOptions{Bytes: count})
	require.NoError(t, err)
	defer s.Close()
	_, err = s.Write(make([]byte, 1000))
	require.NoError(t, err)
	_, err = io.ReadFull(s, make([]byte, 1000))
	require.NoError(t, err)
	toUser, toDevice := count.Totals()
	assert.EqualValues(t, 1000, toUser)
	assert.EqualValues(t, 1000, toDevice)

	const rate = 100 << 10
	limited, err := OpenSession(context.Background(), d.conn, dev, sessionRequest(req, testPersonKey, false), StreamOptions{Rate: func() int64 { return rate }})
	require.NoError(t, err)
	defer limited.Close()
	start := time.Now()
	go func() { _, _ = limited.Write(make([]byte, rate*3/2)) }()
	_, err = io.ReadFull(limited, make([]byte, rate*3/2))
	require.NoError(t, err)
	assert.Greater(t, time.Since(start), 400*time.Millisecond, "limited as a stream")
}

func TestSessionDeviceRejects(t *testing.T) {
	req := target(t, nil)
	dev := DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey}
	for reason, want := range map[ssh.RejectionReason]error{
		ssh.Prohibited:         ErrTargetNotAllowed,
		ssh.ConnectionFailed:   ErrTargetUnreachable,
		ssh.UnknownChannelType: ErrTargetUnreachable,
	} {
		d := newRecordingDevice(t, func(ch ssh.NewChannel) { _ = ch.Reject(reason, "no") })
		rec, w, act := sessionActivity(req)
		s, err := OpenSession(context.Background(), d.conn, dev, sessionRequest(req, testPersonKey, false), StreamOptions{Activity: act})
		assert.ErrorIs(t, err, want, reason.String())
		assert.Nil(t, s)
		ended := w.ended(rec)
		require.Len(t, ended, 1)
		assert.Equal(t, tunnelactivity.StatusFailed, ended[0].Status)
	}
}

func TestSessionBadRequest(t *testing.T) {
	d := newRecordingDevice(t, echoConnect(session.Result{OK: true}))
	dev := DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey}
	_, err := OpenSession(context.Background(), d.conn, dev, SessionRequest{
		StreamRequest: StreamRequest{Host: "127.0.0.1", Port: 22}, PersonKey: "sha256:nope", Username: "u",
	}, StreamOptions{})
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "person key"), err.Error())
	assert.Empty(t, d.channels())
}

// sessionActivity is the handle the client service gives a session: no tunnel, no port.
func sessionActivity(req StreamRequest) (*tunnelactivity.Recorder, *activityWriter, *tunnelactivity.Tunnel) {
	w := &activityWriter{}
	rec := tunnelactivity.New(tunnelactivity.Options{NodeID: "node-1", Writer: w, FlushInterval: time.Hour})
	return rec, w, rec.Tunnel(tunnelactivity.Target{TenantID: "org-a", ClientID: "c1", Scheme: req.Scheme,
		Remote: net.JoinHostPort(req.Host, strconv.Itoa(req.Port))})
}

// A device whose setup took too long closes the channel without a result: the connection failed.
func TestSessionWithoutResultFailed(t *testing.T) {
	req := target(t, nil)
	d := newRecordingDevice(t, func(ch ssh.NewChannel) {
		s, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		_ = s.Close()
	})
	rec, w, act := sessionActivity(req)
	dev := DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey}
	s, err := OpenSession(context.Background(), d.conn, dev, sessionRequest(req, testPersonKey, false), StreamOptions{Activity: act})
	require.NoError(t, err)
	_, _ = io.ReadAll(s)
	require.NoError(t, s.Close())
	var ended []tunnelactivity.Connection
	require.Eventually(t, func() bool { ended = w.ended(rec); return len(ended) == 1 }, 3*time.Second, 10*time.Millisecond)
	assert.Equal(t, tunnelactivity.StatusFailed, ended[0].Status)
	assert.Equal(t, "no_result", ended[0].Reason)
}

// teeRWC keeps every byte that passes through the server's end of a session.
type teeRWC struct {
	io.ReadWriteCloser
	mu   sync.Mutex
	seen bytes.Buffer
}

func (t *teeRWC) Read(p []byte) (int, error) {
	n, err := t.ReadWriteCloser.Read(p)
	t.mu.Lock()
	t.seen.Write(p[:n])
	t.mu.Unlock()
	return n, err
}

func (t *teeRWC) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.seen.Write(p)
	t.mu.Unlock()
	return t.ReadWriteCloser.Write(p)
}

// With the real session (share/session) at both ends, the node relays TLS it can't read: the marker passes both ways
// and is nowhere in what the node carried.
func TestSessionRealTLSRelaySeesNoContents(t *testing.T) {
	dir := t.TempDir()
	deviceKey, err := session.LoadOrCreateKey(dir + "/device.key")
	require.NoError(t, err)
	personKey, err := session.LoadOrCreateKey(dir + "/person.key")
	require.NoError(t, err)
	req := target(t, func(c net.Conn) { _, _ = io.Copy(c, c) })
	d := newRecordingDevice(t, func(ch ssh.NewChannel) {
		var cr session.ChannelRequest
		if json.Unmarshal(ch.ExtraData(), &cr) != nil {
			_ = ch.Reject(ssh.ConnectionFailed, "bad")
			return
		}
		raw, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		inner, up, err := session.Accept(context.Background(), raw, session.AcceptOptions{
			Key: deviceKey, ALPN: session.ALPNPerson,
			Check: func(fp string, h session.Hello) *session.Refused {
				if fp != cr.PersonKey || h.Target != cr.Target {
					return &session.Refused{Code: session.CodeWrongKey}
				}
				return nil
			},
			Dial: func(ctx context.Context, target string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", target)
			},
		})
		res := session.Result{OK: err == nil}
		b, _ := json.Marshal(res)
		_, _ = raw.SendRequest(session.ResultRequest, false, b)
		if err != nil {
			return
		}
		session.Relay(inner, up.(*net.TCPConn))
	})
	dev := DeviceConnect{Version: session.Version, DeviceKey: deviceKey.Fingerprint()}
	s, err := OpenSession(context.Background(), d.conn, dev, sessionRequest(req, personKey.Fingerprint(), true), StreamOptions{})
	require.NoError(t, err)
	tee := &teeRWC{ReadWriteCloser: s}
	conn, err := session.Dial(context.Background(), tee, session.DialOptions{
		Key: personKey, PeerKey: deviceKey.Fingerprint(), ALPN: session.ALPNPerson,
		Hello: session.Hello{Target: net.JoinHostPort(req.Host, strconv.Itoa(req.Port))},
	})
	require.NoError(t, err)
	defer conn.Close()
	msg := bytes.Repeat([]byte(marker), 10000)
	go func() { _, _ = conn.Write(msg) }()
	got := make([]byte, len(msg))
	_, err = io.ReadFull(conn, got)
	require.NoError(t, err)
	assert.Equal(t, msg, got)
	tee.mu.Lock()
	defer tee.mu.Unlock()
	assert.Greater(t, tee.seen.Len(), len(msg), "the node carried it")
	assert.NotContains(t, tee.seen.String(), marker)
}
