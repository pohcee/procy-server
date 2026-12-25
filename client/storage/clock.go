package storage

import "time"

// Clock is the time for schedules, so that tests can move it.
type Clock interface {
	Now() time.Time
	// After is time.After: a channel that gets the time once d has passed.
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }
