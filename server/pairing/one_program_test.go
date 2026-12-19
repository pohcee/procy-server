package pairing

import (
	"net/http"
	"os/exec"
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
