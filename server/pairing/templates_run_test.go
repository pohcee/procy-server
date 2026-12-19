//go:build templates

// The installer and the update script, run in a Debian container (see testbox). Run with
//
//	go test -tags templates ./server/pairing/
//
// Without docker the tests skip. test_one_program.yml runs them on every pull request that touches the
// scripts.
package pairing

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/pairing/testbox"
)

// Fast settings for the supervisor; the update script passes HEALTH_TIMEOUT and STABLE_SECS on, and the
// supervisor inherits HANDOVER_DELAY. DOWNLOAD_RETRY_SECS keeps a broken download short.
const runEnv = "export HEALTH_TIMEOUT=8 STABLE_SECS=1 HANDOVER_DELAY=0 DOWNLOAD_RETRY_SECS=4 TERM=dumb\n"

// The files of a device the new scripts must leave as they are.
var deviceFiles = []string{
	"/etc/rport/rport.conf", "/etc/sudoers.d/rport-all-cmd", "/etc/sudoers.d/rport-update-status",
	"/var/lib/rport/client_attributes.json", "/etc/systemd/system/rport.service",
}

type env struct {
	t      *testing.T
	dl     *testbox.Downloads
	box    *testbox.Box
	pubURL string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	if !testbox.Available() {
		t.Skip("no docker")
	}
	e := &env{t: t, dl: testbox.NewDownloads(t)}
	e.pubURL = e.dl.URL() + "/pairing"
	e.box = testbox.Start(t, testbox.Image(t, "debian12"))
	return e
}

func (e *env) settings() scriptSettings {
	return scriptSettings{DownloadsURL: e.dl.Base(), PairingURL: e.pubURL, ConnectURLs: []string{e.dl.URL()}}
}

func (e *env) deposit() Deposit {
	return Deposit{ConnectURL: e.dl.URL(), Fingerprint: "2a:c4:79:04:80:ba:7c:60:05:e5:2c:49:6d:74:56:24", ClientID: "client1", Password: "s3cret-device-pw"}
}

// release publishes a client version on the stable channel.
func (e *env) release(version, mode, procyVersion string) []byte {
	a := testbox.ClientArchive(e.t, version, mode, procyVersion)
	e.dl.Publish("stable", version, map[string][]byte{"rport_linux_" + testbox.Arch() + ".tar.gz": a})
	return a
}

// installer and update return the scripts of this commit.
func (e *env) installer() []byte {
	b, _, err := renderInstaller(osLinux, e.deposit(), e.settings())
	require.NoError(e.t, err)
	return b
}

func (e *env) update() []byte {
	b, _ := renderUpdate(osLinux, e.settings())
	return b
}

// baselineScript returns a script as the server released before this step rendered it.
func (e *env) baselineScript(name string) []byte {
	b, err := os.ReadFile(filepath.Join("testdata", "baseline", name))
	require.NoError(e.t, err)
	d := e.deposit()
	return []byte(strings.NewReplacer(
		"@@DOWNLOADS@@", e.dl.Base(), "@@PAIRING@@", e.pubURL, "@@CONNECT@@", e.dl.URL(),
		"@@FINGERPRINT@@", d.Fingerprint, "@@CLIENTID@@", d.ClientID, "@@PASSWORD@@", d.Password,
	).Replace(string(b)))
}

// runScript copies a script into the box and runs it with sh and the flags.
func (e *env) runScript(script []byte, flags string) (string, int) {
	e.t.Helper()
	e.box.Put(script, "/root/script.sh", 0o700)
	return e.box.Run(runEnv + "cd /root && sh /root/script.sh " + flags)
}

func (e *env) mustRunScript(script []byte, flags string) string {
	e.t.Helper()
	out, code := e.runScript(script, flags)
	require.Equal(e.t, 0, code, out)
	return out
}

func (e *env) status() map[string]string {
	e.t.Helper()
	s, ok := e.box.Read("/var/lib/rport-update/status.json")
	require.True(e.t, ok, "no status.json")
	m := map[string]string{}
	require.NoError(e.t, json.Unmarshal([]byte(s), &m), s)
	return m
}

func (e *env) version(bin string) string {
	return strings.TrimSpace(e.box.Exec(bin + " --version"))
}

func (e *env) running() bool {
	return strings.TrimSpace(e.box.Exec("service rport status && echo yes")) == "yes"
}

func (e *env) procyJSON() (procyJSONFile, bool) {
	e.t.Helper()
	s, ok := e.box.Read("/etc/rport/procy.json")
	if !ok {
		return procyJSONFile{}, false
	}
	var p procyJSONFile
	require.NoError(e.t, json.Unmarshal([]byte(s), &p), s)
	return p, true
}

type procyJSONFile struct {
	V           int    `json:"v"`
	PairingURL  string `json:"pairing_url"`
	ProcyBin    string `json:"procy_bin"`
	ProcySHA256 string `json:"procy_sha256"`
	WrittenBy   string `json:"written_by"`
}

// oldDevice installs a device with the installer released before this step and client 0.30.3 without procy.
func (e *env) oldDevice() {
	e.t.Helper()
	e.release("0.30.3", "good", "")
	out := e.mustRunScript(e.baselineScript("rport-installer.sh"), "-x -s -r")
	require.Contains(e.t, out, "Installation of rport finished", out)
	require.True(e.t, e.running())
}

var secretRe = regexp.MustCompile(`s3cret-device-pw`)

// The baseline later tasks keep green: today's installer and update script.
func TestBaselineInstallAndUpdate(t *testing.T) {
	e := newEnv(t)
	e.oldDevice()
	assert.Equal(t, "version 0.30.3", e.version("/usr/local/bin/rport"))
	conf, _ := e.box.Read("/etc/rport/rport.conf")
	assert.Contains(t, conf, `auth = "client1:s3cret-device-pw"`)
	assert.Contains(t, conf, `server = "`+e.dl.URL()+`"`)
	compareInstallerFixture(t, conf, e.dl.URL())

	e.release("0.31.0", "good", "")
	out := e.mustRunScript(e.baselineScript("rport-update.sh"), "-n -m")
	assert.Equal(t, "success", e.status()["status"], out)
	assert.Equal(t, "version 0.31.0", e.version("/usr/local/bin/rport"))
	assert.True(t, e.running())
}

// compareInstallerFixture checks the config against share/switches' fixture of what the Linux installer
// writes, when that fixture is there (stream P adds it); the credentials and addresses are left out.
func compareInstallerFixture(t *testing.T, conf, server string) {
	t.Helper()
	fixture, err := os.ReadFile(filepath.Join("..", "..", "share", "switches", "testdata", "installer-linux.conf"))
	if err != nil {
		t.Logf("no share/switches/testdata/installer-linux.conf yet; not compared")
		return
	}
	norm := func(s string) string {
		s = regexp.MustCompile(`(?m)^(\s*)(auth|server|fingerprint|id|name|#name)\s*=.*$`).ReplaceAllString(s, "$1$2 = X")
		return strings.ReplaceAll(s, server, "X")
	}
	assert.Equal(t, norm(string(fixture)), norm(conf), "the installer's rport.conf matches share/switches/testdata/installer-linux.conf")
}

var _ = fmt.Sprintf
