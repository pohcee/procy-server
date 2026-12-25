package copy

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/storage"
)

// TestTwoWayRows runs each row of the design's two-way table end to end.
func TestTwoWayRows(t *testing.T) {
	type step func(v *env)
	devChange := func(v *env) { v.write("f", "device") }
	devDelete := func(v *env) { v.remove("f") }
	bktChange := func(v *env) { v.put("f", "bucket") }
	bktDelete := func(v *env) { v.del("f") }
	both := func(a, b step) step { return func(v *env) { a(v); b(v) } }
	for _, c := range []struct {
		name       string
		change     step
		local, bkt map[string]string
	}{
		{"device changed", devChange, map[string]string{"f": "device"}, map[string]string{"f": "device"}},
		{"bucket changed", bktChange, map[string]string{"f": "bucket"}, map[string]string{"f": "bucket"}},
		{"both changed alike", both(devChange, func(v *env) { v.put("f", "device") }), map[string]string{"f": "device"}, map[string]string{"f": "device"}},
		{"device deleted", devDelete, map[string]string{}, map[string]string{}},
		{"bucket deleted", bktDelete, map[string]string{}, map[string]string{}},
		{"device deleted, bucket changed", both(devDelete, bktChange), map[string]string{"f": "bucket"}, map[string]string{"f": "bucket"}},
		{"device changed, bucket deleted", both(devChange, bktDelete), map[string]string{"f": "device"}, map[string]string{"f": "device"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := newEnv(t, storage.Copy{Direction: storage.BothWays})
			v.write("f", "base")
			v.write("other", "o") // so that the device isn't empty after a deletion
			v.mustRun()
			c.change(v)
			v.mustRun()
			l, r := files(v.local()), v.remote()
			delete(l, "other")
			delete(r, "other")
			assert.Equal(t, c.local, l)
			assert.Equal(t, c.bkt, r)
		})
	}
}

func TestTwoWayPolicies(t *testing.T) {
	for policy, want := range map[string]string{
		storage.ConflictNewer: "bucket", storage.ConflictDeviceWins: "device", storage.ConflictBucketWins: "bucket",
	} {
		v := newEnv(t, storage.Copy{Direction: storage.BothWays, Conflicts: policy})
		v.write("f", "base")
		v.mustRun()
		v.write("f", "device")
		v.put("f", "bucket") // later
		v.mustRun()
		assert.Equal(t, map[string]string{"f": want}, files(v.local()), policy)
		assert.Equal(t, map[string]string{"f": want}, v.remote(), policy)
	}
}

func TestTwoWayFolders(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.BothWays})
	v.write("keep/a", "1")
	v.write("gone/b", "2")
	v.put("empty-in-bucket/", "")
	v.mustRun()
	assert.Contains(t, v.local(), "empty-in-bucket/")
	v.remove("gone")
	v.del("empty-in-bucket/")
	v.mustRun()
	assert.NotContains(t, v.local(), "empty-in-bucket/")
	assert.NotContains(t, v.local(), "gone/")
	assert.Equal(t, []string{"keep/a"}, keys(v.remote()))
}

// TestTwoWayRandom makes random changes on both sides between runs and checks the result against a model of the rules.
func TestTwoWayRandom(t *testing.T) {
	seeds := 12
	if testing.Short() {
		seeds = 3
	}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { randomTwoWay(t, uint64(seed)) }) //nolint:gosec // small
	}
}

func randomTwoWay(t *testing.T, seed uint64) {
	rnd := rand.New(rand.NewPCG(seed, 99))
	v := newEnv(t, storage.Copy{Direction: storage.BothWays, MaxDeletePct: 100})
	v.e.small = 1 << 10
	paths := []string{"a", "b", "c.txt", "d/e", "d/f", "g/h/i", "g/j", "k"}
	content := func() string {
		if rnd.IntN(3) == 0 {
			return fmt.Sprintf("same-%04d", rnd.IntN(10000)) // same size, other content
		}
		return strings.Repeat(string(rune('a'+rnd.IntN(26))), rnd.IntN(3000)) //nolint:gosec // small
	}
	synced := map[string]string{}
	for round := range 15 {
		for range 1 + rnd.IntN(5) {
			p := paths[rnd.IntN(len(paths))]
			switch rnd.IntN(4) {
			case 0:
				v.write(p, content())
			case 1:
				v.remove(p)
			case 2:
				v.put(p, content())
			case 3:
				v.fake.DeleteObject(testPrefix + p)
			}
		}
		local, remote := files(v.local()), v.remote()
		want, conflicts := expect(synced, local, remote, paths)
		v.advance(time.Minute)
		require.NoError(t, v.run(), "round %d", round)
		gotL, gotR := files(v.local()), files(v.remote())
		require.Equal(t, gotL, gotR, "round %d: both sides the same", round)
		var gotConflicts []string
		for p, c := range gotL {
			if strings.Contains(p, "(conflict, bucket") {
				gotConflicts = append(gotConflicts, c)
				delete(gotL, p)
				v.remove(p) // keep the model simple
				v.fake.DeleteObject(testPrefix + p)
			}
		}
		require.Equal(t, want, gotL, "round %d", round)
		assert.ElementsMatch(t, conflicts, gotConflicts, "round %d", round)
		v.advance(time.Minute)
		require.NoError(t, v.run())
		synced = want
	}
}

// expect applies the two-way rules: what each path should hold, and the bucket versions saved as conflict copies.
func expect(base, local, remote map[string]string, paths []string) (map[string]string, []string) {
	out := map[string]string{}
	var conflicts []string
	for _, p := range paths {
		b, inB := base[p]
		l, inL := local[p]
		r, inR := remote[p]
		lc := inL != inB || l != b
		rc := inR != inB || r != b
		var v string
		var has bool
		switch {
		case !lc && !rc:
			v, has = b, inB
		case lc && !rc:
			v, has = l, inL
		case !lc && rc:
			v, has = r, inR
		case inL == inR && l == r:
			v, has = l, inL
		case !inL:
			v, has = r, true
		case !inR:
			v, has = l, true
		default:
			v, has = l, true
			conflicts = append(conflicts, r)
		}
		if has {
			out[p] = v
		}
	}
	return out, conflicts
}
