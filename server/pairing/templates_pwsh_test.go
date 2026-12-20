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
	return runPwshWith(t, nil, files, script)
}

// runPwshWith is runPwsh with more arguments for docker run.
func runPwshWith(t *testing.T, dockerArgs []string, files map[string][]byte, script string) string {
	t.Helper()
	if !testbox.Available() {
		t.Skip("no docker")
	}
	dir := t.TempDir()
	for name, b := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), b, 0o644)) //nolint:gosec // read by the container
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "test.ps1"), []byte(script), 0o644)) //nolint:gosec // read by the container
	args := append([]string{"run", "--rm", "-v", dir + ":/t:ro"}, dockerArgs...)
	cmd := exec.Command("docker", append(args, pwshImage, "pwsh", "-NoProfile", "-File", "/t/test.ps1")...)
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
Show 'last' (Select-LastPathEntry -Path 'C:\A;C:\Program Files\rport;%B%;C:\Program Files\RPort\' -Entry $dir)
Show 'lastone' (Select-LastPathEntry -Path 'C:\A;C:\Program Files\rport;%B%;' -Entry $dir)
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
		`last=C:\A;%B%;C:\Program Files\RPort\`,
		`lastone=C:\A;C:\Program Files\rport;%B%;`,
		`version=1.8.0`,
		`noversion=`,
	}, "\n") + "\n"
	assert.Equal(t, want, out)
}

// uninstall.bat's PowerShell line, as New-Uninstaller writes it: it parses, and takes the folder out of a Path
// (the registry key is replaced by an object) and nothing else.
func TestWindowsUninstallerCleansThePath(t *testing.T) {
	files := map[string][]byte{"functions.ps1": mustRead("templates/windows/functions.ps1")}
	out := runPwsh(t, files, `
. /t/functions.ps1
$installDir = '/tmp'
$null = New-Uninstaller
$bat = Get-ChildItem /tmp | Where-Object { $_.Name -like '*uninstall.bat' }
$line = @(Get-Content $bat.FullName | Where-Object { $_ -like 'powershell *' })
Write-Output "lines=$($line.Count)"
Write-Output "redirected=$((@(Get-Content $bat.FullName | Select-String '>\s*(\w+)' -AllMatches).Matches | ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique -CaseSensitive) -join ' ')"
$command = ([regex]'-Command "(.*)"$').Match($line[0]).Groups[1].Value
Write-Output "inner quotes=$($command.Contains('"'))"
$errors = $null
$null = [System.Management.Automation.Language.Parser]::ParseInput($command, [ref]$null, [ref]$errors)
Write-Output "errors=$($errors -join '; ')"
$env:ProgramFiles = 'C:\Program Files'
$open = "[Microsoft.Win32.Registry]::LocalMachine.OpenSubKey('SYSTEM\CurrentControlSet\Control\Session Manager\Environment', `+"`"+`$true)"
Write-Output "key=$($command.Contains($open))"
foreach ($path in '%SystemRoot%\system32;C:\Program Files\RPort\;C:\Program Files\rport;C:\Program Files\rport2', 'C:\Windows;', '') {
    $global:was = $path
    $global:key = New-Object PSObject
    $global:key | Add-Member ScriptMethod GetValue { param($n, $d, $o) if ($n -eq 'Path' -and $o -eq 'DoNotExpandEnvironmentNames') { $global:was } }
    $global:key | Add-Member ScriptMethod SetValue { param($n, $v, $k) $global:was = "$v ($n $k)" }
    & ([scriptblock]::Create($command.Replace($open, '$global:key')))
    Write-Output "path=$($global:was)"
}
`)
	want := []string{"lines=1", "redirected=NUL", "inner quotes=False", "errors=", "key=True",
		`path=%SystemRoot%\system32;C:\Program Files\rport2 (Path ExpandString)`, `path=C:\Windows (Path ExpandString)`, "path="}
	assert.Equal(t, strings.Join(want, "\n")+"\n", out)
}

// Installing and restoring procy.exe: a copy that isn't what was staged never replaces the one there.
func TestWindowsProcyExeHelpers(t *testing.T) {
	out := runPwsh(t, map[string][]byte{"helpers.ps1": []byte(procyHelpers(t, "templates/windows/functions.ps1"))}, `
. /t/helpers.ps1
$null = New-Item -ItemType Directory /tmp/a, /tmp/s
$dest = '/tmp/a/procy.exe'
function Show($label) { Write-Output "$label=$(if (Test-Path $dest) { Get-Content $dest } else { 'none' }) files=$(@(Get-ChildItem /tmp/a).Count)" }
Set-Content /tmp/s/new 'new'
Set-Content /tmp/s/old 'old'
Install-ProcyExe -Source /tmp/s/new -Dest $dest; Show 'install'
$null = Restore-ProcyExe -Dest $dest -WasThere $true -Backup /tmp/s/old; Show 'restored'
$null = Restore-ProcyExe -Dest $dest -WasThere $true -Backup /tmp/s/missing; Show 'nobackup'
$null = Restore-ProcyExe -Dest $dest -WasThere $false -Backup /tmp/s/missing; Show 'removed'
Copy-Item /tmp/s/old $dest
function Copy-Item { param($LiteralPath, $Destination, [switch]$Force, $ErrorAction) Set-Content $Destination 'ne' }
try { Install-ProcyExe -Source /tmp/s/new -Dest $dest } catch { Write-Output "error=$($_.Exception.Message)" }
Show 'damaged'
Remove-Item function:Copy-Item
function Move-Item { param($LiteralPath, $Destination, [switch]$Force, $ErrorAction)
    if ($LiteralPath -like '*procy.new') { throw 'in use' }
    Microsoft.PowerShell.Management\Move-Item -LiteralPath $LiteralPath -Destination $Destination }
try { Install-ProcyExe -Source /tmp/s/new -Dest $dest } catch { Write-Output "error=$($_.Exception.Message)" }
Show 'putback'
`)
	assert.Equal(t, strings.Join([]string{"install=new files=1", "restored=old files=1", "nobackup=old files=1", "removed=none files=0",
		"error=the copy of /tmp/s/new is damaged", "damaged=old files=1", "error=in use", "putback=old files=1"}, "\n")+"\n", out)
}

// The Windows installer's edits of the example config change the keys they name and no others, for example not
// accept_from_server with server.
func TestWindowsInstallerConfigEdits(t *testing.T) {
	install := string(mustRead("templates/windows/install.ps1"))
	begin, end := strings.Index(install, "# Put variables into the config"), strings.Index(install, "# Set the system UUID")
	require.True(t, begin >= 0 && end > begin)
	out := runPwsh(t, map[string][]byte{"example.conf": testbox.ExampleConf(t)}, `
$installDir = 'C:\Program Files\rport'; $dataDir = "$installDir\data"
$connect_url = 'https://connect.example.com'; $client_id = 'id'; $password = 'pw'; $fingerprint = 'aa:bb'
$example = Get-Content /t/example.conf -Encoding utf8
$configContent = $example
`+install[begin:end]+`
for ($i = 0; $i -lt $example.Count; $i++) { if ($example[$i] -cne $configContent[$i]) { Write-Output $configContent[$i] } }
`)
	assert.Equal(t, strings.Join([]string{`  server = "https://connect.example.com"`, `  fingerprint = "aa:bb"`, `  auth = "id:pw"`,
		`  data_dir = 'C:\Program Files\rport\data'`, `  log_file = 'C:\Program Files\rport\rport.log'`}, "\n")+"\n", out)
}
