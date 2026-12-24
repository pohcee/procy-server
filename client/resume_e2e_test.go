package chclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/session"
)

// End to end: a person's procy (session.Dial, Reattach) through a test server (this side of the SSH connection)
// to the client's real Holder and a TCP target.

// holdTarget is an echo service that tells when its connections end.
type holdTarget struct {
	addr   string
	opened atomic.Int32
	closed atomic.Int32
}

func newHoldTarget(t *testing.T) *holdTarget {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	ht := &holdTarget{addr: l.Addr().String()}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			ht.opened.Add(1)
			go func() {
				defer ht.closed.Add(1)
				defer c.Close()
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	return ht
}

// resumeDevice is a client with resuming on, connected to a test server that routes attachments.
type resumeDevice struct {
	*deviceSSH
	person session.Key
	pings  atomic.Int32
	mu     sync.Mutex
	held   []session.Held
	drops  session.Drops // the answer to held requests
}

func newResumeDevice(t *testing.T, cfg *clientconfig.Config, hold time.Duration) *resumeDevice {
	t.Helper()
	if cfg == nil {
		cfg = &clientconfig.Config{}
	}
	d := &resumeDevice{deviceSSH: newDeviceSSHConfig(t, true, cfg), person: personKey(t)}
	d.client.setupResume()
	d.client.resume.t = shortTimings
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go d.client.heldLoop(ctx)
	if hold > 0 && d.client.resume.holder != nil {
		d.client.resume.holder = session.NewHolder(session.HolderOptions{Hold: hold})
		d.client.resume.streams = d.client.resume.holder
	}
	t.Cleanup(d.client.closeResume)
	d.reconnect(t, true)
	return d
}

// reconnect gives the client a new connection to the server, as after a restart of the server.
func (d *resumeDevice) reconnect(t *testing.T, routesAttachments bool) {
	t.Helper()
	d.deviceSSH = connectDeviceSSH(t, d.client, d.serve)
	caps := models.Capabilities{}
	if routesAttachments {
		caps.ResumeVersion = session.ResumeVersion
	}
	putCapabilities(t, d.deviceSSH, caps)
}

func (d *resumeDevice) serve(r *ssh.Request) {
	switch r.Type {
	case comm.RequestTypePing:
		d.pings.Add(1)
		_ = r.Reply(true, nil)
	case session.HeldRequest:
		var h session.Held
		_ = json.Unmarshal(r.Payload, &h)
		d.mu.Lock()
		d.held = append(d.held, h)
		b, _ := json.Marshal(d.drops)
		d.mu.Unlock()
		_ = r.Reply(true, b)
	default:
		if r.WantReply {
			_ = r.Reply(false, nil)
		}
	}
}

func (d *resumeDevice) heldReports() []session.Held {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]session.Held(nil), d.held...)
}

func (d *resumeDevice) dialOptions(target string) session.DialOptions {
	return session.DialOptions{Key: d.person, PeerKey: d.client.deviceKey.Fingerprint(), ALPN: session.ALPNPerson,
		Hello: session.Hello{Target: target}, Resume: true}
}

// open is a new connection of the person, offered as resumable when resume.
func (d *resumeDevice) open(t *testing.T, target, id string, resume bool) (session.Conn, session.Result) {
	t.Helper()
	req := channelRequest(target, d.person.Fingerprint())
	req.ConnectionID, req.Resume = id, resume
	data, _ := json.Marshal(req)
	ch, results, err := d.openConnect(t, data)
	require.NoError(t, err)
	conn, err := session.Dial(context.Background(), ch, d.dialOptions(target))
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	return conn, result(t, results)
}

