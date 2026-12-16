package sessionfiles

import "time"

const (
	// chunkBytes is what one SFTP request moves: the most that every server takes.
	chunkBytes = 32 << 10
	// maxWindow bounds the memory of a transfer (2 MB), and its speed: 20 MB/s on a path of 100 ms.
	maxWindow = 64
	// maxQueueing is how long a transfer may make others on the same connection wait, so that typing stays quick.
	maxQueueing = 100 * time.Millisecond
	// probeEvery is how often the delay of the idle path is measured again.
	probeEvery = 10 * time.Second
)

// window decides how many chunks of a transfer are under way at once. All of a session's data shares one connection
// to the device, and what is under way there waits in front of what is typed. So it grows only until chunks begin to
// take longer than the path needs. Not safe for concurrent use.
type window struct {
	size    float64
	ramp    bool // doubles with each round, until the first delay
	base    time.Duration
	lastCut time.Time
	probed  time.Time
	probing bool // lets one chunk travel alone
	saved   float64
}

func newWindow() *window { return &window{size: 4, ramp: true} }

// limit is how many chunks may be under way.
func (w *window) limit(now time.Time) int {
	if w.probed.IsZero() {
		w.probed = now
	}
	if !w.probing && now.Sub(w.probed) >= probeEvery {
		w.probing, w.saved, w.size = true, w.size, 1
	}
	return int(w.size)
}

// sent is what the window must know of a chunk when it is done.
type sent struct {
	at    time.Time
	full  bool // the window was full with it
	alone bool // it is a probe
}

func (w *window) send(now time.Time, underWay int) sent {
	return sent{at: now, full: underWay+1 >= int(w.size), alone: w.probing && underWay == 0}
}

func (w *window) done(s sent, now time.Time) {
	took := now.Sub(s.at)
	switch {
	case w.probing:
		if s.alone {
			w.probing, w.size, w.base, w.probed = false, w.saved, took, now
		}
		return
	case w.base == 0 || took < w.base:
		w.base = took
	}
	switch {
	case took-w.base > maxQueueing:
		if now.Sub(w.lastCut) > took { // once for each round
			w.size = max(1, w.size*0.7)
			w.lastCut = now
		}
		w.ramp = false
	case !s.full: // the other end is slower, so this says nothing about a larger window
	case w.ramp:
		w.size = min(maxWindow, w.size+1)
	default:
		w.size = min(maxWindow, w.size+1/w.size)
	}
}
