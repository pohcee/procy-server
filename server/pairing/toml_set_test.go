package pairing

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tomlSet runs toml_set of a script of the server (functions.sh, or one released before) on a config.
func tomlSet(t *testing.T, script, conf string, args ...string) (string, error) {
	t.Helper()
	b, err := os.ReadFile(script)
	require.NoError(t, err)
	_, fn, ok := strings.Cut(string(b), "\ntoml_set() {\n")
	require.True(t, ok, script)
	fn, _, _ = strings.Cut(fn, "\n}\n")
	file := filepath.Join(t.TempDir(), "rport.conf")
	require.NoError(t, os.WriteFile(file, []byte(conf), 0o600))                                                               //nolint:gosec // in the test's own folder
	cmd := exec.Command("sh", append([]string{"-c", "toml_set() {\n" + fn + "\n}\ntoml_set \"$@\"", "sh", file}, args...)...) //nolint:gosec // the server's own script
	out, runErr := cmd.CombinedOutput()
	if runErr != nil {
		t.Logf("%s", out)
	}
	after, err := os.ReadFile(file)
	require.NoError(t, err)
	return string(after), runErr
}

// Servers already released set file reception in the example config of the client they install or update, and look
// for "enabled = " in the 100 lines after [file-reception], past its end: no other one may follow there.
func TestFileReceptionInTheExampleConfig(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	b, err := os.ReadFile("../../rport.example.conf")
	require.NoError(t, err)
	example := strings.ReplaceAll(string(b), "\r\n", "\n")
	require.Equal(t, 1, strings.Count(example, "\n  # enabled = true\n"), "the line of [file-reception]")
	for _, script := range []string{"testdata/baseline/rport-installer.sh", "testdata/baseline/rport-update.sh", "templates/linux/functions.sh"} {
		t.Run(script, func(t *testing.T) {
			for _, value := range []string{"true", "false"} {
				got, err := tomlSet(t, script, example, "file-reception", "enabled", value)
				require.NoError(t, err)
				assert.Equal(t, strings.Replace(example, "\n  # enabled = true\n", "\n  enabled = "+value+"\n", 1), got)
			}
		})
	}
}

func TestTomlSetStaysInItsBlock(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	for _, c := range []struct{ name, conf, want string }{
		{"a block of the user's after it", "[file-reception]\n  # enabled = true\n[doors]\n  enabled = true\n",
			"[file-reception]\n  enabled = false\n[doors]\n  enabled = true\n"},
		{"a block that is a comment after it", "[file-reception]\n  # enabled = true\n#[doors]\n#  enabled = true\n",
			"[file-reception]\n  enabled = false\n#[doors]\n#  enabled = true\n"},
		{"the set line, not the comment before it", "[file-reception]\n  # enabled = true\n  enabled=true\n",
			"[file-reception]\n  # enabled = true\n  enabled = false\n"},
		{"the second block", "[doors]\n  enabled = true\n  [[doors.entry]]\n[file-reception]\n  enabled = true\n",
			"[doors]\n  enabled = true\n  [[doors.entry]]\n[file-reception]\n  enabled = false\n"},
		{"only in another block", "[file-reception]\n  # protected = ['/bin']\n[doors]\n  enabled = true\n",
			"[file-reception]\n  enabled = false\n  # protected = ['/bin']\n[doors]\n  enabled = true\n"},
		{"the block is empty and last", "[file-reception]", "[file-reception]\n  enabled = false"},
		{"a comment that starts with a bracket", "[file-reception]\n  ## [note] on this\n  # enabled = true\n",
			"[file-reception]\n  ## [note] on this\n  enabled = false\n"},
		{"a header that is a comment before it", "#[file-reception]\n#  enabled = true\n[file-reception]\n  enabled = true\n",
			"#[file-reception]\n#  enabled = true\n[file-reception]\n  enabled = false\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := tomlSet(t, "templates/linux/functions.sh", c.conf, "file-reception", "enabled", "false")
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}
	t.Run("the block is a comment", func(t *testing.T) {
		conf := "#[file-reception]\n#  enabled = true\n[doors]\n  enabled = true\n"
		got, err := tomlSet(t, "templates/linux/functions.sh", conf, "file-reception", "enabled", "false")
		require.Error(t, err)
		assert.Equal(t, conf, got)
	})
}
