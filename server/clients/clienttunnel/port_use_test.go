package clienttunnel

import (
	"context"
	"io"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

type useCounter struct {
	mu sync.Mutex
	n  map[string]int
}

func (u *useCounter) used(protocol string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.n == nil {
		u.n = map[string]int{}
	}
	u.n[protocol]++
}

func (u *useCounter) get(protocol string) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.n[protocol]
}

func TestTCPCountsAllowedConnectionsOnly(t *testing.T) {
	for name, aclStr := range map[string]string{"open": "", "denied": "198.51.100.0/24"} {
		t.Run(name, func(t *testing.T) {
			var acl *TunnelACL
			if aclStr != "" {
				var err error
				acl, err = ParseTunnelACL(aclStr)
				require.NoError(t, err)
			}
			port := freePort(t)
			l := logger.NewLogger("tcp-port-use-test", logger.LogOutput{File: os.Stdout}, logger.LogLevelError)
			tun, err := NewRecordedTunnel(l, echoSSH{}, "3", models.Remote{LocalHost: "127.0.0.1", LocalPort: port, RemoteHost: "127.0.0.1", RemotePort: "22", Protocol: models.ProtocolTCP}, acl, nil, nil, nil)
			require.NoError(t, err)
			u := &useCounter{}
			tun.SetPortUse(u.used)
			require.NoError(t, tun.Start(context.Background()))
			t.Cleanup(func() { _ = tun.Terminate(true) })

			for i := 0; i < 2; i++ {
				conn, err := net.Dial("tcp", "127.0.0.1:"+port)
				require.NoError(t, err)
				if aclStr == "" {
					_, err = conn.Write([]byte("x"))
					require.NoError(t, err)
					_, err = io.ReadFull(conn, make([]byte, 1))
					require.NoError(t, err, "the tunnel works as before")
				} else {
					_, _ = conn.Read(make([]byte, 1))
				}
				conn.Close()
			}
			if aclStr == "" {
				require.Eventually(t, func() bool { return u.get("tcp") == 2 }, 2*time.Second, 10*time.Millisecond)
			} else {
				time.Sleep(50 * time.Millisecond)
				assert.Equal(t, 0, u.get("tcp"), "a denied connection isn't a use")
			}
		})
	}
}

func TestUDPCountsFlowsWithoutTunnelActivity(t *testing.T) {
	l := logger.NewLogger("udp-port-use-test", logger.LogOutput{File: os.Stdout}, logger.LogLevelError)
	tun := newTunnelUDP(l, nil, models.Remote{}, nil)
	u := &useCounter{}
	tun.setPortUse(u.used)
	tun.flowIdle = 50 * time.Millisecond
	tun.flowSweep = 5 * time.Millisecond
	tun.readTimeout = time.Millisecond
	serverChannel, clientChannel := test.NewMockChannel()
	channel := comm.NewUDPChannel(clientChannel)
	require.NoError(t, tun.start(context.Background(), serverChannel))
	t.Cleanup(func() { _ = tun.Terminate(true) })

	conn, err := net.DialUDP("udp", nil, tun.conn.LocalAddr().(*net.UDPAddr))
	require.NoError(t, err)
	defer conn.Close()
	for _, msg := range []string{"a", "b", "c"} {
		_, err = conn.Write([]byte(msg))
		require.NoError(t, err)
		_, _, err = channel.Decode()
		require.NoError(t, err)
	}
	assert.Equal(t, 1, u.get("udp"), "one flow, one use")
	// after the flow ended, a new datagram is a new use
	require.Eventually(t, func() bool {
		tun.flowsMu.Lock()
		defer tun.flowsMu.Unlock()
		return len(tun.flows) == 0
	}, 2*time.Second, 5*time.Millisecond)
	_, err = conn.Write([]byte("d"))
	require.NoError(t, err)
	_, _, err = channel.Decode()
	require.NoError(t, err)
	assert.Equal(t, 2, u.get("udp"))
}