// attach opens an attachment channel for the stream resumeOf and continues it.
func (d *resumeDevice) attach(t *testing.T, s *session.Stream, target, id, resumeOf string) (session.Result, error) {
	t.Helper()
	req := channelRequest(target, d.person.Fingerprint())
	req.ConnectionID, req.ResumeOf = id, resumeOf
	data, _ := json.Marshal(req)
	ch, results, err := d.openConnect(t, data)
	if err != nil {
		return session.Result{}, err
	}
	// the server's end stays open until the device's result
	err = s.Reattach(context.Background(), keepOpen{ch}, d.dialOptions(target))
	res := result(t, results)
	if err != nil {
		_ = ch.Close()
	}
	return res, err
}

func echo(t *testing.T, conn io.ReadWriter, msg []byte) {
	t.Helper()
	errc := make(chan error, 1)
	go func() {
		_, err := conn.Write(msg)
		errc <- err
	}()
	got := make([]byte, len(msg))
	_, err := io.ReadFull(conn, got)
	require.NoError(t, err)
	require.NoError(t, <-errc)
	require.True(t, bytes.Equal(msg, got), "the echo differs")
}

func waitDetached(t *testing.T, s *session.Stream) {
	t.Helper()
	select {
	case <-s.Detached():
	case <-time.After(10 * time.Second):
		t.Fatal("the stream didn't notice the break")
	}
}

func TestResumeE2EContinuesAfterServerRestart(t *testing.T) {
	target := newHoldTarget(t)
	d := newResumeDevice(t, nil, 0)
	conn, res := d.open(t, target.addr, "c1", true)
	assert.Equal(t, session.Result{OK: true, Resume: true}, res)
	s, ok := conn.(*session.Stream)
	require.True(t, ok, "not resumable")
	echo(t, s, bytes.Repeat([]byte("before "), 10000))
	require.Eventually(t, func() bool { return d.pings.Load() > 0 }, 5*time.Second, 5*time.Millisecond,
		"no liveness pings while attached")

	// the server stops: its connection to the device ends
	d.server.Close()
	waitDetached(t, s)
	time.Sleep(200 * time.Millisecond)
	assert.Equal(t, int32(0), target.closed.Load(), "the target's connection was closed at the break")
	held := d.client.resume.streams.Held()
	require.Len(t, held, 1)
	assert.Equal(t, "c1", held[0].ConnectionID)
	assert.Equal(t, d.person.Fingerprint(), held[0].PersonKey)
	assert.Equal(t, target.addr, held[0].Target)
	assert.True(t, d.client.holdingStreams())

	// bytes written during the break arrive after it
	during := bytes.Repeat([]byte("during "), 20000)
	wrote := make(chan error, 1)
	go func() {
		_, err := s.Write(during)
		wrote <- err
	}()

	d.reconnect(t, true)
	// reported at once after connecting
	require.Eventually(t, func() bool { return len(d.heldReports()) > 0 }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, "c1", d.heldReports()[0].Held[0].ConnectionID)

	res, err := d.attach(t, s, target.addr, "c2", "c1")
	require.NoError(t, err)
	assert.Equal(t, session.Result{OK: true, Resume: true}, res)
	got := make([]byte, len(during))
	_, err = io.ReadFull(s, got)
	require.NoError(t, err)
	require.NoError(t, <-wrote)
	assert.True(t, bytes.Equal(during, got))
	echo(t, s, []byte("after"))
	assert.Equal(t, int32(1), target.opened.Load(), "nothing dialed again")
	assert.Empty(t, d.client.resume.streams.Held())

	// a clean end closes the target
	require.NoError(t, s.CloseWrite())
	_, err = io.ReadAll(s)
	require.NoError(t, err)
	require.NoError(t, s.Close())
	require.Eventually(t, func() bool { return target.closed.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
	// the person's side ends cleanly only on the device's END: the client didn't close the channel before it
	select {
	case <-s.Done():
		assert.NoError(t, s.Err())
	case <-time.After(5 * time.Second):
		t.Fatal("no END from the device")
	}
}

// The server ends the channel gracefully (EOF, then close) when it stops: the stream is held all the same.
func TestResumeE2EGracefulChannelEnd(t *testing.T) {
	target := newHoldTarget(t)
	d := newResumeDevice(t, nil, 0)
	req := channelRequest(target.addr, d.person.Fingerprint())
	req.Resume = true
	data, _ := json.Marshal(req)
	ch, results, err := d.openConnect(t, data)
	require.NoError(t, err)
	conn, err := session.Dial(context.Background(), keepOpen{ch}, d.dialOptions(target.addr))
	require.NoError(t, err)
	defer conn.Close()
	assert.True(t, result(t, results).Resume)
	s := conn.(*session.Stream)
	echo(t, s, []byte("hello"))

	require.NoError(t, ch.CloseWrite())
	_ = ch.Close() // EOF when the device closed it first
	waitDetached(t, s)
	time.Sleep(200 * time.Millisecond)
	assert.Equal(t, int32(0), target.closed.Load())
	assert.Len(t, d.client.resume.streams.Held(), 1)

	res, err := d.attach(t, s, target.addr, "c2", "c1")
	require.NoError(t, err, "result %+v", res)
	echo(t, s, []byte("again"))
}

func TestResumeE2EDropClosesTarget(t *testing.T) {
	target := newHoldTarget(t)
	d := newResumeDevice(t, nil, 0)
	conn, _ := d.open(t, target.addr, "c1", true)
	s := conn.(*session.Stream)
	echo(t, s, []byte("x"))
	d.server.Close()
	waitDetached(t, s)

	d.reconnect(t, true)
	b, _ := json.Marshal(session.Drops{Drops: []session.Drop{{ConnectionID: "c1", Code: "access_lost"}}})
	_, _, err := d.server.SendRequest(session.DropRequest, false, b)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return target.closed.Load() == 1 }, 2*time.Second, 5*time.Millisecond)
	assert.Empty(t, d.client.resume.streams.Held())

	// a later attachment is unknown
	_, err = d.attach(t, s, target.addr, "c2", "c1")
	reason, message := rejectionMessage(t, err)
	assert.Equal(t, ssh.ConnectionFailed, reason)
	assert.Equal(t, resumeUnknown, message)
}

