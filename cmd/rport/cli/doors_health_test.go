package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientdoors "github.com/pohcee/procy-server/client/doors"
)

func TestDoorsHealthFlag(t *testing.T) {
	dataDir := t.TempDir()
	conf := filepath.Join(t.TempDir(), "rport.conf")
	require.NoError(t, os.WriteFile(conf, fmt.Appendf(nil, "[client]\n  server = \"https://example.com\"\n  data_dir = %q\n", dataDir), 0o600))
	pFlags := deviceKeyFlags(t, "--doors-health", "-c", conf)
	check, err := pFlags.GetBool("doors-health")
	require.NoError(t, err)
	require.True(t, check)

	var out bytes.Buffer
	assert.ErrorContains(t, DoorsHealth(conf, pFlags, &out), "doesn't exist")

	now := time.Now()
	b, err := json.Marshal(clientdoors.Health{WrittenAt: now, Connected: true, ServerAnsweredAt: now,
		Entries: []clientdoors.EntryHealth{{Listen: "192.0.2.20:104", Shared: true, State: "listening"}}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, clientdoors.HealthFile), b, 0o644))
	require.NoError(t, DoorsHealth(conf, pFlags, &out))
	assert.Equal(t, "ok\n", out.String())
}
