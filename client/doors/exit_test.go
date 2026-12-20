package doors

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/session"
)

type exitEnv struct {
	m        *Manager
	server   ssh.Conn // the test is the server
	echo     *echoTarget
	entryKey session.Key
	exitKey  session.Key
}

// newExitEnv is a manager whose exit entry trusts entryKey for target (the echo service when ""), behind an SSH
// connection whose server end the test holds.
func newExitEnv(t *testing.T, target string) *exitEnv {
	t.Helper()
	e := &exitEnv{echo: newEchoTarget(t), entryKey: newKey(t), exitKey: newKey(t)}
	if target == "" {
		target = e.echo.addr
	}
	e.m, _ = newManager(t, clientconfig.DoorsConfig{Enabled: true, Exit: []clientconfig.DoorExit{
		{Target: target, EntryKeys: []string{e.entryKey.Fingerprint()}}}}, e.exitKey)
	e.server = sshPair(t, func(ch ssh.NewChannel) {
		if ch.ChannelType() == doors.ChannelExit {
			go e.m.HandleExit(ch)
			return
		}
		_ = ch.Reject(ssh.UnknownChannelType, "test")
	})
	return e
}

// sshPair runs handle for every channel that the server end opens, and returns that end.
func sshPair(t *testing.T, handle func(ssh.NewChannel)) ssh.Conn {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(hostPriv)
	require.NoError(t, err)
	conf := &ssh.ServerConfig{NoClientAuth: true}
	conf.AddHostKey(signer)
	type res struct {
		conn ssh.Conn
		err  error
	}
	srv := make(chan res, 1)
	go func() {
		nc, err := l.Accept()
		if err != nil {
			srv <- res{nil, err}
			return
		}
		conn, chans, reqs, err := ssh.NewServerConn(nc, conf)
		if err == nil {
			go ssh.DiscardRequests(reqs)
			go func() {
				for ch := range chans {
					_ = ch.Reject(ssh.Prohibited, "test")
				}
			}()
		}
		srv <- res{conn, err}
	}()
	nc, err := net.Dial("tcp", l.Addr().String())
	require.NoError(t, err)
	cconn, chans, reqs, err := ssh.NewClientConn(nc, "", &ssh.ClientConfig{User: "u",
		HostKeyCallback: ssh.InsecureIgnoreHostKey()}) // #nosec G106 -- test
	require.NoError(t, err)
	go ssh.DiscardRequests(reqs)
	go func() {
		for ch := range chans {
			handle(ch)
		}
	}()
	s := <-srv
	require.NoError(t, s.err)
	t.Cleanup(func() { s.conn.Close(); cconn.Close() })
	return s.conn
}

func exitOpen() []byte {
	b, _ := json.Marshal(doors.ExitOpen{V: doors.Version, DoorID: "d1", EntryName: "ct-gateway", ConnectionID: "c1"})
	return b
}

// door opens a procy-door-exit channel as the server would, and dials through it as the entry would.
func (e *exitEnv) door(t *testing.T, key session.Key, alpn, target string) (session.Conn, error) {
	t.Helper()
	ch, reqs, err := e.server.OpenChannel(doors.ChannelExit, exitOpen())
	if err != nil {
		return nil, err
	}
	go ssh.DiscardRequests(reqs)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return session.Dial(ctx, ch, session.DialOptions{Key: key, PeerKey: e.exitKey.Fingerprint(), ALPN: alpn,
		Hello: session.Hello{Target: target}})
}

func refusedCode(t *testing.T, err error) string {
	t.Helper()
	var r *session.Refused
	require.True(t, errors.As(err, &r), "not a refusal: %v", err)
	return r.Code
}

func roundTrip(t *testing.T, c session.Conn) {
	t.Helper()
	defer c.Close()
	_, err := c.Write([]byte("PATIENT^MARKER"))
	require.NoError(t, err)
	require.NoError(t, c.CloseWrite())
	got, err := io.ReadAll(c)
	require.NoError(t, err)
	assert.Equal(t, "PATIENT^MARKER", string(got))
}

func TestExitDialsConfiguredTarget(t *testing.T) {
	e := newExitEnv(t, "")
	c, err := e.door(t, e.entryKey, session.ALPNDoor, e.echo.addr)
	require.NoError(t, err)
	roundTrip(t, c)
	assert.Equal(t, int32(1), e.echo.conns.Load())
}

