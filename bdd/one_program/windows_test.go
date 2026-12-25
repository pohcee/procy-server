//go:build one_program && windows

package one_program

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/pairing/testbox"
)

// Rows 11 and 12 (the zip part) on a Windows runner, as administrator, with Windows PowerShell 5.1: a
// released client installed by the installer of this commit, then Client update with procy.exe, rollbacks
// with and without a procy.exe before, and a procy.exe in use during an update.

const winDir = `C:\Program Files\rport`

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, b := range files {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write(b)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return b
}

func winProcy(t *testing.T, version string) []byte {
	return readFile(t, goBuild(t, "bdd/one_program/fakeprocy", "-X main.version="+version, "CGO_ENABLED=0"))
}

func winZip(t *testing.T, rportExe []byte, procyVersion string) []byte {
	files := map[string][]byte{"rport.exe": rportExe, "rport.example.conf": testbox.ExampleConf(t), "LICENSE": []byte("license\n")}
	if procyVersion != "" {
		files["procy.exe"] = winProcy(t, procyVersion)
		files["VERSIONS"] = []byte("rport x\nprocy " + procyVersion + "\n")
		files["LICENSES/procy/THIRD-PARTY.txt"] = []byte("third party\n")
	}
	return zipOf(t, files)
}

func ps(t *testing.T, script string) (string, error) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "step.ps1")
	require.NoError(t, os.WriteFile(f, []byte(script), 0o600))
	cmd := exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", f)
	cmd.Env = windowsPowerShellEnv()
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// windowsPowerShellEnv is the environment without PSModulePath. The job's steps run in PowerShell 7, whose
// PSModulePath Windows PowerShell 5.1 would inherit; it then finds PowerShell 7's modules, which it can't load, and
// has no Get-FileHash. On a device, the scripts aren't started from PowerShell 7's environment.
func windowsPowerShellEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(e), "PSMODULEPATH=") {
			env = append(env, e)
		}
	}
	return env
}

func TestWindowsPowerShellFindsItsModules(t *testing.T) {
	const script = "$PSVersionTable.PSVersion.ToString(); (Get-Command Get-FileHash -ErrorAction SilentlyContinue).Name; $env:PSModulePath"
	inherited, _ := exec.Command("powershell.exe", "-NoProfile", "-Command", script).CombinedOutput()
	t.Logf("with the job's PSModulePath:\n%s", inherited)
	out, err := ps(t, script)
	t.Logf("without it:\n%s", out)
	require.NoError(t, err, out)
	assert.Contains(t, out, "Get-FileHash")
}

// The supervisor puts rport.exe and rport.conf in place with a rename that keeps the access rights of the file there,
// and a file it can't replace stays what it was.
func TestWindowsCheckedCopy(t *testing.T) {
	supervisor := string(readFile(t, filepath.Join(repoRoot(t), "server", "pairing", "templates", "windows", "update_supervisor.ps1")))
	begin, end := strings.Index(supervisor, "# BEGIN file helpers"), strings.Index(supervisor, "# END file helpers")
	require.True(t, begin >= 0 && end > begin)
	dir := t.TempDir()
	out, err := ps(t, "$ErrorActionPreference = 'Stop'\r\nSet-Location '"+dir+"'\r\n$d = '"+dir+"'\r\n"+supervisor[begin:end]+`
Set-Content "$d\conf" 'edited'
Set-Content "$d\backup" 'old'
$null = icacls "$d\conf" /inheritance:r /grant '*S-1-5-18:F' '*S-1-5-32-544:F'
$before = (Get-Acl "$d\conf").Sddl
Write-Output "differs=$((Get-Acl "$d\backup").Sddl -ne $before)"
Install-CheckedCopy -Source "$d\backup" -Dest "$d\conf" -Temp "$d\conf.rollback"
Write-Output "content=$(Get-Content "$d\conf") rights=$((Get-Acl "$d\conf").Sddl -eq $before)"
Set-Content "$d\next" 'next'
$open = [IO.File]::Open("$d\conf", 'Open', 'Read', 'Read')
try { Install-CheckedCopy -Source "$d\next" -Dest "$d\conf" -Temp "$d\conf.rollback"; Write-Output 'replaced' } catch { Write-Output 'in use' }
$open.Close()
Write-Output "content=$(Get-Content "$d\conf") files=$((Get-ChildItem $d | Sort-Object Name | ForEach-Object { $_.Name }) -join ' ')"
`)
	require.NoError(t, err, out)
	assert.Equal(t, "differs=True\ncontent=old rights=True\nin use\ncontent=old files=backup conf next\n", strings.ReplaceAll(out, "\r\n", "\n"))
}

func machinePathCount(t *testing.T) int {
	out, err := ps(t, `$k = [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey('SYSTEM\CurrentControlSet\Control\Session Manager\Environment')
@(([string]$k.GetValue('Path', '', 'DoNotExpandEnvironmentNames')) -split ';' | Where-Object { $_.TrimEnd('\') -ieq '`+winDir+`' }).Count`)
	require.NoError(t, err, out)
	var n int
	_, _ = fmt.Sscan(strings.TrimSpace(out), &n)
	return n
}

func winStatus(t *testing.T) string {
	b, err := os.ReadFile(filepath.Join(winDir, "update", "status.json"))
	require.NoError(t, err)
	return string(b)
}

