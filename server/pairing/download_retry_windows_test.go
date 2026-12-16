package pairing

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/library"
)

// runPowerShell runs script with the PowerShell that every Windows has (5.1), as devices do.
func runPowerShell(t *testing.T, script string, env ...string) (string, int) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "script.ps1")
	require.NoError(t, os.WriteFile(path, []byte(script), 0600))
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", path)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		t.Fatal(err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

func TestPowerShellVersion(t *testing.T) {
	out, _ := runPowerShell(t, "$PSVersionTable.PSVersion.ToString()")
	assert.True(t, strings.HasPrefix(out, "5.1."), out)
}

// Every PowerShell script must be valid for the old version, which devices run.
func TestScriptsParseInWindowsPowerShell(t *testing.T) {
	check := func(t *testing.T, code string) {
		file := filepath.Join(t.TempDir(), "check.ps1")
		require.NoError(t, os.WriteFile(file, []byte(code), 0600))
		out, exit := runPowerShell(t, `$errors = $null; $tokens = $null
$null = [System.Management.Automation.Language.Parser]::ParseFile($env:FILE, [ref]$tokens, [ref]$errors)
$errors | ForEach-Object { "$( $_.Extent.StartLineNumber ): $( $_.Message )" }
exit $errors.Count`, "FILE="+file)
		assert.Equal(t, 0, exit, out)
	}
	for _, name := range []string{"functions", "install", "update"} {
		t.Run(name, func(t *testing.T) { check(t, string(mustRead("templates/windows/"+name+".ps1"))) })
	}
	entries, err := library.Builtins()
	require.NoError(t, err)
	for _, e := range entries {
		if i, ok := e.Content.Implementations[library.OSWindows]; ok && i.Interpreter == "powershell" {
			t.Run(e.Key, func(t *testing.T) { check(t, i.Code) })
		}
	}
}

func TestPowerShellDownloadTriesAgain(t *testing.T) {
	functions := string(mustRead("templates/windows/functions.ps1"))
	want := strings.Repeat("the whole file\n", 1000)
	for _, fault := range []string{"drop", "short", "cut", "408", "503"} {
		t.Run(fault, func(t *testing.T) {
			srv := newFlakyServer(t, map[string]string{"/f": want}, map[string][]string{"/f": {fault}})
			file := filepath.Join(t.TempDir(), "f")
			out, exit := runPowerShell(t, functions+"\nSave-Url -Url $env:URL -Path $env:FILE\n", "URL="+srv.URL+"/f", "FILE="+file)
			require.Equal(t, 0, exit, out)
			got, err := os.ReadFile(file)
			require.NoError(t, err)
			assert.True(t, want == string(got), "%d of %d bytes: %s", len(got), len(want), out)
		})
	}
	for _, code := range []string{"401", "404", "423", "429"} {
		t.Run(code, func(t *testing.T) {
			srv := newFlakyServer(t, nil, map[string][]string{"/f": {code}})
			out, exit := runPowerShell(t, functions+"\nSave-Url -Url $env:URL -Path $env:FILE\n", "URL="+srv.URL+"/f", "FILE="+filepath.Join(t.TempDir(), "f"))
			assert.NotEqual(t, 0, exit, out)
			assert.Equal(t, 1, srv.hits["/f"])
		})
	}
	t.Run("text", func(t *testing.T) {
		srv := newFlakyServer(t, map[string]string{"/v": "1.2.3\n"}, map[string][]string{"/v": {"503", "short", "cut"}})
		out, exit := runPowerShell(t, functions+"\n$v = Get-UrlText $env:URL\nWrite-Output \"version=[$( $v.Trim() )] $( @($v).Count )\"\n", "URL="+srv.URL+"/v")
		require.Equal(t, 0, exit, out)
		assert.Contains(t, out, "version=[1.2.3] 1", "only the text is returned, not the messages")
	})
}

func TestPowerShellBuiltinsFetchTheUpdateScriptAgain(t *testing.T) {
	const script = "param([switch]$m, [switch]$s)\nWrite-Output \"RAN m=$m\"\nexit 4\n"
	entries, err := library.Builtins()
	require.NoError(t, err)
	for _, e := range entries {
		if e.Key != "client-update" && e.Key != "server-switch" {
			continue
		}
		for name, tc := range map[string]struct {
			files  map[string]string
			faults []string
			ran    bool
		}{
			"good":         {files: map[string]string{"/pairing/update": script}, ran: true},
			"after faults": {files: map[string]string{"/pairing/update": script}, faults: []string{"503", "short", "cut"}, ran: true},
			"missing":      {},
			"limited":      {faults: []string{"429"}},
		} {
			t.Run(e.Key+" "+name, func(t *testing.T) {
				srv := newFlakyServer(t, tc.files, map[string][]string{"/pairing/update": tc.faults})
				out, exit := runPowerShell(t, strings.ReplaceAll(e.Content.Implementations[library.OSWindows].Code, "{{server_url}}", srv.URL))
				assert.Equal(t, tc.ran, strings.Contains(out, "RAN"), out)
				if tc.ran {
					assert.Equal(t, 4, exit, out)
				} else {
					assert.NotEqual(t, 0, exit, out)
					assert.Equal(t, 1, srv.hits["/pairing/update"])
				}
				left, err := filepath.Glob(`C:\Windows\Temp\rport-update-*.ps1`)
				require.NoError(t, err)
				assert.Empty(t, left)
			})
		}
	}
}
