package clienttunnel

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

// A normal end of a stream (the device ends its direction while its connection stays up) isn't held back: procy
// connect, website terminals and agent access see it at once.
func TestCleanEOFAtOnce(t *testing.T) {
	d := newDevice(t, nil)
	req := target(t, func(c net.Conn) { _, _ = c.Write([]byte("hello")) }) // says hello and closes
	s, err := OpenStream(context.Background(), d.conn, req, StreamOptions{})
	require.NoError(t, err)
	defer s.Close()
	readGreeting(t, s)
	start := time.Now()
	_, err = s.Read(make([]byte, 1))
	took := time.Since(start)
	require.ErrorIs(t, err, io.EOF)
	t.Logf("EOF took %s after the greeting", took)
	if took >= eofGrace {
		t.Errorf("a clean end took %s: it waited eofGrace although the device's connection is up", took)
	}
}

// A target that ended normally, whose device connection ends just after (the device's Procy client stops, or
// reconnects), is a normal end, not a lost connection.
func TestCleanEndThenDisconnect(t *testing.T) {
	ended := make(chan struct{})
	d := newDevice(t, func(ch ssh.NewChannel) {
		c, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		_, _ = c.Write([]byte("hello"))
		_ = c.CloseWrite() // the target ended normally
		_ = c.Close()
		close(ended)
	})
	req := target(t, func(net.Conn) {})
	s, err := OpenStream(context.Background(), d.conn, req, StreamOptions{})
	require.NoError(t, err)
	defer s.Close()
	readGreeting(t, s)
	<-ended
	time.Sleep(20 * time.Millisecond)
	_ = d.cl.Close() // the device's client goes away right after
	_, err = s.Read(make([]byte, 1))
	if errors.Is(err, ErrDeviceConnectionLost) {
		t.Errorf("a target that ended normally is reported as lost: %v", err)
	}
}
