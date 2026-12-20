package doors

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/session"
)

const (
	keyA = "SHA256:AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE"
	keyB = "SHA256:AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI"
	keyC = "SHA256:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM"
)

// TestExitEntriesWithOneTarget: two exit entries with one target, however it is spelled, allow the keys of both.
func TestExitEntriesWithOneTarget(t *testing.T) {
	m, err := NewManager(clientconfig.DoorsConfig{Enabled: true, Exit: []clientconfig.DoorExit{
		{Target: "127.0.0.1:104", EntryKeys: []string{keyA}},
		{Target: "[::ffff:127.0.0.1]:104", EntryKeys: []string{keyB}},
		{Target: "127.0.0.1:105", EntryKeys: []string{keyC}},
	}}, session.Key{}, logger.NewLogger("test", logger.LogOutput{}, logger.LogLevelError))
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{keyA: true, keyB: true}, m.exits["127.0.0.1:104"].keys)
	assert.Equal(t, map[string]bool{keyC: true}, m.exits["127.0.0.1:105"].keys)
}
