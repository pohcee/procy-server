package chclient

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/session"
)

// connectTarget is a TCP echo service that counts its connections.
type connectTarget struct {
	addr  string
	conns atomic.Int32
}

func newConnectTarget(t *testing.T) *connectTarget {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	ct := &connectTarget{addr: l.Addr().String()}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			ct.conns.Add(1)
			go func() {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	return ct
}

// deviceSSH is a client's connectStreams on one end of an SSH connection; the test is the server on the other.
type deviceSSH struct {
	client *Client
	server ssh.Conn
}

func newDeviceSSH(t *testing.T, withKey bool, tunnelAllowed ...string) *deviceSSH {
	t.Helper()
	return newDeviceSSHConfig(t, withKey, &clientconfig.Config{
		Client: clientconfig.ClientConfig{TunnelAllowed: tunnelAllowed},
	})
}

// newDeviceSSHConfig is newDeviceSSH with the client's whole configuration.
func newDeviceSSHConfig(t *testing.T, withKey bool, cfg *clientconfig.Config) *deviceSSH {
	t.Helper()
	c := &Client{
		Logger:       logger.NewLogger("client", logger.LogOutput{File: discardLog()}, logger.LogLevelDebug),
		configHolder: &ClientConfigHolder{Config: cfg},
	}
	if withKey {
		k, err := session.LoadOrCreateKey(filepath.Join(t.TempDir(), DeviceKeyFile))
		require.NoError(t, err)
		c.deviceKey = k
	}
	return connectDeviceSSH(t, c)
}

// connectDeviceSSH gives c a new SSH connection, as when it connects to the server (again).
// serverRequests, if given, gets the client's global requests; else they are refused.
func connectDeviceSSH(t *testing.T, c *Client, serverRequests ...func(*ssh.Request)) *deviceSSH {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(hostPriv)
	require.NoError(t, err)
	serverConf := &ssh.ServerConfig{NoClientAuth: true}
	serverConf.AddHostKey(signer)

	type srv struct {
		conn ssh.Conn
		err  error
	}
	srvCh := make(chan srv, 1)
	go func() {
		nc, err := l.Accept()
		if err != nil {
			srvCh <- srv{nil, err}
			return
		}
		conn, chans, reqs, err := ssh.NewServerConn(nc, serverConf)
		if err == nil {
			if len(serverRequests) > 0 {
				go func() {
					for r := range reqs {
						serverRequests[0](r)
					}
				}()
			} else {
				go ssh.DiscardRequests(reqs)
			}
			go func() {
				for ch := range chans {
					_ = ch.Reject(ssh.Prohibited, "test server")
				}
			}()
		}
		srvCh <- srv{conn, err}
	}()
	nc, err := net.Dial("tcp", l.Addr().String())
	require.NoError(t, err)
	cconn, chans, reqs, err := ssh.NewClientConn(nc, "", &ssh.ClientConfig{User: "u",
		HostKeyCallback: ssh.InsecureIgnoreHostKey()}) // #nosec G106 -- test
	require.NoError(t, err)
	// the device's global requests (commands, check_port, …) as the client serves them
	go c.handleSSHRequests(context.Background(), &sshClientConnection{Connection: cconn, Requests: reqs})
	go c.connectStreams(chans)
	s := <-srvCh
	require.NoError(t, s.err)
	t.Cleanup(func() { s.conn.Close(); cconn.Close() })
	return &deviceSSH{client: c, server: s.conn}
}

// discardLog is a log file nobody reads and that stays open: a client's streams may still log when its test is over,
// and on Windows closing a file that is being written to can block for good (Go 1.26.11).
var discardLog = sync.OnceValue(func() *os.File {
	f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		panic(err)
	}
	return f
})

func testLogFile(t *testing.T) *os.File {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "client.log"))
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	return f
}

func channelRequest(target, personKey string) session.ChannelRequest {
	return session.ChannelRequest{V: session.Version, ALPN: session.ALPNPerson, Person: "jason",
		PersonKey: personKey, Target: target, ConnectionID: "c1"}
}

