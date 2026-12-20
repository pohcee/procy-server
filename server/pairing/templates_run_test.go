//go:build templates

// The installer and the update script, run in containers (see testbox). Run with
//
//	go test -tags templates ./server/pairing/
//
// Without docker the tests skip.
package pairing

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/pairing/testbox"
)

// Fast settings for the supervisor; the update script passes HEALTH_TIMEOUT and STABLE_SECS on, and the
// supervisor inherits HANDOVER_DELAY. DOWNLOAD_RETRY_SECS keeps a broken download short.
const runEnv = "export HEALTH_TIMEOUT=8 STABLE_SECS=1 HANDOVER_DELAY=0 DOWNLOAD_RETRY_SECS=4 TERM=dumb\n"

type env struct {
	t      *testing.T
	dl     *testbox.Downloads
	box    *testbox.Box
	pubURL string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvOn(t, "debian12")
}

func newEnvOn(t *testing.T, distro string) *env {
	t.Helper()
	if !testbox.Available() {
		t.Skip("no docker")
	}
	e := &env{t: t, dl: testbox.NewDownloads(t)}
	e.pubURL = e.dl.URL() + "/pairing"
	e.box = testbox.Start(t, testbox.Image(t, distro))
	return e
}

func (e *env) settings() scriptSettings {
	return scriptSettings{DownloadsURL: e.dl.Base(), PairingURL: e.pubURL, ConnectURLs: []string{e.dl.URL()}}
}

func (e *env) deposit() Deposit {
	return Deposit{ConnectURL: e.dl.URL(), Fingerprint: "2a:c4:79:04:80:ba:7c:60:05:e5:2c:49:6d:74:56:24", ClientID: "client1", Password: "s3cret-device-pw"}
}

// release publishes a client version on the stable channel.
func (e *env) release(version, mode string) {
	e.dl.Publish("stable", version, map[string][]byte{"rport_linux_" + testbox.Arch() + ".tar.gz": testbox.ClientArchive(e.t, version, mode)})
}

func (e *env) installer() []byte {
	b, _, err := renderInstaller(osLinux, e.deposit(), e.settings())
	require.NoError(e.t, err)
	return b
}

func (e *env) update() []byte {
	b, _ := renderUpdate(osLinux, e.settings())
	return b
}

// baselineScript returns a script as the server rendered it before these tests were added
// (testdata/baseline): what devices in the field run.
func (e *env) baselineScript(name string) []byte {
	b, err := os.ReadFile(filepath.Join("testdata", "baseline", name))
	require.NoError(e.t, err)
	d := e.deposit()
	return []byte(strings.NewReplacer(
		"@@DOWNLOADS@@", e.dl.Base(), "@@PAIRING@@", e.pubURL, "@@CONNECT@@", e.dl.URL(),
		"@@FINGERPRINT@@", d.Fingerprint, "@@CLIENTID@@", d.ClientID, "@@PASSWORD@@", d.Password,
	).Replace(string(b)))
}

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

// oldDevice installs client 0.30.3 with the installer released before these tests.
func (e *env) oldDevice() {
	e.t.Helper()
	e.release("0.30.3", "good")
	out := e.mustRunScript(e.baselineScript("rport-installer.sh"), "-x -s -r")
	require.Contains(e.t, out, "Installation of rport finished", out)
	require.True(e.t, e.running())
}

// Today's installer and update script, and this commit's, install and update a client.
func TestBaselineInstallAndUpdate(t *testing.T) {
	for name, script := range map[string]func(e *env) []byte{
		"released": func(e *env) []byte { return e.baselineScript("rport-update.sh") },
		"current":  (*env).update,
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.oldDevice()
			assert.Equal(t, "version 0.30.3", e.version("/usr/local/bin/rport"))
			conf, _ := e.box.Read("/etc/rport/rport.conf")
			assert.Contains(t, conf, `auth = "client1:s3cret-device-pw"`)
			e.release("0.31.0", "good")
			out := e.mustRunScript(script(e), "-n -m")
			assert.Equal(t, "success", e.status()["status"], out)
			assert.Equal(t, "version 0.31.0", e.version("/usr/local/bin/rport"))
			assert.True(t, e.running())
		})
	}
}

