package pairing

import (
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/logger"
)

func TestPublishedVersion(t *testing.T) {
	var body atomic.Value
	body.Store("0.21.1\n")
	var status atomic.Int32
	status.Store(http.StatusOK)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		assert.Equal(t, "/downloads/rport/stable/VERSION", r.URL.Path)
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(body.Load().(string)))
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	var clock atomic.Value
	clock.Store(now)
	p := newPublishedVersion(srv.URL+"/downloads", logger.NewLogger("test", logger.LogOutput{File: os.Stdout}, logger.LogLevelDebug),
		func() time.Time { return clock.Load().(time.Time) })

	// the first call starts the fetch and doesn't wait for it
	_ = p.Get()
	require.Eventually(t, func() bool { return p.Get() == "0.21.1" }, 5*time.Second, 5*time.Millisecond)
	assert.EqualValues(t, 1, hits.Load(), "cached within the TTL")

	// a failed fetch keeps the last known version and retries sooner
	status.Store(http.StatusNotFound)
	clock.Store(now.Add(publishedTTL))
	_ = p.Get()
	require.Eventually(t, func() bool { return hits.Load() == 2 }, 5*time.Second, 5*time.Millisecond)
	require.Eventually(t, func() bool { p.mu.Lock(); defer p.mu.Unlock(); return !p.refreshing }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, "0.21.1", p.Get())

	// garbage is refused, the last known version stays
	status.Store(http.StatusOK)
	body.Store("<html>not found</html>")
	clock.Store(now.Add(publishedTTL + publishedRetry))
	_ = p.Get()
	require.Eventually(t, func() bool { return hits.Load() == 3 }, 5*time.Second, 5*time.Millisecond)
	require.Eventually(t, func() bool { p.mu.Lock(); defer p.mu.Unlock(); return !p.refreshing }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, "0.21.1", p.Get())

	// a new release is picked up after the retry period, a leading v dropped
	body.Store("v0.22.0")
	clock.Store(now.Add(publishedTTL + 2*publishedRetry))
	_ = p.Get()
	require.Eventually(t, func() bool { return p.Get() == "0.22.0" }, 5*time.Second, 5*time.Millisecond)
}

func TestPublishedVersionWithoutDownloadsURL(t *testing.T) {
	var p *publishedVersion = newPublishedVersion("", nil, time.Now)
	assert.Nil(t, p)
	assert.Equal(t, "", p.Get())
}