// openConnect opens a procy-connect channel as the server would, and returns it with the device's results.
func (d *deviceSSH) openConnect(t *testing.T, data []byte) (ssh.Channel, <-chan session.Result, error) {
	t.Helper()
	ch, reqs, err := d.server.OpenChannel(session.ChannelType, data)
	if err != nil {
		return nil, nil, err
	}
	results := make(chan session.Result, 4)
	go func() {
		for r := range reqs {
			if r.Type == session.ResultRequest {
				var res session.Result
				if json.Unmarshal(r.Payload, &res) == nil {
					results <- res
				}
			}
			if r.WantReply {
				_ = r.Reply(false, nil)
			}
		}
		close(results)
	}()
	return ch, results, nil
}

// keepOpen is a channel whose Close leaves it open, as the server's end does until the device's result.
type keepOpen struct{ ssh.Channel }

func (keepOpen) Close() error { return nil }

func rejection(t *testing.T, err error) ssh.RejectionReason {
	t.Helper()
	var oce *ssh.OpenChannelError
	require.True(t, errors.As(err, &oce), "not a rejection: %v", err)
	return oce.Reason
}

func personKey(t *testing.T) session.Key {
	t.Helper()
	k, err := session.LoadOrCreateKey(filepath.Join(t.TempDir(), "person.key"))
	require.NoError(t, err)
	return k
}

func result(t *testing.T, results <-chan session.Result) session.Result {
	t.Helper()
	select {
	case r, ok := <-results:
		if !ok {
			t.Fatal("the channel ended without a result")
		}
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("no result from the device")
		return session.Result{}
	}
}

func TestConnectReachesTarget(t *testing.T) {
	target := newConnectTarget(t)
	d := newDeviceSSH(t, true)
	person := personKey(t)
	data, _ := json.Marshal(channelRequest(target.addr, person.Fingerprint()))
	ch, results, err := d.openConnect(t, data)
	require.NoError(t, err)
	conn, err := session.Dial(context.Background(), ch, session.DialOptions{Key: person,
		PeerKey: d.client.deviceKey.Fingerprint(), ALPN: session.ALPNPerson, Hello: session.Hello{Target: target.addr}})
	require.NoError(t, err)
	defer conn.Close()
	assert.Equal(t, session.Result{OK: true}, result(t, results))
	msg := bytes.Repeat([]byte("INVOICE-MARKER"), 5000)
	go func() { _, _ = conn.Write(msg) }()
	got := make([]byte, len(msg))
	_, err = io.ReadFull(conn, got)
	require.NoError(t, err)
	assert.Equal(t, msg, got)
}

func TestConnectTunnelAllowed(t *testing.T) {
	target := newConnectTarget(t)
	d := newDeviceSSH(t, true, "192.0.2.0/24:22")
	data, _ := json.Marshal(channelRequest(target.addr, personKey(t).Fingerprint()))
	_, _, err := d.openConnect(t, data)
	assert.Equal(t, ssh.Prohibited, rejection(t, err))
	assert.Zero(t, target.conns.Load())
}

func TestConnectWrongPersonKey(t *testing.T) {
	target := newConnectTarget(t)
	d := newDeviceSSH(t, true)
	data, _ := json.Marshal(channelRequest(target.addr, personKey(t).Fingerprint()))
	ch, results, err := d.openConnect(t, data)
	require.NoError(t, err)
	defer ch.Close()
	// Dial closes what it was given when it fails; the server keeps the device's channel open until the result has
	// come, so does this test.
	_, err = session.Dial(context.Background(), keepOpen{ch}, session.DialOptions{Key: personKey(t),
		PeerKey: d.client.deviceKey.Fingerprint(), ALPN: session.ALPNPerson, Hello: session.Hello{Target: target.addr}})
	var refused *session.Refused
	require.True(t, errors.As(err, &refused), "%v", err)
	assert.Equal(t, session.CodeWrongKey, refused.Code)
	assert.Equal(t, session.Result{Code: session.CodeWrongKey}, result(t, results))
	assert.Zero(t, target.conns.Load())
}

