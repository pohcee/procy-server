package clienttunnel

import (
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// answeringConn answers every ping at once and ends only when closed.
type answeringConn struct{ blockedConn }

func (c *answeringConn) SendRequest(string, bool, []byte) (bool, []byte, error) {
	return true, nil, nil
}

// Streams start and end on one connection while its watch starts and stops, from many goroutines;
// at the end no watch is left, and one watch at most ran at a time (closing a connection that answers is wrong).
func TestAliveWatchStress(t *testing.T) {
	shortAlive(t, 2*time.Millisecond, 500*time.Millisecond)
	conns := make([]*answeringConn, 4)
	for i := range conns {
		conns[i] = &answeringConn{blockedConn{closed: make(chan struct{})}}
	}
	var wg sync.WaitGroup
	for g := 0; g < 32; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 2000; i++ {
				c := conns[rand.IntN(len(conns))]
				rel := keepAlive(c)
				if rand.IntN(3) == 0 {
					time.Sleep(time.Duration(rand.IntN(200)) * time.Microsecond)
				}
				rel()
				rel() // twice: once only
			}
		}()
	}
	wg.Wait()
	require.Eventually(t, func() bool { return watched() == 0 }, 2*time.Second, 5*time.Millisecond)
	for i, c := range conns {
		select {
		case <-c.closed:
			t.Errorf("connection %d that answers every ping was closed as lost", i)
		default:
		}
		_ = c.Close()
	}
}
