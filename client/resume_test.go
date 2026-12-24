package chclient

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/session"
)

// fakeHolder stands for session.Holder.
type fakeHolder struct {
	mu      sync.Mutex
	held    []session.HeldStream
	streams map[string][2]string // id → person key, target
	dropped []session.Drop
	ended   map[string]bool // only an end marker is left
	closed  int
}

func (f *fakeHolder) Held() []session.HeldStream {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]session.HeldStream(nil), f.held...)
}

func (f *fakeHolder) Drop(id, code string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.streams[id]; !ok {
		return false
	}
	delete(f.streams, id)
	f.dropped = append(f.dropped, session.Drop{ConnectionID: id, Code: code})
	return true
}

func (f *fakeHolder) Find(id string) (string, string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.streams[id]
	return s[0], s[1], ok
}

func (f *fakeHolder) Ended(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ended[id]
}

func (f *fakeHolder) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed++
}

func (f *fakeHolder) drops() []session.Drop {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]session.Drop(nil), f.dropped...)
}

// withFakeHolder makes c's resuming use f.
func withFakeHolder(c *Client, f *fakeHolder) {
	c.resume.kick = make(chan struct{}, 1)
	c.resume.active = map[string]*session.Stream{}
	c.resume.upstream = map[string]string{}
	c.resume.streams = f
	c.resume.t = shortTimings
}

// shortTimings are the timings of resuming in tests.
var shortTimings = resumeTimings{held: time.Hour, ping: 50 * time.Millisecond, pingTimeout: 400 * time.Millisecond,
	check: 10 * time.Millisecond, maxWait: 5 * time.Second, heldTimeout: 5 * time.Second}

func decodeConfig(t *testing.T, toml string) *clientconfig.Config {
	t.Helper()
	v := viper.New()
	v.SetConfigType("toml")
	cfg := &clientconfig.Config{}
	require.NoError(t, chshare.DecodeViperConfig(v, cfg, strings.NewReader(toml)))
	return cfg
}

// A mistake in the resume settings never stops the client: the file is read, and the defaults are used.
func TestResumeConfigMistakesDontStopTheClient(t *testing.T) {
	cfg := decodeConfig(t, "[connections]\nresume = 'perhaps'\nresume_hold = 90\nresume_memory = '1TB'\n")
	s, problems := cfg.Connections.ResumeSettings()
	assert.Len(t, problems, 3)
	assert.Equal(t, clientconfig.ResumeSettings{On: true, Hold: 90 * time.Second, Memory: 64 << 20}, s)

	c, logFile := newRefusingClient(t, cfg)
	require.NotNil(t, c.resume.holder)
	logged, err := os.ReadFile(logFile.Name())
	require.NoError(t, err)
	for _, setting := range []string{"connections.resume:", "connections.resume_hold:", "connections.resume_memory:"} {
		assert.Contains(t, string(logged), setting)
	}

	cfg = decodeConfig(t, "[connections]\nresume = false\nresume_hold = '2m'\nresume_memory = '8MiB'\n")
	s, problems = cfg.Connections.ResumeSettings()
	assert.Empty(t, problems)
	assert.Equal(t, clientconfig.ResumeSettings{On: false, Hold: 2 * time.Minute, Memory: 8 << 20}, s)
}

// Configs installed before resuming, and the example, still load, with resuming on by default.
func TestResumeOldConfigsLoad(t *testing.T) {
	files, err := filepath.Glob("../share/switches/testdata/*.conf")
	require.NoError(t, err)
	files = append(files, "../rport.example.conf")
	require.Greater(t, len(files), 2)
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			b, err := os.ReadFile(f)
			require.NoError(t, err)
			cfg := decodeConfig(t, string(b))
			s, problems := cfg.Connections.ResumeSettings()
			assert.Empty(t, problems)
			assert.True(t, s.On)
		})
	}
}

