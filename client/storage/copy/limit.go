package copy

import (
	"context"
	"fmt"
	"io"
	"time"

	"golang.org/x/time/rate"
)

// limiter is a copy's speed limit, shared by its transfers. nil: no limit.
type limiter struct{ l *rate.Limiter }

func newLimiter(kbps int) *limiter {
	if kbps <= 0 {
		return nil
	}
	bytesPerSec := float64(kbps) * 1000 / 8
	burst := max(int(bytesPerSec/4), 16<<10) // a quarter second, at least 16 KiB
	return &limiter{rate.NewLimiter(rate.Limit(bytesPerSec), burst)}
}

func (l *limiter) wait(ctx context.Context, n int) error {
	if l == nil {
		return nil
	}
	for n > 0 {
		k := min(n, l.l.Burst())
		if err := l.l.WaitN(ctx, k); err != nil {
			return err
		}
		n -= k
	}
	return nil
}

// meter counts bytes and applies the limit while reading.
type meter struct {
	ctx   context.Context
	lim   *limiter
	count func(int64)
	hook  func(off int64) // tests
}

type meteredReader struct {
	m meter
	r io.Reader
}

func (r meteredReader) Read(p []byte) (int, error) {
	if r.m.lim != nil && len(p) > r.m.lim.l.Burst() {
		p = p[:r.m.lim.l.Burst()]
	}
	n, err := r.r.Read(p)
	if n > 0 {
		r.m.count(int64(n))
		if werr := r.m.lim.wait(r.m.ctx, n); werr != nil && err == nil {
			err = werr
		}
	}
	return n, err
}

type meteredReaderAt struct {
	m meter
	r io.ReaderAt
}

func (r meteredReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if r.m.hook != nil {
		r.m.hook(off)
	}
	if err := r.m.lim.wait(r.m.ctx, len(p)); err != nil {
		return 0, err
	}
	n, err := r.r.ReadAt(p, off)
	r.m.count(int64(n))
	return n, err
}

// window is a daily time range in the device's local time in which files are started. Both zero: always.
type window struct {
	from, to int // minutes after midnight
	set      bool
}

func parseWindow(from, to string) (window, error) {
	if from == "" && to == "" {
		return window{}, nil
	}
	f, err := parseHHMM(from)
	if err != nil {
		return window{}, err
	}
	t, err := parseHHMM(to)
	if err != nil {
		return window{}, err
	}
	return window{from: f, to: t, set: f != t}, nil
}

func parseHHMM(s string) (int, error) {
	var h, m int
	if len(s) != 5 || s[2] != ':' {
		return 0, fmt.Errorf("%q is not HH:MM", s)
	}
	if _, err := fmt.Sscanf(s, "%02d:%02d", &h, &m); err != nil || h > 23 || m > 59 || h < 0 || m < 0 {
		return 0, fmt.Errorf("%q is not HH:MM", s)
	}
	return h*60 + m, nil
}

// open reports whether t is inside the window.
func (w window) open(t time.Time) bool {
	if !w.set {
		return true
	}
	cur := t.Hour()*60 + t.Minute()
	if w.from < w.to {
		return cur >= w.from && cur < w.to
	}
	return cur >= w.from || cur < w.to // past midnight
}

// next returns when the window opens next after t (t itself if it is open).
func (w window) next(t time.Time) time.Time {
	if w.open(t) {
		return t
	}
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	at := day.Add(time.Duration(w.from) * time.Minute)
	if !at.After(t) {
		at = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location()).Add(time.Duration(w.from) * time.Minute)
	}
	return at
}
