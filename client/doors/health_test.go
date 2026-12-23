package doors

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The client replaces the health file every 2 s: a replacement between the check's look at it and its opening is
// read again once, not taken as a failure; one that happens every time is (#41 L-e).
func TestHealthFileReplacedWhileRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, HealthFile)
	require.NoError(t, writeHealth(path, Health{WrittenAt: time.Now()}))
	replaced := 0
	healthFileOpening = func() {
		replaced++
		if replaced == 1 {
			require.NoError(t, writeHealth(path, Health{WrittenAt: time.Now()}))
		}
	}
	t.Cleanup(func() { healthFileOpening = func() {} })
	_, err := readHealthFile(path)
	require.NoError(t, err)
	assert.Equal(t, 2, replaced)

	healthFileOpening = func() { require.NoError(t, writeHealth(path, Health{WrittenAt: time.Now()})) }
	_, err = readHealthFile(path)
	assert.ErrorContains(t, err, "changed while it was opened")
}