// The installer run again over a paired install keeps rport.conf: editing it a second time added
// [remote-scripts] and [remote-commands] "enabled" twice and the client didn't start any more. With -s and
// an existing /etc/sudoers.d/rport-all-cmd the installer used to stop with an error.
func TestInstallOverPairedInstallKeepsConfig(t *testing.T) {
	for _, distro := range []string{"debian12", "rocky9", "alpine"} {
		t.Run(distro, func(t *testing.T) {
			e := newEnvOn(t, distro)
			e.oldDevice()
			files := []string{"/etc/rport/rport.conf", "/etc/sudoers.d/rport-all-cmd", "/etc/sudoers.d/rport-update-status"}
			before := e.box.Snapshot(files...)
			e.release("0.31.0", "good")
			out := e.mustRunScript(e.installer(), "-f -x -s -r")
			assert.Contains(t, out, "/etc/rport/rport.conf exists and is kept, with its credentials.")
			assert.Contains(t, out, "Installation of rport finished")
			assert.Equal(t, before, e.box.Snapshot(files...))
			e.box.MustRun("service rport restart")
			assert.True(t, e.running(), "the client starts with the kept config")
			assert.Equal(t, "version 0.31.0", e.version("/usr/local/bin/rport"))
		})
	}
}

// busybox cp (Alpine) gives a file it overwrites to root: the rollback restored rport.conf as root:root, the
// rport user couldn't read it and the previous client didn't start again (rollback_failed).
func TestRollbackKeepsConfigOwner(t *testing.T) {
	for _, distro := range []string{"debian12", "rocky9", "alpine"} {
		t.Run(distro, func(t *testing.T) {
			e := newEnvOn(t, distro)
			e.oldDevice()
			before := e.box.Snapshot("/etc/rport/rport.conf")
			e.release("0.31.0", "noconnect")
			out, code := e.runScript(e.update(), "-n -m")
			assert.Equal(t, 1, code, out)
			assert.Equal(t, "rolled_back", e.status()["status"], out)
			assert.Equal(t, before, e.box.Snapshot("/etc/rport/rport.conf"))
			assert.Equal(t, "version 0.30.3", e.version("/usr/local/bin/rport"))
			assert.True(t, e.running())
		})
	}
}

// The installer took Ubuntu 24.04 (and Debian 13) for systems without deb support and refused a .deb URL.
func TestInstallDebOnUbuntu2404(t *testing.T) {
	e := newEnvOn(t, "ubuntu2404")
	e.box.Put(testbox.FakeClient(t, "0.31.0", "good"), "/root/pkg/usr/bin/rport", 0o755)
	e.box.Put(testbox.ExampleConf(t), "/root/pkg/etc/rport/rport.conf", 0o644)
	e.box.Put([]byte("Package: rport\nVersion: 0.31.0\nArchitecture: all\nMaintainer: test <test@example.com>\nDescription: test\n"), "/root/pkg/DEBIAN/control", 0o644)
	e.box.MustRun("dpkg-deb --build /root/pkg /root/rport.deb >/dev/null")
	deb, ok := e.box.Read("/root/rport.deb")
	require.True(t, ok)
	name := "pkg/rport_0.31.0_linux_" + testbox.Arch() + ".deb"
	e.dl.Put(name, []byte(deb))
	e.release("0.31.0", "good")
	out := e.mustRunScript(e.installer(), "-x -s -r -z "+e.dl.Base()+"/"+name)
	assert.Contains(t, out, "Installing debian package", out)
	assert.Contains(t, e.box.Exec("dpkg -s rport"), "Version: 0.31.0")
}
