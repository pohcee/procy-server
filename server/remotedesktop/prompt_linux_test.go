package remotedesktop

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPromptReader(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	relay, err := net.Dial("tcp", ln.Addr().String())
	require.NoError(t, err)
	defer relay.Close()
	require.NoError(t, relay.(*net.TCPConn).SetNoDelay(false))
	here, err := ln.Accept()
	require.NoError(t, err)
	defer here.Close()

	const rounds = 20
	var waited time.Duration
	in := promptReader{here}
	one := make([]byte, 1)
	for range rounds {
		// After an answer, the system hopes for another one to put the acknowledgement into.
		_, err = here.Write(one)
		require.NoError(t, err)
		_, err = io.ReadFull(relay, one)
		require.NoError(t, err)
		start := time.Now()
		for range 2 {
			_, err = relay.Write(one)
			require.NoError(t, err)
		}
		for range 2 {
			_, err = io.ReadFull(in, one)
			require.NoError(t, err)
		}
		waited += time.Since(start)
	}
	assert.Less(t, waited, rounds*20*time.Millisecond)
}
