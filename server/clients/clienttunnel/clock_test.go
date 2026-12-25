package clienttunnel

import (
	"strings"
	"testing"
)

// The read clock is monotonic, as the device's (client/client.go readTimeConn): a step of the system clock doesn't
// close device connections, nor delay noticing a lost one. A time with a monotonic reading prints "m=".
func TestReadClockMonotonic(t *testing.T) {
	c := &ReadClock{}
	c.touch()
	if !strings.Contains(c.at().String(), "m=") {
		t.Errorf("ReadClock.at() has no monotonic reading: %s", c.at())
	}
}
