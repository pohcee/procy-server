package cloudstorage

import (
	"cmp"
	"slices"
	"time"
)

// RetainSet is what Retain needs of a complete set.
type RetainSet struct {
	ID          string
	Name        string
	MadeAt      time.Time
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

// newestFirst orders sets by when they were made, newest first; sets made at the same time by when they were
// completed, then by name, so that the order never depends on how they were read.
func newestFirst(a, b RetainSet) int {
	if c := b.MadeAt.Compare(a.MadeAt); c != 0 {
		return c
	}
	if c := b.CompletedAt.Compare(a.CompletedAt); c != 0 {
		return c
	}
	if c := cmp.Compare(b.Name, a.Name); c != 0 {
		return c
	}
	return cmp.Compare(b.ID, a.ID)
}

// Retain decides which of a backup's complete sets (of its current location and folder) are kept: the newest set of
// each of the most recent keepWeekly ISO weeks (UTC) that have a set, the newest set's week included; and the newest
// keepLatest. A set may count for both (it is KeptWeekly then). The newest set is always kept. While a smaller set
// that wasn't accepted has no usual one after it, nothing is deleted.
func Retain(sets []RetainSet, keepWeekly, keepLatest int) Retention {
	r := Retention{Keep: map[string]string{}}
	if len(sets) == 0 {
		return r
	}
	sorted := slices.Clone(sets)
	slices.SortFunc(sorted, newestFirst)
	weeks := map[[2]int]bool{}
	for _, s := range sorted {
		y, w := s.MadeAt.UTC().ISOWeek()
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
	if _, ok := r.Keep[sorted[0].ID]; !ok {
		r.Keep[sorted[0].ID] = KeptLatest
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

// IsSmaller reports whether a new set of bytes is smaller than usual: less than half of the newest usual set made
// before it (not smaller, or accepted). before need not be sorted; the new set itself must not be in it.
func IsSmaller(bytes int64, madeAt time.Time, before []RetainSet) bool {
	var ref *RetainSet
	for i := range before {
		s := &before[i]
		if !s.MadeAt.Before(madeAt) || (s.Smaller && !s.Accepted) {
			continue
		}
		if ref == nil || newestFirst(*s, *ref) < 0 {
			ref = s
		}
	}
	return ref != nil && bytes < ref.Bytes-ref.Bytes/2
}
