package copy

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/storage"
)

func TestRunner(t *testing.T) {
	v := newEnv(t, storage.Copy{IntervalS: 3600, Deletions: storage.DeletionsMirror, MaxDeletePct: 25})
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		v.write(n, n)
	}
	v.cfg.Bucket = v.e.cfg.Bucket
	r := startEngine(v.e)
	defer func() { require.NoError(t, r.Stop()) }()
	require.Eventually(t, func() bool { return r.Status().State == storage.StateUpToDate }, 5*time.Second, 10*time.Millisecond)
	assert.Len(t, v.remote(), 12)
	assert.Equal(t, v.now().Add(time.Hour), r.Status().NextRun)

	// Run now
	v.write("new", "n")
	cfg := v.cfg
	cfg.Copy.RunRequested = v.now()
	require.NoError(t, r.Update(cfg))
	require.Eventually(t, func() bool { return len(v.remote()) == 13 }, 5*time.Second, 10*time.Millisecond)

	// Held, then Continue
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"} {
		v.remove(n)
	}
	v.advance(25 * time.Hour)
	cfg.Copy.RunRequested = v.now()
	require.NoError(t, r.Update(cfg))
	require.Eventually(t, func() bool { return r.Status().State == storage.StateHeld }, 5*time.Second, 10*time.Millisecond)
	cfg.Copy.ContinueRequested = v.now()
	require.NoError(t, r.Update(cfg))
	require.Eventually(t, func() bool { return len(v.remote()) == 2 }, 5*time.Second, 10*time.Millisecond)

	// Paused: Run now waits
	cfg.Copy.Paused = true
	require.NoError(t, r.Update(cfg))
	require.Eventually(t, func() bool { return r.Status().State == storage.StatePaused }, 5*time.Second, 10*time.Millisecond)
	v.write("while-paused", "p")
	v.advance(time.Minute)
	cfg.Copy.RunRequested = v.now()
	require.NoError(t, r.Update(cfg))
	time.Sleep(100 * time.Millisecond)
	assert.Len(t, v.remote(), 2)
	cfg.Copy.Paused = false
	require.NoError(t, r.Update(cfg))
	require.Eventually(t, func() bool { return len(v.remote()) == 3 }, 5*time.Second, 10*time.Millisecond)
}

func TestRunnerActsOnceAcrossRestarts(t *testing.T) {
	v := newEnv(t, storage.Copy{IntervalS: 3600})
	v.cfg.Copy.RunRequested = v.now().Add(-time.Minute)
	require.NoError(t, v.e.Update(v.cfg))
	r := startEngine(v.e)
	require.Eventually(t, func() bool { return r.Status().State == storage.StateUpToDate }, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, r.Stop())
	assert.Equal(t, v.cfg.Copy.RunRequested.UnixNano(), mustOpenMeta(t, v).UnixNano())
}

func mustOpenMeta(t *testing.T, v *env) time.Time {
	t.Helper()
	v.open()
	return v.e.ix.metaTime(keySeenRun)
}