// The server's answer to the held report drops what it names.
func TestResumeE2EHeldCheckDrops(t *testing.T) {
	target := newHoldTarget(t)
	d := newResumeDevice(t, nil, 0)
	conn, _ := d.open(t, target.addr, "c1", true)
	s := conn.(*session.Stream)
	echo(t, s, []byte("x"))
	d.server.Close()
	waitDetached(t, s)
	d.mu.Lock()
	d.drops = session.Drops{Drops: []session.Drop{{ConnectionID: "c1", Code: "no_access"}}}
	d.mu.Unlock()
	d.reconnect(t, true)
	require.Eventually(t, func() bool { return target.closed.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
}

func TestResumeE2EHoldExpires(t *testing.T) {
	target := newHoldTarget(t)
	d := newResumeDevice(t, nil, time.Second)
	conn, _ := d.open(t, target.addr, "c1", true)
	s := conn.(*session.Stream)
	echo(t, s, []byte("x"))
	d.server.Close()
	waitDetached(t, s)
	start := time.Now()
	require.Eventually(t, func() bool { return target.closed.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
	assert.GreaterOrEqual(t, time.Since(start), 500*time.Millisecond)
	assert.False(t, d.client.holdingStreams())
}

// Stopping the client ends what it holds at once.
func TestResumeE2EClientStopEndsAll(t *testing.T) {
	target := newHoldTarget(t)
	d := newResumeDevice(t, nil, 0)
	attached, _ := d.open(t, target.addr, "c1", true)
	echo(t, attached, []byte("x"))
	detached, _ := d.open(t, target.addr, "c2", true)
	echo(t, detached, []byte("y"))
	require.Equal(t, int32(2), target.opened.Load())
	d.server.Close()
	waitDetached(t, detached.(*session.Stream))

	require.NoError(t, d.client.Close())
	require.Eventually(t, func() bool { return target.closed.Load() == 2 }, 2*time.Second, 5*time.Millisecond)
}

// Another person's key inside TLS can't continue a stream, even with the right channel: it stays held for its own.
func TestResumeE2EWrongKeyRefused(t *testing.T) {
	target := newHoldTarget(t)
	d := newResumeDevice(t, nil, 0)
	conn, _ := d.open(t, target.addr, "c1", true)
	s := conn.(*session.Stream)
	echo(t, s, []byte("x"))
	d.server.Close()
	waitDetached(t, s)
	d.reconnect(t, true)

	req := channelRequest(target.addr, d.person.Fingerprint())
	req.ConnectionID, req.ResumeOf = "c2", "c1"
	data, _ := json.Marshal(req)
	ch, results, err := d.openConnect(t, data)
	require.NoError(t, err)
	o := d.dialOptions(target.addr)
	o.Key = personKey(t)
	_ = s.Reattach(context.Background(), keepOpen{ch}, o) // refused; s may have ended on the person's side
	res := result(t, results)
	assert.False(t, res.OK)
	assert.Equal(t, session.CodeWrongKey, res.Code)
	assert.Equal(t, int32(0), target.closed.Load())
	assert.Len(t, d.client.resume.streams.Held(), 1)
}

// Not resumable: a channel without resume, a server that doesn't route attachments, or resuming off. The person's
// connection is the one of before, and the result says nothing new.
func TestResumeE2ENotResumable(t *testing.T) {
	target := newHoldTarget(t)
	for name, tc := range map[string]struct {
		cfg    *clientconfig.Config
		routes bool
		offer  bool
	}{
		"channel without resume": {nil, true, false},
		"old server":             {nil, false, true},
		"resume off":             {decodeConfig(t, "[connections]\nresume = false\n"), true, true},
	} {
		t.Run(name, func(t *testing.T) {
			d := newResumeDevice(t, tc.cfg, 0)
			if !tc.routes {
				d.reconnect(t, false)
			}
			conn, res := d.open(t, target.addr, "c1", tc.offer)
			assert.Equal(t, session.Result{OK: true}, res)
			_, isStream := conn.(*session.Stream)
			assert.False(t, isStream)
			echo(t, conn, []byte("x"))
			time.Sleep(3 * shortTimings.ping)
			assert.Equal(t, int32(0), d.pings.Load(), "no added pings")
			closedBefore := target.closed.Load()
			d.server.Close()
			require.Eventually(t, func() bool { return target.closed.Load() == closedBefore+1 }, 5*time.Second,
				5*time.Millisecond, "the target stays open after a break of a connection that isn't resumable")
		})
	}
}

// The person's side broke but the device's didn't notice (a half-dead attachment): the newer attachment displaces
// it.
func TestResumeE2EDisplacesHalfDeadAttachment(t *testing.T) {
	target := newHoldTarget(t)
	d := newResumeDevice(t, nil, 0)
	conn, _ := d.open(t, target.addr, "c1", true)
	s := conn.(*session.Stream)
	echo(t, s, []byte("x"))
	res, err := d.attach(t, s, target.addr, "c2", "c1")
	require.NoError(t, err, "result %+v", res)
	assert.Equal(t, session.Result{OK: true, Resume: true}, res)
	echo(t, s, bytes.Repeat([]byte("y"), 100000))
	assert.Equal(t, int32(0), target.closed.Load())
	assert.Equal(t, int32(1), target.opened.Load())
}

// After a break of the network DNS often fails for a moment: an attachment is checked against the address the stream
// is connected to, with no lookup, and continues.
func TestResumeE2EAttachWhileDNSFails(t *testing.T) {
	target := newHoldTarget(t)
	_, port, _ := net.SplitHostPort(target.addr)
	name := net.JoinHostPort("target.test", port)
	var dnsDown atomic.Bool
	var lookups atomic.Int32
	old := lookupIP
	lookupIP = func(h string) ([]net.IP, error) {
		lookups.Add(1)
		if dnsDown.Load() || h != "target.test" {
			return nil, &net.DNSError{Err: "server misbehaving", Name: h, IsTemporary: true}
		}
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}
	t.Cleanup(func() { lookupIP = old })

	d := newResumeDevice(t, &clientconfig.Config{Client: clientconfig.ClientConfig{TunnelAllowed: []string{"127.0.0.1"}}}, 0)
	conn, res := d.open(t, name, "c1", true)
	require.True(t, res.Resume)
	s := conn.(*session.Stream)
	echo(t, s, []byte("x"))
	d.server.Close()
	waitDetached(t, s)

	dnsDown.Store(true)
	before := lookups.Load()
	d.reconnect(t, true)
	res, err := d.attach(t, s, name, "c2", "c1")
	require.NoError(t, err, "result %+v", res)
	assert.True(t, res.Resume)
	echo(t, s, []byte("after"))
	assert.Equal(t, before, lookups.Load(), "a lookup for the attachment")
	assert.Equal(t, int32(0), target.closed.Load())
}

// A channel that ends right after the device's answer, before or while the person reads it: the stream stays
// attachable, on both sides, and continues on the next attachment.
func TestResumeE2EChannelEndsAfterAnswer(t *testing.T) {
	target := newHoldTarget(t)
	d := newResumeDevice(t, nil, 0)
	conn, _ := d.open(t, target.addr, "c1", true)
	s := conn.(*session.Stream)
	echo(t, s, []byte("x"))
	for i := range 20 {
		req := channelRequest(target.addr, d.person.Fingerprint())
		req.ConnectionID, req.ResumeOf = "a"+string(rune('a'+i)), "c1"
		data, _ := json.Marshal(req)
		ch, reqs, err := d.server.OpenChannel(session.ChannelType, data)
		require.NoError(t, err)
		go func() {
			for r := range reqs {
				if r.Type == session.ResultRequest {
					_ = ch.Close() // the path breaks right after the answer
				}
				if r.WantReply {
					_ = r.Reply(false, nil)
				}
			}
		}()
		err = s.Reattach(context.Background(), ch, d.dialOptions(target.addr))
		var refused *session.Refused
		require.False(t, errors.As(err, &refused), "refused: %v", err)
		select {
		case <-s.Done():
			t.Fatalf("the stream ended: %v", s.Err())
		default:
		}
		waitDetached(t, s)
	}
	res, err := d.attach(t, s, target.addr, "c9", "c1")
	require.NoError(t, err, "result %+v", res)
	echo(t, s, bytes.Repeat([]byte("z"), 50000))
	assert.Equal(t, int32(0), target.closed.Load())
}

// loseAfterWrite is the person's channel: once lose is set, the next write (the person's ACK of the device's FIN)
// makes every later byte from the device get lost, as in a cut, while the channel's end still comes through.
type loseAfterWrite struct {
	ssh.Channel
	lose, lost atomic.Bool
}

func (l *loseAfterWrite) Write(p []byte) (int, error) {
	if l.lose.Load() {
		l.lost.Store(true)
	}
	return l.Channel.Write(p)
}

func (l *loseAfterWrite) Read(p []byte) (int, error) {
	for {
		n, err := l.Channel.Read(p)
		if n > 0 && l.lost.Load() {
			if err != nil {
				return 0, err
			}
			continue
		}
		return n, err
	}
}

func (l *loseAfterWrite) Close() error { return nil } // the server's end stays open until it closes it

// A stream ends cleanly but the device's END is lost in a cut: a new attachment hears resume_closed, the end; another
// key hears resume_unknown. The device sends END before it closes the attachment.
func TestResumeE2EClosedAfterLostEnd(t *testing.T) {
	target := newHoldTarget(t)
	d := newResumeDevice(t, nil, 0)
	req := channelRequest(target.addr, d.person.Fingerprint())
	req.Resume = true
	data, _ := json.Marshal(req)
	ch, results, err := d.openConnect(t, data)
	require.NoError(t, err)
	raw := &loseAfterWrite{Channel: ch}
	conn, err := session.Dial(context.Background(), raw, d.dialOptions(target.addr))
	require.NoError(t, err)
	defer conn.Close()
	require.True(t, result(t, results).Resume)
	s := conn.(*session.Stream)
	echo(t, s, []byte("bye"))
	require.NoError(t, s.CloseWrite())
	// the person's FIN arrived (the target saw its end), and the device's FIN is on its way; the person's
	// acknowledgements of what it read are out (at most 20 ms)
	require.Eventually(t, func() bool { return target.closed.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	raw.lose.Store(true)
	_, err = io.ReadAll(s) // the device's FIN; the person's ACK of it loses all after it
	require.NoError(t, err)
	// the device ended the stream and sent END, which was lost
	require.Eventually(t, func() bool { return d.client.resume.holder.Ended("c1") }, 5*time.Second, 5*time.Millisecond)
	require.True(t, raw.lost.Load())
	select {
	case <-s.Done():
		t.Fatal("END arrived despite the cut")
	default:
	}
	_ = ch.Close()
	waitDetached(t, s)

	attach := func(st *session.Stream, o session.DialOptions, id string) (session.Result, error) {
		r := channelRequest(target.addr, d.person.Fingerprint()) // the channel names the stream's person
		r.ConnectionID, r.ResumeOf = id, "c1"
		b, _ := json.Marshal(r)
		ch, results, err := d.openConnect(t, b)
		require.NoError(t, err, "rejected before AcceptAttach")
		err = st.Reattach(context.Background(), keepOpen{ch}, o)
		res := result(t, results)
		_ = ch.Close()
		return res, err
	}

	// another person's key: the channel naming it is unknown
	other := personKey(t)
	r := channelRequest(target.addr, other.Fingerprint())
	r.ConnectionID, r.ResumeOf = "c2", "c1"
	data, _ = json.Marshal(r)
	_, _, err = d.openConnect(t, data)
	reason, message := rejectionMessage(t, err)
	assert.Equal(t, ssh.ConnectionFailed, reason)
	assert.Equal(t, resumeUnknown, message)

	// another person's stream sent as c1's by a server that names c1's person: refused, never resume_closed
	r = channelRequest(target.addr, other.Fingerprint())
	r.ConnectionID, r.Resume = "c5", true
	data, _ = json.Marshal(r)
	ch5, results5, err := d.openConnect(t, data)
	require.NoError(t, err)
	o5 := d.dialOptions(target.addr)
	o5.Key = other
	conn5, err := session.Dial(context.Background(), keepOpen{ch5}, o5)
	require.NoError(t, err)
	defer conn5.Close()
	require.True(t, result(t, results5).Resume)
	s5 := conn5.(*session.Stream)
	echo(t, s5, []byte("x"))
	_ = ch5.Close()
	waitDetached(t, s5)
	res, _ := attach(s5, o5, "c6")
	assert.False(t, res.OK)
	assert.NotEqual(t, session.CodeResumeClosed, res.Code)
	assert.Contains(t, []string{session.CodeResumeUnknown, session.CodeWrongKey}, res.Code)

	res, err = attach(s, d.dialOptions(target.addr), "c3")
	assert.Equal(t, session.CodeResumeClosed, res.Code)
	var refused *session.Refused
	require.True(t, errors.As(err, &refused), "%v", err)
	assert.Equal(t, session.CodeResumeClosed, refused.Code)
	<-s.Done()
	assert.NoError(t, s.Err(), "resume_closed is a clean end")
}
