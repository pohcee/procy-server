package copy

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/storage"
)

// A full location (Procy storage over its limit) holds every copy that writes to it, without touching either side;
// a download copy runs as usual. Continue doesn't override it.
func TestFullHoldsUploadCopies(t *testing.T) {
	for _, dir := range []string{storage.Upload, storage.BothWays} {
		t.Run(dir, func(t *testing.T) {
			c := storage.Copy{Direction: dir}
			if dir == storage.BothWays {
				c.Conflicts = storage.ConflictKeepBoth
			}
			v := newEnv(t, c)
			v.e.SetFull(true)
			v.write("a.txt", "alpha")
			v.put("b.txt", "beta")

			require.ErrorIs(t, v.run(), ErrHeld)
			st := v.e.Status()
			assert.Equal(t, storage.StateHeld, st.State)
			assert.Equal(t, storage.HeldStorageFull, st.HeldReason)
			assert.Zero(t, st.HeldDeletes)
			assert.Equal(t, map[string]string{"b.txt": "beta"}, v.remote(), "nothing uploaded")
			assert.Equal(t, map[string]string{"a.txt": "alpha"}, files(v.local()), "nothing downloaded")

			v.e.Continue()
			v.advance(time.Minute)
			require.ErrorIs(t, v.run(), ErrHeld, "Continue doesn't override a full location")
			assert.Equal(t, storage.HeldStorageFull, v.e.Status().HeldReason)

			// a restart while full: not remembered as a held plan (the next put says whether it is still full)
			v.reopen()
			assert.NotEqual(t, storage.HeldStorageFull, v.e.Status().HeldReason)
		})
	}

	t.Run(storage.Download, func(t *testing.T) {
		v := newEnv(t, storage.Copy{Direction: storage.Download})
		v.cfg.Location.Full = true
		require.NoError(t, v.e.Update(v.cfg))
		v.put("b.txt", "beta")
		v.mustRun()
		assert.Equal(t, map[string]string{"b.txt": "beta"}, files(v.local()))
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

// A Continue given for a safety hold isn't lost while the location is full: it applies once it is no longer full.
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

	v.e.Continue()
	v.e.SetFull(true)
	require.ErrorIs(t, v.run(), ErrHeld)
	assert.Equal(t, storage.HeldStorageFull, v.e.Status().HeldReason)
	assert.Len(t, v.remote(), 40)
	v.e.SetFull(false)
	v.mustRun()
	assert.Len(t, v.remote(), 20)
}
