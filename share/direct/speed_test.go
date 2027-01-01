package direct

import (
	"io"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// TestSpeed measures one connection between two Procy programs on this computer: DIRECT_SPEED is how many MB to send.
func TestSpeed(t *testing.T) {
	mb, _ := strconv.Atoi(os.Getenv("DIRECT_SPEED"))
	if mb == 0 {
		t.Skip("DIRECT_SPEED isn't set")
	}
	a, b := newPeers(t), newPeers(t)
	x, y := pair(t, a, b, peerUp(t, a, b), "speed")
	go func() {
		buf := make([]byte, 1<<20)
		for range mb {
			_, _ = x.Write(buf)
		}
		_ = x.CloseWrite()
	}()
	if os.Getenv("DIRECT_STATS") != "" {
		a.mu.Lock()
		for _, l := range a.links {
			go func() {
				for range 8 {
					time.Sleep(500 * time.Millisecond)
					for _, s := range l.pc.GetStats() {
						if v, ok := s.(webrtc.SCTPTransportStats); ok {
							t.Logf("cwnd %d rwnd %d srtt %.4f unacked %d", v.CongestionWindow, v.ReceiverWindow, v.SmoothedRoundTripTime, v.UNACKData)
						}
					}
				}
			}()
		}
		a.mu.Unlock()
	}
	start := time.Now()
	n, err := io.Copy(io.Discard, y)
	if err != nil || n != int64(mb)<<20 {
		t.Fatalf("%d bytes: %v", n, err)
	}
	t.Logf("%.1f MB/s", float64(n)/1e6/time.Since(start).Seconds())
}