func TestResumeVersionReported(t *testing.T) {
	c, _ := newRefusingClient(t, &clientconfig.Config{})
	req, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, session.Version, req.ConnectVersion)
	assert.Equal(t, session.ResumeVersion, req.ResumeVersion)

	for name, cfg := range map[string]*clientconfig.Config{
		"resume off":    decodeConfig(t, "[connections]\nresume = false\n"),
		"people off":    connectionsConfig(true, false),
		"resume string": decodeConfig(t, "[connections]\nresume = 'false'\n"),
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := newRefusingClient(t, cfg)
			assert.Nil(t, c.resume.holder)
			req, err := c.connectionRequest(context.Background())
			require.NoError(t, err)
			assert.Equal(t, 0, req.ResumeVersion)
			b, err := chshare.EncodeConnectionRequest(req)
			require.NoError(t, err)
			assert.NotContains(t, string(b), `"ResumeVersion":`)
			assert.NotContains(t, string(b), `"resume`, "no new configuration either")
		})
	}
}

// The old-device rule: a client with resuming off sends the connection request of before, byte for byte; the only
// difference with resuming on is the field ResumeVersion.
func TestResumeOffRequestUnchanged(t *testing.T) {
	c, _ := newRefusingClient(t, &clientconfig.Config{})
	on, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, on.ResumeVersion)

	c.resume = resume{} // as a client before resuming, or with it off
	off, err := c.connectionRequest(context.Background())
	require.NoError(t, err)
	offBytes, err := chshare.EncodeConnectionRequest(off)
	require.NoError(t, err)
	assert.NotContains(t, string(offBytes), `"ResumeVersion":`)

	on.ResumeVersion = 0
	onBytes, err := chshare.EncodeConnectionRequest(on)
	require.NoError(t, err)
	assert.Equal(t, string(onBytes), string(offBytes))
}

// A client without a usable key connects without resuming.
func TestResumeNeedsKey(t *testing.T) {
	d := newDeviceSSH(t, false)
	d.client.configHolder.Connections = clientconfig.ConnectionsConfig{}
	d.client.setupResume()
	assert.Nil(t, d.client.resume.holder)
	assert.Equal(t, 0, d.client.resumeVersion(0))
}

func putCapabilities(t *testing.T, d *deviceSSH, caps models.Capabilities) {
	t.Helper()
	b, err := json.Marshal(caps)
	require.NoError(t, err)
	ok, _, err := d.server.SendRequest(comm.RequestTypePutCapabilities, true, b)
	require.NoError(t, err)
	require.True(t, ok)
}

func TestDropRequest(t *testing.T) {
	d := newDeviceSSH(t, true)
	f := &fakeHolder{streams: map[string][2]string{"c1": {"k", "t"}, "c2": {"k", "t"}}}
	withFakeHolder(d.client, f)
	b, _ := json.Marshal(session.Drops{Drops: []session.Drop{{ConnectionID: "c1", Code: "access_lost"},
		{ConnectionID: "unknown", Code: "access_lost"}}})
	_, _, err := d.server.SendRequest(session.DropRequest, false, b)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(f.drops()) == 1 }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, []session.Drop{{ConnectionID: "c1", Code: "access_lost"}}, f.drops())

	// a request that can't be read drops nothing
	ok, _, err := d.server.SendRequest(session.DropRequest, true, []byte("{"))
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Len(t, f.drops(), 1)
}

// A client without resuming answers a drop request as any unknown request, as before.
func TestDropRequestWithoutResume(t *testing.T) {
	d := newDeviceSSH(t, true)
	ok, _, err := d.server.SendRequest(session.DropRequest, true, []byte(`{"drops":[]}`))
	require.NoError(t, err)
	assert.False(t, ok)
}

// heldServer answers held requests with drops, and counts them.
type heldServer struct {
	mu       sync.Mutex
	requests []session.Held
	answer   *session.Drops // nil: answers false, as an old server
}

func (h *heldServer) handle(r *ssh.Request) {
	if r.Type != session.HeldRequest {
		if r.WantReply {
			_ = r.Reply(false, nil)
		}
		return
	}
	var held session.Held
	_ = json.Unmarshal(r.Payload, &held)
	h.mu.Lock()
	h.requests = append(h.requests, held)
	answer := h.answer
	h.mu.Unlock()
	if answer == nil {
		_ = r.Reply(false, nil)
		return
	}
	b, _ := json.Marshal(answer)
	_ = r.Reply(true, b)
}

func (h *heldServer) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.requests)
}

