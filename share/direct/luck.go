package direct

import (
	"sync/atomic"
	"time"
)

// luck is when a connection that somebody tried was made the last time, and when not, whoever the other end was.
type luck struct{ made, failed atomic.Int64 } // Unix seconds; 0: never

func (l *luck) note(made bool) {
	if made {
		l.made.Store(time.Now().Unix())
	} else {
		l.failed.Store(time.Now().Unix())
	}
}

// Luck is when a direct connection was made last, and when one couldn't be; nil: not since NewNet.
func (n *Net) Luck() (made, failed *time.Time) {
	at := func(v int64) *time.Time {
		if v == 0 {
			return nil
		}
		t := time.Unix(v, 0).UTC()
		return &t
	}
	return at(n.luck.made.Load()), at(n.luck.failed.Load())
}