func TestWindowsZipInstallAndUpdate(t *testing.T) {
	s := startServer(t)
	s.dl.Publish("stable", "0.30.3", map[string][]byte{"rport_windows_x86_64.zip": releasedAsset(t, "0.30.3", "rport_0.30.3_windows_x86_64.zip")})
	installer := filepath.Join(t.TempDir(), "installer.ps1")
	out, err := ps(t, fmt.Sprintf(`$ProgressPreference = 'SilentlyContinue'
Invoke-WebRequest -UseBasicParsing -Uri '%s/pairing/%s' -OutFile '%s'
& '%s' -x -r`, s.dl.URL(), s.pairingCode(), installer, installer))
	require.NoError(t, err, out)
	require.Regexp(t, "Installation of (rport|the Procy client) finished", out)
	assert.False(t, fileExists(filepath.Join(winDir, "procy.exe")), "the released zip has no procy.exe")

	newRport := readFile(t, goBuild(t, "cmd/rport", "-X github.com/pohcee/procy-server/share.BuildVersion="+newVersion, "CGO_ENABLED=0"))
	broken := readFile(t, goBuild(t, "server/pairing/testbox/fakeclient", "-X main.version=0.99.1 -X main.mode=noconnect", "CGO_ENABLED=0"))
	entry := filepath.Join(t.TempDir(), "client-update.ps1")
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "server", "library", "builtin", "client-update", "windows.ps1"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(entry, []byte(strings.ReplaceAll(string(b), "{{server_url}}", s.dl.URL())), 0o600))
	update := func() (string, error) { return ps(t, "& '"+entry+"'") }

	// rollback of a device without procy.exe: it is gone again, the PATH as before
	pathBefore := machinePathCount(t)
	s.dl.Publish("stable", "0.99.1", map[string][]byte{"rport_windows_x86_64.zip": winZip(t, broken, procyNew)})
	out, _ = update()
	assert.Contains(t, winStatus(t), `"status":"rolled_back"`, out)
	assert.False(t, fileExists(filepath.Join(winDir, "procy.exe")))
	assert.NotContains(t, string(readFile(t, filepath.Join(winDir, "update", "update.log"))), "procy.exe installed", "only after the client is healthy")
	assert.Equal(t, pathBefore, machinePathCount(t))

	// Client update: procy.exe beside rport.exe, the PATH once, procy.json
	s.dl.Publish("stable", newVersion, map[string][]byte{"rport_windows_x86_64.zip": winZip(t, newRport, procyNew)})
	out, err = update()
	require.NoError(t, err, out)
	assert.Contains(t, winStatus(t), `"status":"success"`, out)
	assert.Equal(t, winProcy(t, procyNew), readFile(t, filepath.Join(winDir, "procy.exe")))
	assert.Equal(t, 1, machinePathCount(t))
	pj := string(readFile(t, filepath.Join(winDir, "procy.json")))
	assert.Contains(t, pj, `"written_by":"update"`)
	assert.Contains(t, pj, s.dl.URL()+"/pairing")
	acl, _ := ps(t, `(Get-Acl -LiteralPath '`+winDir+`\procy.json').Access | ForEach-Object { "$($_.IdentityReference.Translate([Security.Principal.SecurityIdentifier])) $($_.FileSystemRights)" }`)
	assert.Contains(t, acl, "S-1-5-32-545 ReadAndExecute")
	assert.NotContains(t, acl, "S-1-5-32-545 FullControl")
	assert.NotContains(t, acl, "S-1-5-32-545 Modify")

	// a rollback restores the procy.exe that was there
	s.dl.Publish("stable", "0.99.2", map[string][]byte{"rport_windows_x86_64.zip": winZip(t, broken, "1.9.0")})
	out, _ = update()
	assert.Contains(t, winStatus(t), `"status":"rolled_back"`, out)
	assert.Equal(t, winProcy(t, procyNew), readFile(t, filepath.Join(winDir, "procy.exe")))
	assert.Equal(t, 1, machinePathCount(t))

	// a procy.exe in use doesn't block the update
	wait := exec.Command(filepath.Join(winDir, "procy.exe"), "wait")
	require.NoError(t, wait.Start())
	t.Cleanup(func() { _ = wait.Process.Kill() })
	time.Sleep(time.Second)
	s.dl.Publish("stable", "0.99.3", map[string][]byte{"rport_windows_x86_64.zip": winZip(t, newRport, "1.9.0")})
	out, err = update()
	require.NoError(t, err, out)
	assert.Contains(t, winStatus(t), `"status":"success"`, out)
	assert.Equal(t, winProcy(t, "1.9.0"), readFile(t, filepath.Join(winDir, "procy.exe")))
	assert.Equal(t, 1, machinePathCount(t))

	// uninstall.bat takes the folder and its PATH entry, and nothing else from the PATH
	require.NoError(t, wait.Process.Kill())
	_, _ = wait.Process.Wait()
	other := otherPathEntries(t)
	bat, _ := exec.Command("cmd.exe", "/c", filepath.Join(winDir, "uninstall.bat")).CombinedOutput() // deletes itself: no exit code to trust
	assert.Equal(t, 0, machinePathCount(t), string(bat))
	assert.Equal(t, other, otherPathEntries(t))
	assert.False(t, fileExists(filepath.Join(winDir, "rport.exe")), string(bat))
	assert.False(t, fileExists(`C:\null`), "uninstall.bat wrote a file called null")
}

func otherPathEntries(t *testing.T) string {
	out, err := ps(t, `$k = [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey('SYSTEM\CurrentControlSet\Control\Session Manager\Environment')
([string]$k.GetValue('Path', '', 'DoNotExpandEnvironmentNames')) -split ';' | Where-Object { $_ -and $_.TrimEnd('\') -ine '`+winDir+`' }`)
	require.NoError(t, err, out)
	return out
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