func TestConnectServerChangesTarget(t *testing.T) {
	target := newConnectTarget(t)
	other := newConnectTarget(t)
	d := newDeviceSSH(t, true)
	person := personKey(t)
	data, _ := json.Marshal(channelRequest(other.addr, person.Fingerprint()))
	ch, results, err := d.openConnect(t, data)
	require.NoError(t, err)
	defer ch.Close()
	_, err = session.Dial(context.Background(), keepOpen{ch}, session.DialOptions{Key: person,
		PeerKey: d.client.deviceKey.Fingerprint(), ALPN: session.ALPNPerson, Hello: session.Hello{Target: target.addr}})
	var refused *session.Refused
	require.True(t, errors.As(err, &refused), "%v", err)
	assert.Equal(t, session.CodeBadHello, refused.Code)
	assert.Equal(t, session.Result{Code: session.CodeBadHello}, result(t, results))
	assert.Zero(t, target.conns.Load())
	assert.Zero(t, other.conns.Load())
}

func TestConnectDoorALPN(t *testing.T) {
	target := newConnectTarget(t)
	d := newDeviceSSH(t, true)
	req := channelRequest(target.addr, personKey(t).Fingerprint())
	for name, change := range map[string]func(r *session.ChannelRequest){
		"door":      func(r *session.ChannelRequest) { r.ALPN = session.ALPNDoor },
		"version 2": func(r *session.ChannelRequest) { r.V = 2 },
		"no key":    func(r *session.ChannelRequest) { r.PersonKey = "" },
		"no target": func(r *session.ChannelRequest) { r.Target = "" },
	} {
		t.Run(name, func(t *testing.T) {
			r := req
			change(&r)
			data, _ := json.Marshal(r)
			_, _, err := d.openConnect(t, data)
			assert.Equal(t, ssh.ConnectionFailed, rejection(t, err))
		})
	}
	assert.Zero(t, target.conns.Load())
}

func TestConnectChannelIsNeverAnAddress(t *testing.T) {
	target := newConnectTarget(t)
	d := newDeviceSSH(t, true)
	for _, data := range []string{target.addr, target.addr + "/tcp", ""} {
		_, _, err := d.openConnect(t, []byte(data))
		assert.Equal(t, ssh.ConnectionFailed, rejection(t, err), data)
	}
	time.Sleep(50 * time.Millisecond)
	assert.Zero(t, target.conns.Load())
}

func TestRportChannelUnchanged(t *testing.T) {
	target := newConnectTarget(t)
	for name, withKey := range map[string]bool{"with key": true, "without key": false} {
		t.Run(name, func(t *testing.T) {
			d := newDeviceSSH(t, withKey)
			ch, reqs, err := d.server.OpenChannel("rport", []byte(target.addr))
			require.NoError(t, err)
			go ssh.DiscardRequests(reqs)
			_, err = ch.Write([]byte("ping"))
			require.NoError(t, err)
			b := make([]byte, 4)
			_, err = io.ReadFull(ch, b)
			require.NoError(t, err)
			assert.Equal(t, "ping", string(b))
			ch.Close()

			denied := newDeviceSSH(t, withKey, "192.0.2.0/24:22")
			_, _, err = denied.server.OpenChannel("rport", []byte(target.addr))
			assert.Equal(t, ssh.Prohibited, rejection(t, err))
		})
	}
}

func TestConnectNoKey(t *testing.T) {
	target := newConnectTarget(t)
	d := newDeviceSSH(t, false)
	data, _ := json.Marshal(channelRequest(target.addr, personKey(t).Fingerprint()))
	_, _, err := d.openConnect(t, data)
	assert.Equal(t, ssh.UnknownChannelType, rejection(t, err))
	assert.Zero(t, target.conns.Load())
}

func TestUploadDoesNotBlockConnect(t *testing.T) {
	target := newConnectTarget(t)
	d := newDeviceSSH(t, true)
	// A busy channel: an rport stream whose sender fills it and nobody reads the echo.
	busy, reqs, err := d.server.OpenChannel("rport", []byte(target.addr))
	require.NoError(t, err)
	go ssh.DiscardRequests(reqs)
	go func() {
		chunk := make([]byte, 1<<16)
		for {
			if _, err := busy.Write(chunk); err != nil {
				return
			}
		}
	}()
	time.Sleep(100 * time.Millisecond)

	person := personKey(t)
	data, _ := json.Marshal(channelRequest(target.addr, person.Fingerprint()))
	start := time.Now()
	ch, _, err := d.openConnect(t, data)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := session.Dial(ctx, ch, session.DialOptions{Key: person, PeerKey: d.client.deviceKey.Fingerprint(),
		ALPN: session.ALPNPerson, Hello: session.Hello{Target: target.addr}})
	require.NoError(t, err)
	conn.Close()
	assert.Less(t, time.Since(start), time.Second)
}