func TestHeldReportedAfterConnectAndDropped(t *testing.T) {
	since := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	f := &fakeHolder{
		held: []session.HeldStream{{ConnectionID: "c1", Person: "jason", PersonKey: "SHA256:k", Target: "127.0.0.1:22",
			Since: since}},
		streams: map[string][2]string{"c1": {"SHA256:k", "127.0.0.1:22"}},
	}
	c := newDeviceSSH(t, true).client
	withFakeHolder(c, f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.heldLoop(ctx)

	srv := &heldServer{answer: &session.Drops{Drops: []session.Drop{{ConnectionID: "c1", Code: "access_lost"}}}}
	d := connectDeviceSSH(t, c, srv.handle)
	// not to a server that didn't say it routes attachments
	putCapabilities(t, d, models.Capabilities{})
	c.kickHeld()
	time.Sleep(100 * time.Millisecond)
	assert.Equal(t, 0, srv.count())

	putCapabilities(t, d, models.Capabilities{ResumeVersion: session.ResumeVersion})
	require.Eventually(t, func() bool { return len(f.drops()) == 1 }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, []session.Drop{{ConnectionID: "c1", Code: "access_lost"}}, f.drops())
	srv.mu.Lock()
	assert.Equal(t, []session.Held{{Held: f.held}}, srv.requests)
	srv.mu.Unlock()
}

// An old server answers false: everything stays held, and is reported again every 15 s.
func TestHeldOldServerKeeps(t *testing.T) {
	f := &fakeHolder{
		held:    []session.HeldStream{{ConnectionID: "c1", Person: "jason", PersonKey: "SHA256:k", Target: "t:1"}},
		streams: map[string][2]string{"c1": {"SHA256:k", "t:1"}},
	}
	c := newDeviceSSH(t, true).client
	withFakeHolder(c, f)
	c.resume.t.held = 50 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.heldLoop(ctx)
	srv := &heldServer{}
	d := connectDeviceSSH(t, c, srv.handle)
	putCapabilities(t, d, models.Capabilities{ResumeVersion: session.ResumeVersion})
	require.Eventually(t, func() bool { return srv.count() >= 3 }, 5*time.Second, 5*time.Millisecond)
	assert.Empty(t, f.drops())
}

// Nothing is sent while nothing is held.
func TestHeldNothingHeld(t *testing.T) {
	f := &fakeHolder{}
	c := newDeviceSSH(t, true).client
	withFakeHolder(c, f)
	c.resume.t.held = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.heldLoop(ctx)
	srv := &heldServer{answer: &session.Drops{}}
	d := connectDeviceSSH(t, c, srv.handle)
	putCapabilities(t, d, models.Capabilities{ResumeVersion: session.ResumeVersion})
	time.Sleep(200 * time.Millisecond)
	assert.Equal(t, 0, srv.count())
}

func attachRequest(target, personKey, resumeOf string) []byte {
	r := channelRequest(target, personKey)
	r.ConnectionID, r.ResumeOf = "c2", resumeOf
	b, _ := json.Marshal(r)
	return b
}

// An attachment channel is checked before it is accepted: the stream must be held, for this person key and
// target; tunnel_allowed must still allow it, else the stream is dropped too.
func TestAttachChannelChecks(t *testing.T) {
	const target = "127.0.0.1:22"
	person := personKey(t).Fingerprint()
	other := personKey(t).Fingerprint()
	drop := []session.Drop{{ConnectionID: "c1", Code: "not_allowed"}}
	for name, tc := range map[string]struct {
		data     []byte
		allowed  []string
		upstream string // where the held stream is connected; "" unknown
		reason   ssh.RejectionReason
		message  string
		dropped  []session.Drop
	}{
		"unknown":          {attachRequest(target, person, "c9"), nil, target, ssh.ConnectionFailed, resumeUnknown, nil},
		"another key":      {attachRequest(target, other, "c1"), nil, target, ssh.ConnectionFailed, resumeUnknown, nil},
		"another port":     {attachRequest("127.0.0.1:23", person, "c1"), nil, target, ssh.ConnectionFailed, resumeUnknown, nil},
		"not allowed":      {attachRequest(target, person, "c1"), []string{"10.0.0.1"}, target, ssh.Prohibited, "", drop},
		"port not allowed": {attachRequest(target, person, "c1"), []string{"127.0.0.1:23"}, target, ssh.Prohibited, "", drop},
		"connected elsewhere": {attachRequest(target, person, "c1"), []string{"127.0.0.1"}, "10.0.0.5:22",
			ssh.Prohibited, "", drop},
		// a rule that can't be read isn't a clear "not allowed": the stream stays until its hold time
		"rule unreadable":  {attachRequest(target, person, "c1"), []string{"x.y"}, target, ssh.Prohibited, "", nil},
		"upstream unknown": {attachRequest(target, person, "c1"), []string{"127.0.0.1"}, "", ssh.ConnectionFailed, resumeUnknown, nil},
		"bad person key":   {attachRequest(target, "SHA256:nope", "c1"), nil, target, ssh.ConnectionFailed, "no person key", nil},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeviceSSH(t, true, tc.allowed...)
			f := &fakeHolder{streams: map[string][2]string{"c1": {person, target}}}
			withFakeHolder(d.client, f)
			if tc.upstream != "" {
				d.client.noteUpstream("c1", tc.upstream)
			}
			_, _, err := d.openConnect(t, tc.data)
			reason, message := rejectionMessage(t, err)
			assert.Equal(t, tc.reason, reason)
			if tc.message != "" {
				assert.Equal(t, tc.message, message)
			}
			assert.Equal(t, tc.dropped, f.drops())
		})
	}
}

