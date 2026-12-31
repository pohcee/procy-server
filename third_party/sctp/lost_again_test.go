package sctp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// A retransmission that is lost too is sent again as soon as something sent after it arrived, not at the T3-rtx timeout.
func TestRetransmissionLostAgain(t *testing.T) {
	for name, viaTimer := range map[string]bool{"on a SACK": false, "on the RACK timer": true} {
		t.Run(name, func(t *testing.T) {
			a := newRackTestAssoc(t)
			defer a.closeAllTimers()
			now := time.Now()
			again, onItsWay, later := mkChunk(100, now.Add(-50*time.Millisecond)), mkChunk(101, now), mkChunk(102, now.Add(-time.Millisecond))
			again.nSent, onItsWay.nSent, later.nSent = 2, 2, 1

			a.lock.Lock()
			a.rackMinRTT, a.rackReoWnd = 40*time.Millisecond, 10*time.Millisecond
			for _, c := range []*chunkPayloadData{again, onItsWay, later} {
				a.inflightQueue.pushNoCheck(c)
			}
			for _, c := range []*chunkPayloadData{again, later, onItsWay} { // by the time they were sent
				a.rackInsert(c)
			}
			if viaTimer {
				a.rackDeliveredTime = later.since
				a.onRackTimeoutLocked()
			} else {
				a.onRackAfterSACK(true, later.since, later.tsn, &chunkSelectiveAck{})
			}
			a.lock.Unlock()

			assert.True(t, again.retransmit, "sent long before what arrived: lost")
			assert.False(t, onItsWay.retransmit, "sent after what arrived: it may still come")
		})
	}
}