// fakeResolver answers lookupIP from answers, one per lookup (the last one again after that), and counts lookups.
func fakeResolver(t *testing.T, host string, answers ...[]net.IP) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	old := lookupIP
	lookupIP = func(h string) ([]net.IP, error) {
		if h != host {
			return nil, errors.New("no such host")
		}
		i := int(n.Add(1)) - 1
		if i >= len(answers) {
			i = len(answers) - 1
		}
		return answers[i], nil
	}
	t.Cleanup(func() { lookupIP = old })
	return &n
}

// connectTo opens a person's connection to target and returns the device's result.
func connectTo(t *testing.T, d *deviceSSH, target string) (session.Result, error) {
	t.Helper()
	person := personKey(t)
	data, _ := json.Marshal(channelRequest(target, person.Fingerprint()))
	ch, results, err := d.openConnect(t, data)
	if err != nil {
		return session.Result{}, err
	}
	conn, err := session.Dial(context.Background(), ch, session.DialOptions{Key: person,
		PeerKey: d.client.deviceKey.Fingerprint(), ALPN: session.ALPNPerson, Hello: session.Hello{Target: target}})
	if err == nil {
		defer conn.Close()
	}
	return result(t, results), nil
}

// The name is resolved once: the dial goes to the addresses tunnel_allowed was checked against, even when the name
// would now resolve elsewhere (DNS rebinding).
func TestConnectTunnelAllowedResolvesOnce(t *testing.T) {
	target := newConnectTarget(t)
	_, port, _ := net.SplitHostPort(target.addr)
	lookups := fakeResolver(t, "target.test", []net.IP{net.ParseIP("127.0.0.1")}, []net.IP{net.ParseIP("192.0.2.1")})
	d := newDeviceSSH(t, true, "127.0.0.1")
	res, err := connectTo(t, d, net.JoinHostPort("target.test", port))
	require.NoError(t, err)
	assert.Equal(t, session.Result{OK: true}, res)
	// the target counts a connection when it accepts it, which may be after the dial succeeded
	assert.Eventually(t, func() bool { return target.conns.Load() == 1 }, 5*time.Second, 10*time.Millisecond)
	assert.EqualValues(t, 1, lookups.Load())
}

// Every address of the name must be allowed.
func TestConnectTunnelAllowedEveryAddress(t *testing.T) {
	target := newConnectTarget(t)
	_, port, _ := net.SplitHostPort(target.addr)
	fakeResolver(t, "target.test", []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("192.0.2.1")})
	d := newDeviceSSH(t, true, "127.0.0.1")
	_, err := connectTo(t, d, net.JoinHostPort("target.test", port))
	assert.Equal(t, ssh.Prohibited, rejection(t, err))
	assert.Zero(t, target.conns.Load())
}

// The checked addresses are tried in order.
func TestConnectTunnelAllowedTriesAddresses(t *testing.T) {
	target := newConnectTarget(t)
	_, port, _ := net.SplitHostPort(target.addr)
	// nothing listens on 127.0.0.2 at the target's port
	fakeResolver(t, "target.test", []net.IP{net.ParseIP("127.0.0.2"), net.ParseIP("127.0.0.1")})
	d := newDeviceSSH(t, true, "127.0.0.0/8")
	res, err := connectTo(t, d, net.JoinHostPort("target.test", port))
	require.NoError(t, err)
	assert.Equal(t, session.Result{OK: true}, res)
	// the target counts a connection when it accepts it, which may be after the dial succeeded
	assert.Eventually(t, func() bool { return target.conns.Load() == 1 }, 5*time.Second, 10*time.Millisecond)
}
