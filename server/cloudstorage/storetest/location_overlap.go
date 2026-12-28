package storetest

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/repotest"
)

// LocationOverlaps checks that an add-only location never shares its folder with another location of the
// organization in the same bucket (equal, inside or around), on insert and on update.
func LocationOverlaps(t *testing.T, newRepos func(t *testing.T) Repos) {
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)
	at := func(name, bucket, prefix string, addOnly bool) *cloudstorage.Location {
		l := NewLocation(name, bucket)
		l.Prefix, l.AddOnly = prefix, addOnly
		return l
	}
	overlap := func(t *testing.T, err error, other *cloudstorage.Location) {
		t.Helper()
		require.ErrorIs(t, err, cloudstorage.ErrLocationOverlap)
		var oe *cloudstorage.LocationOverlapError
		require.ErrorAs(t, err, &oe)
		assert.Equal(t, other.ID, oe.ID)
		assert.Equal(t, other.Name, oe.Name)
		assert.Contains(t, err.Error(), other.Name)
	}

	t.Run("nested locations", func(t *testing.T) {
		s := newRepos(t).Storage
		backups := at("Backups", "example-archive", "a/", true)
		require.NoError(t, s.InsertLocation(a, backups))

		for _, l := range []*cloudstorage.Location{
			at("Inside", "example-archive", "a/b/", false),
			at("Around", "example-archive", "", false),
			at("Same", "example-archive", "a/", false),
			at("Inside add-only", "example-archive", "a/b/", true),
		} {
			overlap(t, s.InsertLocation(a, l), backups)
		}

		// beside it, in another bucket, or another organization's: fine
		for _, l := range []*cloudstorage.Location{
			at("Beside", "example-archive", "ab/", false),
			at("Other bucket", "example-other", "a/", false),
		} {
			require.NoError(t, s.InsertLocation(a, l), l.Name)
		}
		require.NoError(t, s.InsertLocation(b, at("Theirs", "example-archive", "a/b/", false)))
		// two locations that aren't add-only may still overlap
		require.NoError(t, s.InsertLocation(a, at("Beside inside", "example-archive", "ab/c/", false)))
	})

	t.Run("add-only around or inside", func(t *testing.T) {
		s := newRepos(t).Storage
		inner := at("Inner", "example-archive", "a/b/", false)
		require.NoError(t, s.InsertLocation(a, inner))
		overlap(t, s.InsertLocation(a, at("Top backups", "example-archive", "", true)), inner)
		overlap(t, s.InsertLocation(a, at("Backups", "example-archive", "a/", true)), inner)
		overlap(t, s.InsertLocation(a, at("Same backups", "example-archive", "a/b/", true)), inner)
		require.NoError(t, s.InsertLocation(a, at("Beside backups", "example-archive", "a/c/", true)))
		ls, err := s.ListLocations(a)
		require.NoError(t, err)
		assert.Len(t, ls, 2, "the refused ones aren't stored")
	})

	t.Run("updates", func(t *testing.T) {
		s := newRepos(t).Storage
		backups := at("Backups", "example-archive", "a/", true)
		require.NoError(t, s.InsertLocation(a, backups))
		other := at("Other", "example-other", "", false)
		require.NoError(t, s.InsertLocation(a, other))

		// moved over the add-only one: into its bucket, then its folder
		moved := *other
		moved.Bucket = "example-archive"
		_, err := s.UpdateLocation(a, &moved)
		overlap(t, err, backups)
		moved.Prefix = "a/b/"
		_, err = s.UpdateLocation(a, &moved)
		overlap(t, err, backups)
		moved.Prefix = "b/"
		_, err = s.UpdateLocation(a, &moved)
		require.NoError(t, err)

		// the add-only one moved over another
		m := *backups
		m.Prefix = ""
		_, err = s.UpdateLocation(a, &m)
		overlap(t, err, &moved)

		// add-only turned on over another
		n := moved
		n.Prefix = "b/c/"
		_, err = s.UpdateLocation(a, &n)
		require.NoError(t, err)
		top := at("Top", "example-archive", "b/", false)
		require.NoError(t, s.InsertLocation(a, top))
		n.AddOnly = true
		_, err = s.UpdateLocation(a, &n)
		overlap(t, err, top)

		// a rename of an add-only location next to others: fine
		r := *backups
		r.Name = "Nightly backups"
		ok, err := s.UpdateLocation(a, &r)
		require.NoError(t, err)
		assert.True(t, ok)

		got, err := s.GetLocation(a, n.ID)
		require.NoError(t, err)
		assert.False(t, got.AddOnly, "the refused update isn't stored")
	})

	t.Run("at once", func(t *testing.T) {
		// two overlapping locations at the same moment: at most one is stored
		for range 5 {
			s := newRepos(t).Storage
			var wg sync.WaitGroup
			errs := make([]error, 2)
			for i, l := range []*cloudstorage.Location{
				at("Backups", "example-archive", "a/", true),
				at("Files", "example-archive", "a/b/", false),
			} {
				wg.Add(1)
				go func(i int, l *cloudstorage.Location) {
					defer wg.Done()
					errs[i] = s.InsertLocation(context.WithoutCancel(a), l)
				}(i, l)
			}
			wg.Wait()
			ls, err := s.ListLocations(a)
			require.NoError(t, err)
			assert.LessOrEqual(t, len(ls), 1, "%v", errs)
		}
	})
}