// Decision 4: an exit target may be a name; the exit resolves it and dials only those addresses.
func TestExitHostnameTarget(t *testing.T) {
	e := newExitEnv(t, "")
	target := "localhost:" + portOf(t, e.echo.addr)
	e.m, _ = newManager(t, clientconfig.DoorsConfig{Enabled: true, Exit: []clientconfig.DoorExit{
		{Target: target, EntryKeys: []string{e.entryKey.Fingerprint()}}}}, e.exitKey)
	c, err := e.door(t, e.entryKey, session.ALPNDoor, "LocalHost:"+portOf(t, e.echo.addr))
	require.NoError(t, err)
	roundTrip(t, c)
}

func TestExitUnknownKey(t *testing.T) {
	e := newExitEnv(t, "")
	_, err := e.door(t, newKey(t), session.ALPNDoor, e.echo.addr)
	assert.Equal(t, doors.CodeNotConfigured, refusedCode(t, err))
	assert.Equal(t, int32(0), e.echo.conns.Load())
}

func TestExitOtherTarget(t *testing.T) {
	e := newExitEnv(t, "")
	other := newEchoTarget(t)
	_, err := e.door(t, e.entryKey, session.ALPNDoor, other.addr)
	assert.Equal(t, doors.CodeNotConfigured, refusedCode(t, err))
	_, err = e.door(t, e.entryKey, session.ALPNDoor, "not an address")
	assert.Equal(t, doors.CodeNotConfigured, refusedCode(t, err))
	assert.Equal(t, int32(0), e.echo.conns.Load())
	assert.Equal(t, int32(0), other.conns.Load())
}

func TestExitPersonALPN(t *testing.T) {
	e := newExitEnv(t, "")
	_, err := e.door(t, e.entryKey, session.ALPNPerson, e.echo.addr)
	require.Error(t, err)
	var r *session.Refused
	assert.False(t, errors.As(err, &r), "the handshake succeeded and was refused later: %v", err)
	assert.Equal(t, int32(0), e.echo.conns.Load())
}

func TestExitNoKey(t *testing.T) {
	e := newExitEnv(t, "")
	e.m.key = session.Key{}
	_, _, err := e.server.OpenChannel(doors.ChannelExit, exitOpen())
	assert.Equal(t, ssh.UnknownChannelType, rejection(t, err))
	assert.Equal(t, int32(0), e.echo.conns.Load())
}

func rejection(t *testing.T, err error) ssh.RejectionReason {
	t.Helper()
	var oce *ssh.OpenChannelError
	require.True(t, errors.As(err, &oce), "not a rejection: %v", err)
	return oce.Reason
}

func TestExitChannelIsNeverAnAddress(t *testing.T) {
	e := newExitEnv(t, "")
	for _, data := range [][]byte{
		[]byte(e.echo.addr),
		[]byte(e.echo.addr + "/tcp"),
		nil,
		[]byte(`{"v":2,"door_id":"d1"}`),
		[]byte(`{"v":1}`),
	} {
		_, _, err := e.server.OpenChannel(doors.ChannelExit, data)
		assert.Equal(t, ssh.ConnectionFailed, rejection(t, err), "%q", data)
	}
	assert.Equal(t, int32(0), e.echo.conns.Load())
}

func TestExitTargetUnreachable(t *testing.T) {
	exitDialTimeout = 300 * time.Millisecond
	t.Cleanup(func() { exitDialTimeout = 10 * time.Second })
	closed := freeAddr(t, "127.0.0.1")
	for _, target := range []string{closed, "192.0.2.1:104"} {
		e := newExitEnv(t, target)
		t0 := time.Now()
		_, err := e.door(t, e.entryKey, session.ALPNDoor, target)
		assert.Equal(t, session.CodeUnreachable, refusedCode(t, err), target)
		assert.Less(t, time.Since(t0), 3*time.Second, target)
	}
}

func TestExitDoesNotBlock(t *testing.T) {
	e := newExitEnv(t, "")
	// a setup that hangs: the channel is open and nothing is sent
	hung, reqs, err := e.server.OpenChannel(doors.ChannelExit, exitOpen())
	require.NoError(t, err)
	defer hung.Close()
	go ssh.DiscardRequests(reqs)

	done := make(chan error, 1)
	go func() {
		c, err := e.door(t, e.entryKey, session.ALPNDoor, e.echo.addr)
		if err == nil {
			c.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("a door waited for another's setup")
	}
}

// A channel on which nothing comes is closed within the setup timeout.
func TestExitSetupTimeout(t *testing.T) {
	setupTimeout = 300 * time.Millisecond
	t.Cleanup(func() { setupTimeout = 30 * time.Second })
	e := newExitEnv(t, "")
	ch, reqs, err := e.server.OpenChannel(doors.ChannelExit, exitOpen())
	require.NoError(t, err)
	go ssh.DiscardRequests(reqs)
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, ch)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the exit kept a silent channel open")
	}
	assert.Equal(t, int32(0), e.echo.conns.Load())
}
