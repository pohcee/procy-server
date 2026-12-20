package clienttunnel

import (
	"context"
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

// TestACLUDPFlowDropped: after a change of the list, a flow from a removed address is ended and gets nothing more
// back from the device; a flow still allowed keeps getting its answers.
func TestACLUDPFlowDropped(t *testing.T) {
	udpReadTimeout = time.Millisecond
	_, _, act := newActivity()
	acl, err := ParseTunnelACL("127.0.0.2,127.0.0.3")
	require.NoError(t, err)
	tun := newTunnelUDP(logger.NewLogger("udp-acl-test", logger.LogOutput{File: os.Stdout}, logger.LogLevelError), nil, models.Remote{LocalHost: "127.0.0.1"}, acl)
	tun.activity = act
	server, device := test.NewMockChannel()
	channel := comm.NewUDPChannel(device)
	require.NoError(t, tun.start(context.Background(), server))
	t.Cleanup(func() { _ = tun.Terminate(true) })

	dial := func(src string) *net.UDPConn {
		c, err := net.DialUDP("udp", &net.UDPAddr{IP: net.ParseIP(src)}, tun.conn.LocalAddr().(*net.UDPAddr))
		require.NoError(t, err)
		t.Cleanup(func() { c.Close() })
		_, err = c.Write([]byte("hello"))
		require.NoError(t, err)
		_, _, err = channel.Decode() // the device got it
		require.NoError(t, err)
		return c
	}
	two, three := dial("127.0.0.2"), dial("127.0.0.3")
	require.Equal(t, 2, tun.openConnections())

	narrower, err := ParseTunnelACL("127.0.0.3")
	require.NoError(t, err)
	tun.SetACL(narrower)
	assert.Equal(t, 1, tun.openConnections(), "the flow of the removed address is dropped")

	// the device answers both
	require.NoError(t, channel.Encode(two.LocalAddr().(*net.UDPAddr), []byte("to-two")))
	require.NoError(t, channel.Encode(three.LocalAddr().(*net.UDPAddr), []byte("to-three")))
	buf := make([]byte, 64)
	require.NoError(t, three.SetReadDeadline(time.Now().Add(2*time.Second)))
	n, err := three.Read(buf)
	require.NoError(t, err)
	assert.Equal(t, "to-three", string(buf[:n]))
	require.NoError(t, two.SetReadDeadline(time.Now().Add(200*time.Millisecond)))
	_, err = two.Read(buf)
	assert.Error(t, err, "the removed address gets nothing more")
}