// The check of an attachment makes no lookup: allowed or not is decided by the address the stream is connected to.
func TestUpstreamAllowedNoLookup(t *testing.T) {
	old := lookupIP
	lookupIP = func(string) ([]net.IP, error) { t.Fatal("a lookup"); return nil, nil }
	t.Cleanup(func() { lookupIP = old })
	for _, tc := range []struct {
		rules            []string
		upstream, target string
		allowed, err     bool
	}{
		{nil, "10.0.0.1:22", "db.example:22", true, false},
		{[]string{"10.0.0.0/24"}, "10.0.0.1:22", "db.example:22", true, false},
		{[]string{"10.0.0.0/24:22"}, "10.0.0.1:22", "db.example:22", true, false},
		{[]string{"10.0.0.0/24:23"}, "10.0.0.1:22", "db.example:22", false, false},
		{[]string{"10.0.1.0/24"}, "10.0.0.1:22", "db.example:22", false, false},
		{[]string{"22"}, "127.0.0.1:22", "localhost:22", true, false},
		{[]string{"22"}, "[::1]:22", "localhost:22", true, false},
		{[]string{"22"}, "10.0.0.1:22", "db.example:22", false, false},
		{[]string{"x.y"}, "10.0.0.1:22", "db.example:22", false, true},
	} {
		ok, err := upstreamAllowed(tc.rules, tc.upstream, tc.target)
		assert.Equal(t, tc.allowed, ok, "%v %s", tc.rules, tc.upstream)
		assert.Equal(t, tc.err, err != nil, "%v %s: %v", tc.rules, tc.upstream, err)
	}
}

// With resuming off, an attachment is unknown.
func TestAttachChannelResumeOff(t *testing.T) {
	d := newDeviceSSH(t, true)
	_, _, err := d.openConnect(t, attachRequest("127.0.0.1:22", personKey(t).Fingerprint(), "c1"))
	reason, message := rejectionMessage(t, err)
	assert.Equal(t, ssh.ConnectionFailed, reason)
	assert.Equal(t, resumeUnknown, message)
}

// An attachment is refused like any person's connection when the client refuses people.
func TestAttachChannelPeopleRefused(t *testing.T) {
	d := newDeviceSSHConfig(t, true, connectionsConfig(true, false))
	_, _, err := d.openConnect(t, attachRequest("127.0.0.1:22", personKey(t).Fingerprint(), "c1"))
	reason, message := rejectionMessage(t, err)
	assert.Equal(t, ssh.Prohibited, reason)
	assert.Equal(t, chshare.RefusedPrefix+" "+chshare.RefusePeople, message)
}

// fakeConn is the connection to the server for the liveness watch.
type fakeConn struct {
	answer   atomic.Bool // answer pings at once; else never
	pings    atomic.Int32
	noReply  atomic.Int32 // pings that want no answer
	blocked  atomic.Bool  // every write blocks until the connection closes
	inFlight atomic.Int32 // requests being sent now
	closed   chan struct{}
	once     sync.Once
}

