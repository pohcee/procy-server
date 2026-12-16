package sessionfiles

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// simulate moves chunks over a path with a delay and a speed for some time. It returns how long something typed would
// wait behind them, at worst after the first seconds, and the share of the speed that was used.
func simulate(rtt time.Duration, bytesPerSecond int, d time.Duration) (worst time.Duration, used float64) {
	w := newWindow()
	start := time.Unix(1000, 0)
	now, free := start, start // free: when the path has nothing to send any more
	perChunk := time.Duration(float64(chunkBytes) / float64(bytesPerSecond) * float64(time.Second))
	type chunk struct {
		s  sent
		at time.Time
	}
	var underWay []chunk
	moved := 0
	for now.Sub(start) < d {
		for len(underWay) < w.limit(now) {
			free = now.Add(max(0, free.Sub(now))).Add(perChunk)
			underWay = append(underWay, chunk{w.send(now, len(underWay)), free.Add(rtt)})
			if queued := free.Sub(now); now.Sub(start) > 3*time.Second && queued > worst {
				worst = queued
			}
		}
		now = underWay[0].at
		w.done(underWay[0].s, now)
		underWay = underWay[1:]
		moved++
	}
	return worst, float64(moved) * chunkBytes / d.Seconds() / float64(bytesPerSecond)
}

func TestWindow(t *testing.T) {
	for name, c := range map[string]struct {
		rtt   time.Duration
		speed int
		worst time.Duration
		used  float64
	}{
		"dsl":      {30 * time.Millisecond, 1 << 20, 250 * time.Millisecond, 0.9},
		"slow":     {50 * time.Millisecond, 128 << 10, 600 * time.Millisecond, 0.7},
		"far":      {200 * time.Millisecond, 5 << 20, 350 * time.Millisecond, 0.8},
		"fast lan": {time.Millisecond, 100 << 20, 50 * time.Millisecond, 0.9},
	} {
		t.Run(name, func(t *testing.T) {
			worst, used := simulate(c.rtt, c.speed, time.Minute)
			t.Logf("worst wait %s, %.0f %% of the speed", worst, used*100)
			assert.Less(t, worst, c.worst)
			assert.Greater(t, used, c.used)
		})
	}
}

// A path that becomes longer isn't taken for a full one forever.
func TestWindowMeasuresAgain(t *testing.T) {
	w := newWindow()
	now := time.Unix(1000, 0)
	rtt := 10 * time.Millisecond
	for i := range 4000 {
		if i == 1000 {
			rtt = 300 * time.Millisecond
		}
		n := w.limit(now)
		s := w.send(now, n-1)
		s.alone = w.probing
		now = now.Add(rtt)
		w.done(s, now)
	}
	assert.Greater(t, w.size, 30.0)
}
