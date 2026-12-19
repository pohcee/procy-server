package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/session"
)

func deviceKeyFlags(t *testing.T, args ...string) *pflag.FlagSet {
	t.Helper()
	fs := pflag.NewFlagSet("rport", pflag.ContinueOnError)
	SetPFlags(fs)
	require.NoError(t, fs.Parse(args))
	return fs
}

func TestDeviceKeyFlag(t *testing.T) {
	dataDir := t.TempDir()
	conf := filepath.Join(t.TempDir(), "rport.conf")
	require.NoError(t, os.WriteFile(conf, fmt.Appendf(nil, "[client]\n  server = \"https://example.com\"\n  data_dir = %q\n", dataDir), 0o600))
	pFlags := deviceKeyFlags(t, "--print-device-key", "-c", conf)
	printKey, err := pFlags.GetBool("print-device-key")
	require.NoError(t, err)
	require.True(t, printKey)

	var out bytes.Buffer
	require.NoError(t, PrintDeviceKey(conf, pFlags, &out))
	assert.Regexp(t, regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}\n$`), out.String())

	k, err := session.LoadOrCreateKey(filepath.Join(dataDir, "device.key"))
	require.NoError(t, err)
	assert.Equal(t, k.Fingerprint()+"\n", out.String(), "printed a key other than the file's")

	var again bytes.Buffer
	require.NoError(t, PrintDeviceKey(conf, pFlags, &again))
	assert.Equal(t, out.String(), again.String())
}

func TestDeviceKeyFlagDamagedKey(t *testing.T) {
	dataDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, "device.key"), []byte("garbage"), 0o600))
	conf := filepath.Join(t.TempDir(), "rport.conf")
	require.NoError(t, os.WriteFile(conf, fmt.Appendf(nil, "[client]\n  data_dir = %q\n", dataDir), 0o600))
	var out bytes.Buffer
	err := PrintDeviceKey(conf, deviceKeyFlags(t, "--print-device-key", "-c", conf), &out)
	require.Error(t, err)
	assert.Contains(t, err.Error(), filepath.Join(dataDir, "device.key"))
	assert.Empty(t, out.String())
}