func newFakeConn(answer bool) *fakeConn {
	f := &fakeConn{closed: make(chan struct{})}
	f.answer.Store(answer)
	return f
}

func (f *fakeConn) SendRequest(_ string, wantReply bool, _ []byte) (bool, []byte, error) {
	f.inFlight.Add(1)
	defer f.inFlight.Add(-1)
	if f.blocked.Load() {
		<-f.closed
		return false, nil, io.EOF
	}
	if !wantReply {
		f.noReply.Add(1)
		return false, nil, nil
	}
	f.pings.Add(1)
	if f.answer.Load() {
		return true, nil, nil
	}
	<-f.closed
	return false, nil, io.EOF
}

func (f *fakeConn) Close() error {
	f.once.Do(func() { close(f.closed) })
	return nil
}

func (f *fakeConn) isClosed() bool {
	select {
	case <-f.closed:
		return true
	default:
		return false
	}
}

func TestLivenessClosesASilentConnection(t *testing.T) {
	c := newDeviceSSH(t, true).client
	c.resume.t = shortTimings
	conn := newFakeConn(false)
	start := time.Now()
	done := make(chan struct{})
	go func() {
		c.watchLiveness(conn, nil, make(chan struct{}), func() int { return 1 })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the silent connection wasn't closed")
	}
	assert.True(t, conn.isClosed())
	assert.GreaterOrEqual(t, time.Since(start), shortTimings.pingTimeout)
	assert.Equal(t, int32(1), conn.pings.Load(), "one ping waiting for an answer at a time")
	// meanwhile something goes every shortTimings.ping: about 8 in 0.4 s
	assert.GreaterOrEqual(t, conn.noReply.Load(), int32(4), "it kept sending while the answer didn't come")
}

// A connection whose writes block (a full send buffer) holds at most one ping that wants an answer and one that
// doesn't: nothing piles up.
func TestLivenessBlockedWritesDontPileUp(t *testing.T) {
	c := newDeviceSSH(t, true).client
	c.resume.t = shortTimings
	conn := newFakeConn(false)
	conn.blocked.Store(true)
	done, gone := make(chan struct{}), make(chan struct{})
	go func() {
		c.watchLiveness(conn, time.Now, gone, func() int { return 1 }) // bytes keep coming
		close(done)
	}()
	time.Sleep(10 * shortTimings.ping)
	assert.Equal(t, int32(2), conn.inFlight.Load(), "one of each kind on its way")
	close(gone)
	<-done
	_ = conn.Close()
}

// While bytes keep coming (bulk data from the server), the client still sends every shortTimings.ping.
func TestLivenessSendsWhileHearing(t *testing.T) {
	c := newDeviceSSH(t, true).client
	c.resume.t = shortTimings
	conn := newFakeConn(false) // the answers wait behind the data
	var attached atomic.Int32
	attached.Store(1)
	done := make(chan struct{})
	go func() {
		c.watchLiveness(conn, time.Now, make(chan struct{}), func() int { return int(attached.Load()) })
		close(done)
	}()
	time.Sleep(20 * shortTimings.ping)
	sent := conn.pings.Load() + conn.noReply.Load()
	assert.GreaterOrEqual(t, sent, int32(12), "about one every shortTimings.ping")
	assert.LessOrEqual(t, sent, int32(24))
	attached.Store(0)
	<-done
	_ = conn.Close()
}

// Any bytes from the server count as life, also when a ping's answer waits behind them.
func TestLivenessBytesCount(t *testing.T) {
	c := newDeviceSSH(t, true).client
	c.resume.t = shortTimings
	conn := newFakeConn(false)
	defer conn.Close()
	var attached atomic.Int32
	attached.Store(1)
	done := make(chan struct{})
	go func() {
		c.watchLiveness(conn, time.Now, make(chan struct{}), func() int { return int(attached.Load()) })
		close(done)
	}()
	time.Sleep(3 * shortTimings.pingTimeout)
	assert.False(t, conn.isClosed())
	attached.Store(0)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the watch didn't end without attached streams")
	}
}

