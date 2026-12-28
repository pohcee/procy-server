package cloudstorage

import (
	"cmp"
	"slices"
	"time"
)

// RetainSet is what Retain needs of a complete set. Only the server's CompletedAt orders sets: the device's clock
// (MadeAt) is never trusted for what is kept.
type RetainSet struct {
	ID          string
	Name        string
	MadeAt      time.Time // for display only
	CompletedAt time.Time
	Bytes       int64
	// Smaller and not Accepted: a smaller set nobody accepted.
	Smaller, Accepted bool
}

// Retention is what Retain decided: the sets kept (id → KeptWeekly or KeptLatest) and those to delete. Blocked: a
// smaller set waits to be accepted, so Delete is empty whatever else would go.
type Retention struct {
	Keep    map[string]string
	Delete  []string
	Blocked bool
}

// newestFirst orders sets by when the server found them complete, newest first; then by name, so that the order never
// depends on how they were read.
func newestFirst(a, b RetainSet) int {
	if c := b.CompletedAt.Compare(a.CompletedAt); c != 0 {
		return c
	}
	if c := cmp.Compare(b.Name, a.Name); c != 0 {
		return c
	}
	return cmp.Compare(b.ID, a.ID)
}

// Retain decides which of a backup's complete sets (of its current location and folder) are kept, by when the server
// found them complete: the newest set of each of the most recent keepWeekly ISO weeks (UTC) that have a set, the
// newest set's week included; and the newest keepLatest. A set may count for both (it is KeptWeekly then). The newest
// set, and the sets of pin (the one just recorded), are always kept. While a smaller set that wasn't accepted has no
// usual one after it, nothing is deleted.
func Retain(sets []RetainSet, keepWeekly, keepLatest int, pin ...string) Retention {
	r := Retention{Keep: map[string]string{}}
	if len(sets) == 0 {
		return r
	}
	sorted := slices.Clone(sets)
	slices.SortFunc(sorted, newestFirst)
	weeks := map[[2]int]bool{}
	for _, s := range sorted {
		y, w := s.CompletedAt.UTC().ISOWeek()
		k := [2]int{y, w}
		if weeks[k] {
			continue // an older set of a week counted already
		}
		if len(weeks) >= keepWeekly {
			break
		}
		weeks[k] = true
		r.Keep[s.ID] = KeptWeekly
	}
	for i, s := range sorted {
		if i >= keepLatest {
			break
		}
		if _, ok := r.Keep[s.ID]; !ok {
			r.Keep[s.ID] = KeptLatest
		}
	}
	for _, id := range append([]string{sorted[0].ID}, pin...) {
		if _, ok := r.Keep[id]; !ok && slices.ContainsFunc(sorted, func(s RetainSet) bool { return s.ID == id }) {
			r.Keep[id] = KeptLatest
		}
	}
	// a smaller set waits while no usual set came after it: the newest is one
	if r.Blocked = sorted[0].Smaller && !sorted[0].Accepted; r.Blocked {
		return r
	}
	for _, s := range sorted {
		if _, ok := r.Keep[s.ID]; !ok {
			r.Delete = append(r.Delete, s.ID)
		}
	}
	return r
}

// IsSmaller reports whether a new set of bytes is smaller than usual: less than half of the largest usual set (not
// smaller, or accepted) that was completed since the last accepted one (all when none was accepted). before are the
// backup's sets still kept, not sorted; the new set itself must not be in it. A slow shrinking set by set is caught
// so as a sudden drop is.
func IsSmaller(bytes int64, before []RetainSet) bool {
	var since time.Time
	for _, s := range before {
		if s.Accepted && s.CompletedAt.After(since) {
			since = s.CompletedAt
		}
	}
	var ref int64 = -1
	for _, s := range before {
		if (s.Smaller && !s.Accepted) || s.CompletedAt.Before(since) {
			continue
		}
		ref = max(ref, s.Bytes)
	}
	return ref >= 0 && bytes < ref-ref/2
}
