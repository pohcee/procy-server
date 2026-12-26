package copy

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

// A full location (Procy storage over its limit): a copy that writes to it uploads nothing (no new or changed file,
// no conflict copy, no folder object) but still deletes in the bucket and downloads, so that people can free space.
// The run ends Held with HeldStorageFull and the uploads that wait as pending; Continue doesn't override it and a
// restart doesn't remember it (the server says with every put whether the location is still full).
func TestFullRefusesUploadsKeepsDeletions(t *testing.T) {
	t.Run("upload mirror", func(t *testing.T) {
		v := newEnv(t, storage.Copy{Deletions: storage.DeletionsMirror})
		v.write("a.txt", "alpha")
		v.write("b.txt", "beta")
		v.mustRun()
		up := v.e.Status().UploadedBytes

		v.e.SetFull(true)
		v.write("a.txt", "alpha 2")
		v.remove("b.txt")
		v.write("c.txt", "gamma")
		v.write("empty/.keep-out", "")
		v.remove("empty/.keep-out")
		v.advance(25 * time.Hour)
		require.ErrorIs(t, v.run(), ErrHeld)
		st := v.e.Status()
		assert.Equal(t, storage.StateHeld, st.State, "%+v", st)
		assert.Equal(t, storage.HeldStorageFull, st.HeldReason)
		assert.Zero(t, st.HeldDeletes)
		assert.Empty(t, st.Errors)
		assert.EqualValues(t, 2, st.PendingFiles, "a.txt and c.txt wait")
		assert.EqualValues(t, len("alpha 2")+len("gamma"), st.PendingBytes)
		assert.Equal(t, up, st.UploadedBytes)
		assert.Equal(t, map[string]string{"a.txt": "alpha"}, v.remote(), "b.txt deleted, nothing uploaded")

		v.e.Continue()
		v.advance(time.Minute)
		require.ErrorIs(t, v.run(), ErrHeld, "Continue doesn't override a full location")
		assert.Equal(t, storage.HeldStorageFull, v.e.Status().HeldReason)
		v.reopen()
		assert.NotEqual(t, storage.HeldStorageFull, v.e.Status().HeldReason, "not remembered across a restart")

		v.e.SetFull(false)
		v.mustRun()
		assert.Equal(t, map[string]string{"a.txt": "alpha 2", "c.txt": "gamma", "empty/": ""}, v.remote())
	})

	t.Run("both ways", func(t *testing.T) {
		v := newEnv(t, storage.Copy{Direction: storage.BothWays, Conflicts: storage.ConflictKeepBoth})
		for _, n := range []string{"x", "y", "z", "w"} {
			v.write(n, n)
		}
		v.mustRun()

		v.e.SetFull(true)
		v.remove("x")         // deleted on the device: deleted in the bucket
		v.del("y")            // deleted in the bucket: deleted on the device
		v.write("n", "new")   // new on the device: waits
		v.write("z", "z 2")   // changed on the device: waits
		v.put("r", "remote")  // new in the bucket: downloaded
		v.write("w", "w dev") // changed on both sides: the conflict waits
		v.put("w", "w bucket")
		v.advance(time.Minute)
		require.ErrorIs(t, v.run(), ErrHeld)
		st := v.e.Status()
		assert.Equal(t, storage.StateHeld, st.State, "%+v", st)
		assert.Equal(t, storage.HeldStorageFull, st.HeldReason)
		assert.EqualValues(t, 3, st.PendingFiles)
		assert.EqualValues(t, len("xyzw"), st.UploadedBytes, "nothing more uploaded")
		assert.Equal(t, map[string]string{"z": "z", "r": "remote", "w": "w bucket"}, v.remote())
		assert.Equal(t, map[string]string{"z": "z 2", "n": "new", "r": "remote", "w": "w dev"}, files(v.local()))

		v.e.SetFull(false)
		v.advance(time.Minute)
		v.mustRun()
		r := v.remote()
		assert.Equal(t, "new", r["n"])
		assert.Equal(t, "z 2", r["z"])
		assert.Equal(t, "w dev", r["w"])
		assert.Len(t, r, 5, "n, z, r, w and the conflict copy of w")
	})

	// Files that fail while full make the run an error, as they do otherwise; HeldReason still says why uploads wait.
	t.Run("failed deletion", func(t *testing.T) {
		v := newEnv(t, storage.Copy{Deletions: storage.DeletionsMirror})
		v.write("a.txt", "alpha")
		v.mustRun()
		v.e.SetFull(true)
		v.remove("a.txt")
		v.write("b.txt", "beta")
		v.fake.Fail(gcstest.OpDelete, 1, http.StatusForbidden)
		v.advance(25 * time.Hour)
		var ff *FilesFailedError
		require.ErrorAs(t, v.run(), &ff)
		st := v.e.Status()
		assert.Equal(t, storage.StateError, st.State)
		assert.Equal(t, storage.HeldStorageFull, st.HeldReason)
		assert.EqualValues(t, 1, ff.N)
	})

	t.Run(storage.Download, func(t *testing.T) {
		v := newEnv(t, storage.Copy{Direction: storage.Download})
		v.cfg.Location.Full = true
		require.NoError(t, v.e.Update(v.cfg))
		v.put("b.txt", "beta")
		v.mustRun()
		assert.Equal(t, map[string]string{"b.txt": "beta"}, files(v.local()))
		assert.Empty(t, v.e.Status().HeldReason)
	})
}