func TestLivenessAnsweredPings(t *testing.T) {
	c := newDeviceSSH(t, true).client
	c.resume.t = shortTimings
	conn := newFakeConn(true)
	var attached atomic.Int32
	attached.Store(1)
	gone := make(chan struct{})
	done := make(chan struct{})
	go func() {
		c.watchLiveness(conn, nil, gone, func() int { return int(attached.Load()) })
		close(done)
	}()
	time.Sleep(3 * shortTimings.pingTimeout)
	assert.False(t, conn.isClosed())
	pings := conn.pings.Load()
	// every shortTimings.ping: about 24 in 1.2 s
	assert.GreaterOrEqual(t, pings, int32(10))
	assert.LessOrEqual(t, pings, int32(30))
	close(gone)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the watch didn't end with its connection")
	}
}

// Without attached resumable streams nothing is sent: no load beyond the keepalive of before.
func TestLivenessIdle(t *testing.T) {
	c := newDeviceSSH(t, true).client
	c.resume.t = shortTimings
	conn := newFakeConn(true)
	done := make(chan struct{})
	go func() {
		c.watchLiveness(conn, nil, make(chan struct{}), func() int { return 0 })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the watch runs without attached streams")
	}
	assert.Equal(t, int32(0), conn.pings.Load())
}

// The watch starts only for a server that routes attachments, and only while a stream is attached.
func TestLivenessStartsOnlyWhenAttached(t *testing.T) {
	c := newDeviceSSH(t, true).client
	f := &fakeHolder{}
	withFakeHolder(c, f)
	var pings atomic.Int32
	d := connectDeviceSSH(t, c, func(r *ssh.Request) {
		if r.Type == comm.RequestTypePing {
			pings.Add(1)
		}
		if r.WantReply {
			_ = r.Reply(true, nil)
		}
	})
	putCapabilities(t, d, models.Capabilities{ResumeVersion: session.ResumeVersion})
	time.Sleep(200 * time.Millisecond)
	assert.Equal(t, int32(0), pings.Load(), "no stream: no pings")
	c.resume.mu.Lock()
	watching := c.resume.watching
	c.resume.mu.Unlock()
	assert.Nil(t, watching)
}

func TestHoldingWait(t *testing.T) {
	c, _ := newRefusingClient(t, &clientconfig.Config{})
	f := &fakeHolder{}
	withFakeHolder(c, f)
	assert.Equal(t, 10*time.Minute, c.holdingWait(10*time.Minute))
	assert.Equal(t, time.Second, c.holdingWait(time.Second))

	f.held = []session.HeldStream{{ConnectionID: "c1"}}
	for range 100 {
		d := c.holdingWait(10 * time.Minute)
		assert.GreaterOrEqual(t, d, shortTimings.maxWait/2)
		assert.LessOrEqual(t, d, shortTimings.maxWait)
	}
	assert.Equal(t, time.Second, c.holdingWait(time.Second))

	// the backoff of the connection loop
	c.configHolder.Connection.MaxRetryInterval = 10 * time.Minute
	b := c.newConnectionBackoff()
	for range 20 {
		assert.LessOrEqual(t, c.retryDelay(b, assert.AnError), shortTimings.maxWait)
	}
	// a refusal for the organization waits as before
	d := c.retryDelay(b, errorString(organizationRefusal+" is suspended"))
	assert.Greater(t, d, shortTimings.maxWait)
}

type errorString string

func (e errorString) Error() string { return string(e) }

// Stopping the client ends everything it holds, once.
func TestCloseEndsHeld(t *testing.T) {
	c, _ := newRefusingClient(t, &clientconfig.Config{})
	f := &fakeHolder{}
	withFakeHolder(c, f)
	require.NoError(t, c.Close())
	c.closeResume()
	assert.Equal(t, 1, f.closed)
}

// Only the end marker of a stream that ended cleanly is left: no settings or address to check, AcceptAttach answers.
func TestAttachChannelEndedSkipsChecks(t *testing.T) {
	const target = "127.0.0.1:22"
	person := personKey(t).Fingerprint()
	d := newDeviceSSH(t, true, "10.0.0.1")
	f := &fakeHolder{streams: map[string][2]string{"c1": {person, target}}, ended: map[string]bool{"c1": true}}
	withFakeHolder(d.client, f)
	ch, _, err := d.openConnect(t, attachRequest(target, person, "c1"))
	require.NoError(t, err, "rejected before AcceptAttach")
	ch.Close()
	assert.Empty(t, f.drops())
}
