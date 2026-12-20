//go:build templates

package pairing

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/pairing/testbox"
)

const pwshImage = "mcr.microsoft.com/powershell:latest"

// runPwsh runs a script with PowerShell 7 on Linux (docker). The Windows-only parts can't run there; this
// checks that the scripts parse and that the procy helpers' pure functions do what they say. The Windows
// job of test_one_program.yml runs the scripts with PowerShell 5.1.
func runPwsh(t *testing.T, files map[string][]byte, script string) string {
	t.Helper()
	if !testbox.Available() {
		t.Skip("no docker")
	}
	dir := t.TempDir()
	for name, b := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), b, 0o644)) //nolint:gosec // read by the container
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "test.ps1"), []byte(script), 0o644)) //nolint:gosec // read by the container
	cmd := exec.Command("docker", "run", "--rm", "-v", dir+":/t:ro", pwshImage, "pwsh", "-NoProfile", "-File", "/t/test.ps1")
	var stderr strings.Builder // apart: docker reports there that it downloads the image
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	require.NoError(t, err, string(out)+stderr.String())
	return string(out)
}

func TestWindowsScriptsParse(t *testing.T) {
	cfg := scriptSettings{DownloadsURL: dlURL, PairingURL: publicURL + "/pairing"}
	inst, _, err := renderInstaller(osWindows, testDeposit, cfg)
	require.NoError(t, err)
	upd, _ := renderUpdate(osWindows, cfg)
	files := map[string][]byte{"install.ps1": inst, "update.ps1": upd, "supervise.ps1": mustRead("templates/windows/update_supervisor.ps1")}
	out := runPwsh(t, files, `
foreach ($f in 'install.ps1', 'update.ps1', 'supervise.ps1') {
    $errors = $null
    $null = [System.Management.Automation.Language.Parser]::ParseFile("/t/$f", [ref]$null, [ref]$errors)
    if ($errors) { Write-Output "$f : $($errors -join '; ')" } else { Write-Output "$f parses" }
}`)
	assert.Equal(t, "install.ps1 parses\nupdate.ps1 parses\nsupervise.ps1 parses\n", out)
}

func TestWindowsPathEntryHelpers(t *testing.T) {
	helpers := procyHelpers(t, "templates/windows/functions.ps1")
	out := runPwsh(t, map[string][]byte{"helpers.ps1": []byte(helpers)}, `
. /t/helpers.ps1
$dir = 'C:\Program Files\rport'
function Show($label, $value) { Write-Output "$label=$value" }
Show 'add' (Join-PathEntry -Path 'C:\Windows;%SystemRoot%\system32' -Entry $dir)
Show 'again' (Join-PathEntry -Path 'C:\Windows;C:\Program Files\rport' -Entry $dir)
Show 'slash' (Join-PathEntry -Path 'C:\Windows;c:\program files\RPORT\' -Entry $dir)
Show 'empty' (Join-PathEntry -Path '' -Entry $dir)
Show 'trailing' (Join-PathEntry -Path 'C:\Windows;' -Entry $dir)
Show 'remove' (Remove-PathEntry -Path 'C:\Windows;C:\Program Files\rport;%SystemRoot%\system32;c:\program files\rport\' -Entry $dir)
Show 'removenone' (Remove-PathEntry -Path 'C:\Windows' -Entry $dir)
Set-Content -Path /tmp/procy -Value "#!/bin/sh`+"`n"+`echo 1.8.0"
chmod 755 /tmp/procy
Show 'version' (Get-ProcyVersion -Path /tmp/procy)
Show 'noversion' (Get-ProcyVersion -Path /nonexistent)
`)
	want := strings.Join([]string{
		`add=C:\Windows;%SystemRoot%\system32;C:\Program Files\rport`,
		`again=C:\Windows;C:\Program Files\rport`,
		`slash=C:\Windows;c:\program files\RPORT\`,
		`empty=C:\Program Files\rport`,
		`trailing=C:\Windows;C:\Program Files\rport`,
		`remove=C:\Windows;%SystemRoot%\system32`,
		`removenone=C:\Windows`,
		`version=1.8.0`,
		`noversion=`,
	}, "\n") + "\n"
	assert.Equal(t, want, out)
}