// When the location is no longer full, the copy runs again without Continue, and a hold it had before stays as it was.
func TestFullClearedResumes(t *testing.T) {
	v := newEnv(t, storage.Copy{})
	v.write("a.txt", "alpha")
	v.cfg.Location.Full = true
	require.NoError(t, v.e.Update(v.cfg))
	require.ErrorIs(t, v.run(), ErrHeld)

	v.cfg.Location.Full = false
	require.NoError(t, v.e.Update(v.cfg))
	v.advance(time.Minute)
	v.mustRun()
	assert.Equal(t, map[string]string{"a.txt": "alpha"}, v.remote())
	assert.Empty(t, v.e.Status().HeldReason)
}

// Going full doesn't change what the index is about: the copy goes on from where it was, it doesn't start anew.
func TestFullKeepsIndex(t *testing.T) {
	v := newEnv(t, storage.Copy{})
	v.write("a.txt", "alpha")
	v.mustRun()
	id := identity(v.cfg)
	v.cfg.Location.Full = true
	assert.Equal(t, id, identity(v.cfg))
}

// The safety check holds deletions while the location is full as at other times, and Continue lets them go.
func TestFullKeepsContinue(t *testing.T) {
	v := newEnv(t, storage.Copy{Deletions: storage.DeletionsMirror, MaxDeletePct: 25})
	for i := range 40 {
		v.write(fmt.Sprintf("f%02d", i), "x")
	}
	v.mustRun()
	for i := range 20 {
		v.remove(fmt.Sprintf("f%02d", i))
	}
	v.advance(25 * time.Hour)
	require.ErrorIs(t, v.run(), ErrHeld)
	require.Equal(t, HeldTooManyDeletes, v.e.Status().HeldReason)

	v.e.SetFull(true)
	require.ErrorIs(t, v.run(), ErrHeld)
	assert.Equal(t, HeldTooManyDeletes, v.e.Status().HeldReason, "the safety check holds deletions while full too")
	assert.Len(t, v.remote(), 40)
	v.e.Continue()
	require.ErrorIs(t, v.run(), ErrHeld)
	assert.Equal(t, storage.HeldStorageFull, v.e.Status().HeldReason)
	assert.Len(t, v.remote(), 20, "Continue lets the deletions go while full")
	v.e.SetFull(false)
	v.mustRun()
	assert.Len(t, v.remote(), 20)
}
