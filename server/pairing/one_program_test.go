package pairing

import (
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Old pairing links (in mails and docs) are fetched by old tools; they get the same scripts as today.
func TestOldPairingURLs(t *testing.T) {
	oldLinux := []string{"curl/7.29.0", "Wget/1.14 (linux-gnu)", "Wget", ""}
	oldWindows := []string{"Mozilla/5.0 (Windows NT; Windows NT 6.3; en-US) WindowsPowerShell/5.1.14409.1018", windowsUA}
	for _, ua := range append(oldLinux, oldWindows...) {
		_, _, r := newTestService(Options{PublicURL: publicURL, DownloadsURL: dlURL, AllowCodeReuse: true})
		code := deposit(t, r, testDeposit).PairingCode
		wantOS := osLinux
		if strings.Contains(ua, "PowerShell") {
			wantOS = osWindows
		}
		inst := do(r, http.MethodGet, "/pairing/"+code, ua, nil, "")
		require.Equal(t, http.StatusOK, inst.Code, ua)
		want, _, err := renderInstaller(wantOS, testDeposit, scriptSettings{DownloadsURL: dlURL, PairingURL: publicURL + "/pairing"})
		require.NoError(t, err)
		assert.Equal(t, string(want), inst.Body.String(), ua)

		upd := do(r, http.MethodGet, "/pairing/update", ua, nil, "")
		require.Equal(t, http.StatusOK, upd.Code, ua)
		wantUpd, _ := renderUpdate(wantOS, scriptSettings{DownloadsURL: dlURL, PairingURL: publicURL + "/pairing"})
		assert.Equal(t, string(wantUpd), upd.Body.String(), ua)
	}
}

func TestLinuxScriptsCarryProcy(t *testing.T) {
	cfg := scriptSettings{DownloadsURL: dlURL, PairingURL: publicURL + "/pairing"}
	inst, _, err := renderInstaller(osLinux, testDeposit, cfg)
	require.NoError(t, err)
	upd, _ := renderUpdate(osLinux, cfg)
	for name, s := range map[string]string{"installer": string(inst), "update": string(upd)} {
		assert.Contains(t, s, `RPORT_PAIRING_URL="`+publicURL+`/pairing"`, name)
		assert.Contains(t, s, "write_procy_json", name)
		assert.Contains(t, s, "PROCY_DEST=${PROCY_DEST:-/usr/local/bin/procy}", name)
		sh, err := exec.LookPath("sh")
		if err != nil {
			continue
		}
		out, err := exec.Command(sh, "-n", "-c", s).CombinedOutput()
		assert.NoError(t, err, "%s parses: %s", name, out)
	}
	assert.Contains(t, string(inst), "setup_procy")
}

// procyHelpers returns the shared procy block of a Windows template.
func procyHelpers(t *testing.T, name string) string {
	t.Helper()
	s := string(mustRead(name))
	begin := strings.Index(s, "# BEGIN procy helpers")
	end := strings.Index(s, "# END procy helpers")
	require.True(t, begin >= 0 && end > begin, "%s has the procy helpers", name)
	return s[begin:end]
}

func TestWindowsProcyHelpersAreTheSame(t *testing.T) {
	assert.Equal(t, procyHelpers(t, "templates/windows/functions.ps1"), procyHelpers(t, "templates/windows/update_supervisor.ps1"))
}

func TestWindowsScriptsCarryProcy(t *testing.T) {
	cfg := scriptSettings{DownloadsURL: dlURL, PairingURL: publicURL + "/pairing"}
	inst, _, err := renderInstaller(osWindows, testDeposit, cfg)
	require.NoError(t, err)
	upd, _ := renderUpdate(osWindows, cfg)
	assert.Contains(t, string(inst), "Add-ProcyPath -Dir $installDir")
	assert.Contains(t, string(inst), "-WrittenBy 'install'")
	assert.Contains(t, string(upd), "ProcyExe = $procyExe")
	assert.Contains(t, string(upd), "Update-ProcyJsonUrl")
	assert.Contains(t, string(upd), `previous\procy.exe`)
}

// Nothing on Windows asks for or installs SSH.
func TestWindowsScriptsHaveNoSSH(t *testing.T) {
	cfg := scriptSettings{DownloadsURL: dlURL, PairingURL: publicURL + "/pairing"}
	inst, _, err := renderInstaller(osWindows, testDeposit, cfg)
	require.NoError(t, err)
	upd, _ := renderUpdate(osWindows, cfg)
	re := regexp.MustCompile(`(?i)\bssh\b|ssh\.exe|openssh|Add-WindowsCapability|sshd`)
	for name, s := range map[string][]byte{"installer": inst, "update": upd} {
		assert.Empty(t, re.FindAllString(string(s), -1), name)
	}
}

// An MSI upgrade leaves the rport service stopped; the supervisor starts it after installing, and again
// after a rollback.
func TestWindowsSupervisorStartsTheServiceAfterTheMSI(t *testing.T) {
	s := string(mustRead("templates/windows/update_supervisor.ps1"))
	install := strings.Index(s, "$installed = Install-New")
	require.Positive(t, install)
	assert.Contains(t, s[install:], "Start-Client\nif (Wait-Healthy $offset)")
	assert.Contains(t, s[install:], "Restore-Previous\n$offset = Get-LogSize\nStart-Client")
}

// "procy service update" recognizes a running supervisor by these names in the stage folder: don't rename them.
func TestSupervisorFileNames(t *testing.T) {
	cfg := scriptSettings{DownloadsURL: dlURL, PairingURL: publicURL + "/pairing"}
	linux, _ := renderUpdate(osLinux, cfg)
	windows, _ := renderUpdate(osWindows, cfg)
	assert.Contains(t, string(linux), `/bin/sh "${UPDATE_STAGE}/supervise.sh"`)
	assert.Contains(t, string(windows), "-File `\"$stage\\supervise.ps1`\"")
}
