package chserver

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

// connectTestDevice returns the device's end of an SSH connection whose channels cl handles.
func connectTestDevice(t *testing.T, cl *ClientListener) ssh.Conn {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)
	serverConfig := &ssh.ServerConfig{NoClientAuth: true}
	serverConfig.AddHostKey(signer)

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		conn, chans, reqs, err := ssh.NewServerConn(c, serverConfig)
		if err != nil {
			_ = c.Close()
			return
		}
		go ssh.DiscardRequests(reqs)
		cl.handleSSHChannels(conn, testLog, chans, nil)
	}()

	c, err := net.Dial("tcp", l.Addr().String())
	require.NoError(t, err)
	device, _, reqs, err := ssh.NewClientConn(c, "", &ssh.ClientConfig{HostKeyCallback: ssh.FixedHostKey(signer.PublicKey())})
	require.NoError(t, err)
	t.Cleanup(func() { _ = device.Close() })
	go ssh.DiscardRequests(reqs)
	return device
}

func TestUnknownChannelTypesAreRefused(t *testing.T) {
	target, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer target.Close()
	dialed := make(chan struct{}, 10)
	go func() {
		for {
			c, err := target.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
			dialed <- struct{}{}
		}
	}()

	device := connectTestDevice(t, &ClientListener{logger: testLog, server: &listenerServices{}})
	for _, typ := range []string{"rport", "direct-tcpip", "anything", ""} {
		ch, _, err := device.OpenChannel(typ, []byte(target.Addr().String()))
		if err == nil {
			_ = ch.Close()
		}
		var refused *ssh.OpenChannelError
		if !assert.ErrorAs(t, err, &refused, "type %q", typ) {
			continue
		}
		require.Equal(t, ssh.UnknownChannelType, refused.Reason, "type %q", typ)
	}

	select {
	case <-dialed:
		t.Fatal("the server connected to an address the device named")
	case <-time.After(200 * time.Millisecond):
	}
}
