package cloudstorage_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/server/cloudstorage"
)

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		t, err = time.Parse("2006-01-02", s)
	}
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

// sets makes one set per date, named by it, of 100 bytes, completed an hour later.
func sets(dates ...string) []cloudstorage.RetainSet {
	out := make([]cloudstorage.RetainSet, 0, len(dates))
	for _, d := range dates {
		t := day(d)
		out = append(out, cloudstorage.RetainSet{ID: d, Name: d, MadeAt: t, CompletedAt: t.Add(time.Hour), Bytes: 100})
	}
	return out
}

// every returns the dates from first, step days apart, n of them.
func every(first string, step, n int) []string {
	t := day(first)
	out := make([]string, 0, n)
	for i := range n {
		out = append(out, t.AddDate(0, 0, i*step).Format("2006-01-02"))
	}
	return out
}

// monWedFri returns n dates of Monday, Wednesday and Friday from Monday first.
func monWedFri(first string, n int) []string {
	t := day(first)
	var out []string
	for len(out) < n {
		if wd := t.Weekday(); wd == time.Monday || wd == time.Wednesday || wd == time.Friday {
			out = append(out, t.Format("2006-01-02"))
		}
		t = t.AddDate(0, 0, 1)
	}
	return out
}

func kept(r cloudstorage.Retention) []string {
	out := make([]string, 0, len(r.Keep))
	for id := range r.Keep {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func TestRetain(t *testing.T) {
	type tc struct {
		name           string
		sets           []cloudstorage.RetainSet
		weekly, latest int
		keep           []string
		keptAs         map[string]string
		blocked        bool
	}
	nightly := every("2026-11-02", 1, 42) // Mon 2 Nov to Sun 13 Dec: six whole weeks
	mwf := monWedFri("2026-11-30", 7)     // Mon 30 Nov ... Mon 14 Dec
	smallNewest := sets("2026-12-01", "2026-12-08", "2026-12-15")
	smallNewest[2].Bytes, smallNewest[2].Smaller = 10, true
	accepted := sets("2026-12-01", "2026-12-08", "2026-12-15")
	accepted[2].Bytes, accepted[2].Smaller, accepted[2].Accepted = 10, true, true
	smallOlder := sets("2026-12-01", "2026-12-08", "2026-12-15")
	smallOlder[1].Bytes, smallOlder[1].Smaller = 10, true
	sameTime := sets("2026-12-14 02:00", "2026-12-07 02:00")
	twin := sameTime[0]
	twin.ID, twin.Name, twin.CompletedAt = "twin", "twin", twin.CompletedAt.Add(time.Minute)
	sameTime = append(sameTime, twin)

	for _, c := range []tc{
		{name: "no sets", weekly: 4},
		{name: "one set", sets: sets("2026-12-01"), weekly: 4, keep: []string{"2026-12-01"}},
		{name: "weekly runs: the four newest", sets: sets(every("2026-11-02", 7, 6)...), weekly: 4,
			keep: []string{"2026-11-16", "2026-11-23", "2026-11-30", "2026-12-07"}},
		{name: "nightly runs: the newest of each of four weeks, the newest's week included", sets: sets(nightly...), weekly: 4,
			keep:   []string{"2026-11-22", "2026-11-29", "2026-12-06", "2026-12-13"},
			keptAs: map[string]string{"2026-12-13": cloudstorage.KeptWeekly}},
		{name: "copied more often: the week's older set goes once a newer is complete", sets: sets("2026-12-07", "2026-12-09"),
			weekly: 4, keep: []string{"2026-12-09"}},
		{name: "gaps: weeks without a set don't count", sets: sets("2026-10-05", "2026-10-12", "2026-11-09", "2026-12-07"),
			weekly: 3, keep: []string{"2026-10-12", "2026-11-09", "2026-12-07"}},
		{name: "ISO year end: 28 Dec 2026 and 2 Jan 2027 are one week (2026-W53)",
			sets: sets("2026-12-21", "2026-12-28", "2027-01-02", "2027-01-04"), weekly: 2,
			keep: []string{"2027-01-02", "2027-01-04"}},
		{name: "ISO year end: 2026-W52 before 2026-W53 before 2027-W01",
			sets: sets("2026-12-14", "2026-12-21", "2026-12-31", "2027-01-05"), weekly: 3,
			keep: []string{"2026-12-21", "2026-12-31", "2027-01-05"}},
		{name: "keep_latest only: Monday, Wednesday, Friday, six kept, the seventh set deletes the oldest", sets: sets(mwf...),
			latest: 6, keep: mwf[1:], keptAs: map[string]string{mwf[6]: cloudstorage.KeptLatest}},
		{name: "keep_latest only: six sets delete nothing", sets: sets(mwf[:6]...), latest: 6, keep: mwf[:6]},
		{name: "a set counts for both", sets: sets("2026-12-01", "2026-12-08"), weekly: 1, latest: 1,
			keep: []string{"2026-12-08"}, keptAs: map[string]string{"2026-12-08": cloudstorage.KeptWeekly}},
		{name: "both: the weeks and the latest add up", sets: sets("2026-11-23", "2026-11-30", "2026-12-07", "2026-12-08", "2026-12-09"),
			weekly: 2, latest: 2, keep: []string{"2026-11-30", "2026-12-08", "2026-12-09"},
			keptAs: map[string]string{"2026-11-30": cloudstorage.KeptWeekly, "2026-12-08": cloudstorage.KeptLatest, "2026-12-09": cloudstorage.KeptWeekly}},
		{name: "keep_weekly 0, keep_latest 1: the newest", sets: sets("2026-12-01", "2026-12-08"), latest: 1, keep: []string{"2026-12-08"}},
		{name: "the newest is always kept", sets: sets("2026-12-01", "2026-12-08"), keep: []string{"2026-12-08"}},
		{name: "same-time sets: the one completed later is the newer", sets: sameTime, weekly: 2,
			keep: []string{"2026-12-07 02:00", "twin"}},
		{name: "a smaller newest set deletes nothing", sets: smallNewest, weekly: 1, keep: []string{"2026-12-15"}, blocked: true},
		{name: "an accepted smaller set", sets: accepted, weekly: 1, keep: []string{"2026-12-15"}},
		{name: "a usual set after a smaller one", sets: smallOlder, weekly: 1, keep: []string{"2026-12-15"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := cloudstorage.Retain(c.sets, c.weekly, c.latest)
			want := c.keep
			if want == nil {
				want = []string{}
			}
			assert.Equal(t, want, kept(r))
			assert.Equal(t, c.blocked, r.Blocked)
			for id, as := range c.keptAs {
				assert.Equal(t, as, r.Keep[id], id)
			}
			// what isn't kept is deleted, unless blocked; nothing kept is deleted
			var del []string
			for _, s := range c.sets {
				if _, ok := r.Keep[s.ID]; !ok && !c.blocked {
					del = append(del, s.ID)
				}
			}
			slices.Sort(del)
			got := slices.Clone(r.Delete)
			slices.Sort(got)
			assert.Equal(t, del, got)
		})
	}
}

// The result doesn't depend on the order the sets are read in.
func TestRetainOrder(t *testing.T) {
	all := sets(every("2026-10-01", 2, 40)...)
	want := cloudstorage.Retain(all, 4, 3)
	for i := range 20 {
		s := slices.Clone(all)
		for j := range s {
			k := (j*7 + i*13) % len(s)
			s[j], s[k] = s[k], s[j]
		}
		r := cloudstorage.Retain(s, 4, 3)
		assert.Equal(t, want.Keep, r.Keep, fmt.Sprint(i))
		assert.ElementsMatch(t, want.Delete, r.Delete)
	}
}

func TestIsSmaller(t *testing.T) {
	before := sets("2026-12-01", "2026-12-08")
	before[0].Bytes, before[1].Bytes = 1000, 101
	assert.True(t, cloudstorage.IsSmaller(450, before), "the largest kept set is the measure")
	assert.False(t, cloudstorage.IsSmaller(500, before), "half rounded up is usual")
	assert.False(t, cloudstorage.IsSmaller(0, nil), "nothing before it")
	// a smaller set nobody accepted isn't the measure
	before[0].Smaller = true
	assert.False(t, cloudstorage.IsSmaller(51, before))
	assert.True(t, cloudstorage.IsSmaller(50, before))
	// one accepted: only it and the sets after it count
	before[0].Smaller = false
	before[1].Smaller, before[1].Accepted = true, true
	assert.False(t, cloudstorage.IsSmaller(51, before))
}

// Sets that shrink a little each time are caught once they are less than half of the largest since the last accepted.
func TestIsSmallerSlowShrink(t *testing.T) {
	var kept []cloudstorage.RetainSet
	size, caught := int64(1000), -1
	for i, d := range every("2026-11-02", 1, 10) {
		if cloudstorage.IsSmaller(size, kept) {
			caught = i
			break
		}
		s := sets(d)[0]
		s.Bytes = size
		kept = append(kept, s)
		size = size * 8 / 10
	}
	assert.Equal(t, 4, caught, "1000, 800, 640, 512, then 409")
}

// The device's times don't decide anything: a set said to be made in 2099 is ordered by when the server found it
// complete, and four runs dated in later weeks don't push the real weeks out.
func TestRetainIgnoresDeviceTimes(t *testing.T) {
	all := sets(monWedFri("2026-11-30", 6)...)
	all[0].MadeAt = day("2099-01-01")
	for i := 1; i < 5; i++ {
		all[i].MadeAt = day("2027-06-01").AddDate(0, 0, 7*i)
	}
	r := cloudstorage.Retain(all, 0, 3)
	assert.Equal(t, []string{all[3].ID, all[4].ID, all[5].ID}, kept(r))
	r = cloudstorage.Retain(all, 2, 0)
	assert.Equal(t, []string{all[2].ID, all[5].ID}, kept(r), "the newest of each of the last two weeks, by completion")
	// the set just recorded stays, whatever its time
	r = cloudstorage.Retain(all, 0, 1, all[0].ID)
	assert.Equal(t, []string{all[0].ID, all[5].ID}, kept(r))
}

func TestSetMatches(t *testing.T) {
	for _, c := range []struct {
		pattern, set string
		ok           bool
	}{
		{"*", "2026-12-28", true},
		{"*", "", false},
		{"*", "a/b", false},
		{"*", "..", false},
		{"*", ".", false},
		{"*/nightly_*", "2026/nightly_1", true},
		{"*/nightly_*", "2026/weekly_1", false},
		{"*/nightly_*", "2026//nightly_1", false},
		{"*/*", "../x", false},
		{"nightly_*", "nightly_\x00", false},
		{"nightly_*", "nightly_\xff", false},
		{"*", strings.Repeat("a", 1025), false},
		{"*", "A/full", false},
	} {
		assert.Equal(t, c.ok, cloudstorage.SetMatches(c.pattern, c.set), "%q %q", c.pattern, c.set)
	}
}
