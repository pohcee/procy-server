package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func decode(t *testing.T, content string) (enabled bool, configFile string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rport.conf")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	pFlags := pflag.NewFlagSet("rport", pflag.ContinueOnError)
	SetPFlags(pFlags)
	cfg, err := DecodeConfig(path, pFlags, false)
	require.NoError(t, err)
	return cfg.Storage.Enabled, cfg.ConfigFile
}

func TestStorageEnabledFollowsRemoteCommands(t *testing.T) {
	for _, c := range []struct {
		name, content string
		want          bool
	}{
		{"defaults", "", true},
		{"commands on", "[remote-commands]\nenabled = true\n", true},
		{"commands off", "[remote-commands]\nenabled = false\n", false},
		{"commands off, storage on", "[remote-commands]\nenabled = false\n[storage]\nenabled = true\n", true},
		{"commands on, storage off", "[storage]\nenabled = false\n", false},
	} {
		got, file := decode(t, c.content)
		assert.Equal(t, c.want, got, c.name)
		assert.True(t, filepath.IsAbs(file), c.name)
	}
}
