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
func (e *env) release(version, mode, procyVersion string) {
	a := testbox.ClientArchive(e.t, version, mode, procyVersion)
	e.dl.Publish("stable", version, map[string][]byte{"rport_linux_" + testbox.Arch() + ".tar.gz": a})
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
	require.Regexp(e.t, "Installation of (rport|the Procy client) finished", out)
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

	e.release("0.31.0", "good", "")
	out := e.mustRunScript(e.baselineScript("rport-update.sh"), "-n -m")
	assert.Equal(t, "success", e.status()["status"], out)
	assert.Equal(t, "version 0.31.0", e.version("/usr/local/bin/rport"))
	assert.True(t, e.running())
}

// The rport.conf that the Linux installer writes is share/switches' fixture of it, with the same flags: the
// released installer and this commit's. procy-cli reads a device's switches as share/switches does, so a
// difference in remote-commands, remote-scripts or file-reception must fail here.
func TestInstallerWritesTheSwitchesFixtures(t *testing.T) {
	for _, c := range []struct{ flags, fixture, fileReception string }{
		{"", "installer-linux.conf", "false"},
		{"-x -r", "installer-linux-xr.conf", "true"},
	} {
		for _, installer := range []string{"released", "new"} {
			t.Run(installer+" "+c.fixture, func(t *testing.T) {
				e := newEnv(t)
				// With a machine-id, as on a real computer, the installer leaves the example's #id alone.
				e.box.Put([]byte("0123456789abcdef0123456789abcdef\n"), "/etc/machine-id", 0o444)
				e.release("0.30.3", "good", "")
				script := e.installer()
				if installer == "released" {
					script = e.baselineScript("rport-installer.sh")
				}
				e.mustRunScript(script, c.flags)
				conf, ok := e.box.Read("/etc/rport/rport.conf")
				require.True(t, ok, "no rport.conf")
				if installer == "released" {
					conf = e.releasedInstallerConf(conf)
				}
				compareInstallerFixture(t, c.fixture, withFileReception(t, conf, c.fileReception))
			})
		}
	}
}

var (
	// The deposit's values and the host's name.
	confValueRe = regexp.MustCompile(`(?m)^(  (?:server|fingerprint|auth|#name) = ).*$`)
	// What the installer adds for the host's network interfaces and the interpreters it finds.
	confHostRe = regexp.MustCompile(`(?m)^  (?:net_(?:lan|wan) = \['[^']+' , '1000' \]|(?:bash|zsh|ksh|csh|python3|python2|perl|pwsh|fish) = "/[^"]*")\n`)
)

// releasedInstallerConf undoes what the released installer did wrong and this commit's doesn't: it also wrote the
// server's URL into the comments of the example that name a setting ending in "server", such as
// "#accept_from_server = true".
func (e *env) releasedInstallerConf(conf string) string {
	e.t.Helper()
	example, err := os.ReadFile(filepath.Join("..", "..", "rport.example.conf"))
	require.NoError(e.t, err)
	setting := regexp.MustCompile("server = .*")
	n := 0
	for _, line := range strings.Split(string(example), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") || !strings.Contains(line, "from_server = ") {
			continue
		}
		wrong := "\n" + setting.ReplaceAllString(line, `server = "`+e.dl.URL()+`"`) + "\n"
		require.Equal(e.t, 1, strings.Count(conf, wrong), line)
		conf = strings.Replace(conf, wrong, "\n"+line+"\n", 1)
		n++
	}
	require.NotZero(e.t, n)
	return conf
}

// withFileReception sets the one line in which the Linux installer is known to differ from the fixtures: it
// ignores -r (docs: install-and-run-a-client), never writes [file-reception] enabled, and the client's default
// is on. Only the update script writes it. When the installer does too, this fails: then compare directly.
func withFileReception(t *testing.T, conf, enabled string) string {
	t.Helper()
	const unset = "[file-reception]\n  ## Receive files pushed by the server, enabled by default\n  # enabled = true\n"
	require.Equal(t, 1, strings.Count(conf, unset), "the installer writes file-reception now: compare it with the fixture")
	return strings.Replace(conf, unset, strings.Replace(unset, "# enabled = true", "enabled = "+enabled, 1), 1)
}

// compareInstallerFixture checks a config against a fixture of share/switches, without what depends on the
// deposit and the host. Everything else must be equal, line by line.
func compareInstallerFixture(t *testing.T, name, conf string) {
	t.Helper()
	fixture, err := os.ReadFile(filepath.Join("..", "..", "share", "switches", "testdata", name))
	require.NoError(t, err, "share/switches' fixture is missing")
	norm := func(s string) string {
		return confHostRe.ReplaceAllString(confValueRe.ReplaceAllString(s, "${1}X"), "")
	}
	assert.Equal(t, norm(string(fixture)), norm(conf), "the installer's rport.conf is share/switches/testdata/"+name)
}

const procyDest = "/usr/local/bin/procy"

// newDevice installs a device with this commit's installer and a release that carries procy 1.8.0.
func (e *env) newDevice(flags string) string {
	e.t.Helper()
	e.release("0.31.0", "good", "1.8.0")
	out := e.mustRunScript(e.installer(), flags)
	require.Regexp(e.t, "Installation of (rport|the Procy client) finished", out)
	return out
}

func TestInstallPlacesProcy(t *testing.T) {
	e := newEnv(t)
	e.newDevice("-x -s -r")
	assert.True(t, e.running())
	assert.Equal(t, "/usr/local/bin/procy root:root 755 "+testbox.SHA256(testbox.FakeProcy("1.8.0")), strings.TrimSpace(e.box.Snapshot(procyDest)))
	p, ok := e.procyJSON()
	require.True(t, ok, "procy.json written")
	assert.Equal(t, procyJSONFile{V: 1, PairingURL: e.pubURL, ProcyBin: procyDest, ProcySHA256: testbox.SHA256(testbox.FakeProcy("1.8.0")), WrittenBy: "install"}, p)
	assert.Contains(t, e.box.Snapshot("/etc/rport/procy.json"), "root:root 644")
	raw, _ := e.box.Read("/etc/rport/procy.json")
	assert.NotRegexp(t, secretRe, raw, "procy.json holds no credential")
}

func TestInstallWithoutProcyInArchive(t *testing.T) {
	e := newEnv(t)
	e.release("0.31.0", "good", "")
	out := e.mustRunScript(e.installer(), "-x -s -r")
	assert.Regexp(t, "Installation of (rport|the Procy client) finished", out)
	assert.True(t, e.running())
	assert.False(t, e.box.Exists(procyDest))
	p, ok := e.procyJSON()
	require.True(t, ok)
	assert.Equal(t, "", p.ProcyBin)
	assert.Equal(t, "", p.ProcySHA256)
	assert.Equal(t, e.pubURL, p.PairingURL)
}

func TestInstallLeavesForeignProcy(t *testing.T) {
	for name, setup := range map[string]string{
		"link":  "mkdir -p /opt/cli && printf '#!/bin/bash\\necho bash procy\\n' >/opt/cli/procy.sh && chmod 755 /opt/cli/procy.sh && ln -s /opt/cli/procy.sh " + procyDest,
		"other": "printf '#!/bin/sh\\necho another program\\n' >" + procyDest + " && chmod 755 " + procyDest,
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.box.MustRun(setup)
			before := e.box.Snapshot(procyDest)
			out := e.newDevice("-x -s -r")
			assert.Contains(t, out, procyDest+" is another program; not replaced. The Procy client is installed.")
			assert.Equal(t, before, e.box.Snapshot(procyDest))
			assert.True(t, e.running())
			p, ok := e.procyJSON()
			require.True(t, ok)
			assert.Equal(t, "", p.ProcyBin)
		})
	}
}

func TestInstallOutputHasNoPersonSession(t *testing.T) {
	e := newEnv(t)
	e.newDevice("-x -s -r")
	assert.Equal(t, "", strings.TrimSpace(e.box.Exec("find / -xdev -path '*/.config/procy*' 2>/dev/null")))
}

// The new installer changes nothing but the two new files, compared with today's on the same input.
func TestInstallUnchangedOtherwise(t *testing.T) {
	old := newEnv(t)
	old.release("0.31.0", "good", "1.8.0")
	old.mustRunScript(old.baselineScript("rport-installer.sh"), "-x -s -r")
	cur := newEnv(t)
	cur.release("0.31.0", "good", "1.8.0")
	cur.mustRunScript(cur.installer(), "-x -s -r")

	norm := func(e *env, s string) string { return strings.ReplaceAll(s, e.dl.URL(), "URL") }
	// rport.conf holds the address of the test's server: compared below without it
	files := append([]string{"/usr/local/bin/rport", "/etc/init.d/rport"}, deviceFiles[1:]...)
	assert.Equal(t, norm(old, old.box.Snapshot(files...)), norm(cur, cur.box.Snapshot(files...)))
	confOld, _ := old.box.Read("/etc/rport/rport.conf")
	confOld = old.releasedInstallerConf(confOld)
	confCur, _ := cur.box.Read("/etc/rport/rport.conf")
	// The containers share the host's network: another container starting between the two installs changes the id
	// (a hash of the MAC addresses) and the monitored interfaces.
	fromNetwork := regexp.MustCompile(`(?m)^(\s*)(id|net_wan|net_lan) = .*$`)
	assert.Equal(t, fromNetwork.ReplaceAllString(norm(old, confOld), "$1$2 = X"), fromNetwork.ReplaceAllString(norm(cur, confCur), "$1$2 = X"))
	for _, cmd := range []string{"stat -c '%U:%G %a' /etc/rport/rport.conf", "grep '^rport:' /etc/passwd", "grep '^rport:' /etc/group", "ls -la /var/lib/rport /var/log/rport | sed 1d | awk '{print $1, $3, $4, $NF}'"} {
		// The account's description names the client by its new name; everything else is the same.
		want := strings.ReplaceAll(old.box.Exec(cmd), "System user for rport client", "System user for Procy client")
		assert.Equal(t, want, cur.box.Exec(cmd), cmd)
	}
	assert.False(t, old.box.Exists(procyDest))
	assert.True(t, cur.box.Exists(procyDest))
}

func TestUninstallRemovesOurProcyOnly(t *testing.T) {
	e := newEnv(t)
	e.newDevice("-x -s -r")
	e.mustRunScript(e.installer(), "-u")
	assert.False(t, e.box.Exists(procyDest))
	assert.False(t, e.box.Exists("/etc/rport"))

	e.box.MustRun("printf '#!/bin/sh\\n' >" + procyDest)
	e.newDevice("-x -s -r")
	e.mustRunScript(e.installer(), "-u")
	assert.True(t, e.box.Exists(procyDest), "someone else's procy stays")
}

func (e *env) procyBytes() string {
	s, _ := e.box.Read(procyDest)
	return s
}

func (e *env) sudoersAndUser() string {
	return e.box.Snapshot("/etc/sudoers.d/rport-all-cmd", "/etc/sudoers.d/rport-update-status", "/var/lib/rport/client_attributes.json") +
		e.box.Exec("grep '^rport:' /etc/passwd /etc/group; stat -c '%U:%G %a' /etc/rport/rport.conf")
}

func TestUpdateOldDeviceGetsProcy(t *testing.T) {
	e := newEnv(t)
	e.oldDevice()
	before := e.sudoersAndUser()
	e.release("0.31.0", "good", "1.8.0")
	out := e.mustRunScript(e.update(), "-n -m")
	st := e.status()
	assert.Equal(t, "success", st["status"], out)
	assert.Equal(t, "updated 0.30.3 to 0.31.0 (procy 1.8.0); the client is connected", st["message"])
	assert.Equal(t, "version 0.31.0", e.version("/usr/local/bin/rport"))
	assert.Equal(t, string(testbox.FakeProcy("1.8.0")), e.procyBytes())
	assert.Contains(t, e.box.Snapshot(procyDest), "root:root 755")
	p, ok := e.procyJSON()
	require.True(t, ok)
	assert.Equal(t, procyJSONFile{V: 1, PairingURL: e.pubURL, ProcyBin: procyDest, ProcySHA256: testbox.SHA256(testbox.FakeProcy("1.8.0")), WrittenBy: "update"}, p)
	assert.Equal(t, before, e.sudoersAndUser(), "sudoers, user and the config's owner unchanged")
	assert.True(t, e.running())
}

// What the new update script changes in rport.conf is what today's changes.
func TestUpdateConfigAsToday(t *testing.T) {
	old := newEnv(t)
	old.oldDevice()
	old.release("0.31.0", "good", "1.8.0")
	old.mustRunScript(old.baselineScript("rport-update.sh"), "-n -m")
	cur := newEnv(t)
	cur.oldDevice()
	cur.release("0.31.0", "good", "1.8.0")
	cur.mustRunScript(cur.update(), "-n -m")
	confOld, _ := old.box.Read("/etc/rport/rport.conf")
	confCur, _ := cur.box.Read("/etc/rport/rport.conf")
	assert.Equal(t, strings.ReplaceAll(confOld, old.dl.URL(), "URL"), strings.ReplaceAll(confCur, cur.dl.URL(), "URL"))
}

func TestUpdateRollbackRemovesNewProcy(t *testing.T) {
	e := newEnv(t)
	e.oldDevice()
	e.release("0.31.0", "noconnect", "1.8.0")
	out, code := e.runScript(e.update(), "-n -m")
	assert.Equal(t, 1, code, out)
	assert.Equal(t, "rolled_back", e.status()["status"], out)
	assert.Equal(t, "version 0.30.3", e.version("/usr/local/bin/rport"))
	assert.False(t, e.box.Exists(procyDest), "procy wasn't there before")
	_, ok := e.procyJSON()
	assert.False(t, ok, "no procy.json after a rollback")
	assert.True(t, e.running())
}

func TestUpdateRollbackRestoresProcy(t *testing.T) {
	e := newEnv(t)
	e.newDevice("-x -s -r")
	pjBefore, _ := e.box.Read("/etc/rport/procy.json")
	e.release("0.32.0", "nostart", "1.9.0")
	out, code := e.runScript(e.update(), "-n -m")
	assert.Equal(t, 1, code, out)
	st := e.status()
	assert.Equal(t, "rolled_back", st["status"], out)
	assert.Contains(t, st["message"], "0.32.0")
	assert.Equal(t, string(testbox.FakeProcy("1.8.0")), e.procyBytes())
	pjAfter, _ := e.box.Read("/etc/rport/procy.json")
	assert.Equal(t, pjBefore, pjAfter)
	upd, _ := e.box.Read("/var/lib/rport-update/update.log")
	assert.Contains(t, upd, "0.31.0 to 0.32.0 (procy 1.8.0 to 1.9.0)")
	assert.NotContains(t, upd, "procy installed", "procy is installed only after the client is healthy")
}

func TestUpdateArchiveWithoutProcy(t *testing.T) {
	e := newEnv(t)
	e.newDevice("-x -s -r")
	e.box.Put(testbox.ClientArchive(t, "0.32.0", "good", ""), "/root/rport_0.32.0_linux_"+testbox.Arch()+".tar.gz", 0o644)
	out := e.mustRunScript(e.update(), "-n -m -z /root/rport_0.32.0_linux_"+testbox.Arch()+".tar.gz")
	assert.Equal(t, "success", e.status()["status"], out)
	assert.Equal(t, "version 0.32.0", e.version("/usr/local/bin/rport"))
	assert.Equal(t, string(testbox.FakeProcy("1.8.0")), e.procyBytes(), "procy untouched")
	p, _ := e.procyJSON()
	assert.Equal(t, procyDest, p.ProcyBin)
}

func TestUpdateForeignProcy(t *testing.T) {
	e := newEnv(t)
	e.oldDevice()
	e.box.MustRun("ln -s /bin/true " + procyDest)
	before := e.box.Snapshot(procyDest)
	e.release("0.31.0", "good", "1.8.0")
	out := e.mustRunScript(e.update(), "-n -m")
	assert.Contains(t, out, procyDest+" is another program; not replaced.")
	assert.Equal(t, "success", e.status()["status"], out)
	assert.Equal(t, before, e.box.Snapshot(procyDest))
	p, _ := e.procyJSON()
	assert.Equal(t, "", p.ProcyBin)
}

func TestUpdateReadOnlyProcyPlace(t *testing.T) {
	e := newEnv(t)
	e.oldDevice()
	e.box.MustRun("touch /blocked")
	e.release("0.31.0", "good", "1.8.0")
	e.box.Put(e.update(), "/root/update.sh", 0o700)
	out, code := e.box.Run(runEnv + "cd /root && PROCY_DEST=/blocked/procy sh /root/update.sh -n -m")
	require.Equal(t, 0, code, out)
	assert.Equal(t, "success", e.status()["status"], out)
	assert.Equal(t, "version 0.31.0", e.version("/usr/local/bin/rport"))
	upd, _ := e.box.Read("/var/lib/rport-update/update.log")
	assert.Contains(t, upd, "procy could not be written")
}

const packageProcy = "/usr/bin/procy"

// deb builds an rport package in the box, with procy unless procyVersion is "", and returns its path.
func (e *env) deb(version, mode, procyVersion string) string {
	e.t.Helper()
	dir := "/root/pkg-" + version
	e.box.Put(testbox.FakeClient(e.t, version, mode), dir+"/usr/bin/rport", 0o755)
	if procyVersion != "" {
		e.box.Put(testbox.FakeProcy(procyVersion), dir+packageProcy, 0o755)
	}
	e.box.Put([]byte("Package: rport\nVersion: "+version+"\nArchitecture: all\nMaintainer: test <test@example.com>\nDescription: test\n"), dir+"/DEBIAN/control", 0o644)
	file := "/root/rport_" + version + "_linux_" + testbox.Arch() + ".deb"
	e.box.MustRun("dpkg-deb --build " + dir + " " + file)
	return file
}

// debDevice is a device whose client, and procy unless procyVersion is "", came with a deb.
func (e *env) debDevice(version, procyVersion string) {
	e.t.Helper()
	e.oldDevice()
	out := e.mustRunScript(e.update(), "-n -m -z "+e.deb(version, "good", procyVersion))
	require.Equal(e.t, "success", e.status()["status"], out)
	e.box.MustRun("rm /usr/local/bin/rport") // the one from before the package
}

// A deb update: the package brings /usr/bin/procy; the supervisor doesn't copy procy itself. Ours from before,
// at /usr/local/bin, would hide the package's in the PATH and never be updated: it goes.
func TestUpdateDebKind(t *testing.T) {
	e := newEnv(t)
	e.newDevice("-x -s -r")
	out := e.mustRunScript(e.update(), "-n -m -z "+e.deb("0.32.0", "good", "1.9.0"))
	assert.Equal(t, "success", e.status()["status"], out)
	assert.False(t, e.box.Exists(procyDest), "one procy, the package's")
	p, _ := e.procyJSON()
	assert.Equal(t, packageProcy, p.ProcyBin)
	assert.Equal(t, testbox.SHA256(testbox.FakeProcy("1.9.0")), p.ProcySHA256)
}

// A deb without procy leaves ours at /usr/local/bin and its record, and someone else's beside it.
func TestUpdateDebWithoutProcy(t *testing.T) {
	e := newEnv(t)
	e.newDevice("-x -s -r")
	e.box.MustRun("ln -s /bin/true " + packageProcy)
	out := e.mustRunScript(e.update(), "-n -m -z "+e.deb("0.32.0", "good", ""))
	assert.Equal(t, "success", e.status()["status"], out)
	assert.Equal(t, string(testbox.FakeProcy("1.8.0")), e.procyBytes())
	p, _ := e.procyJSON()
	assert.Equal(t, procyDest, p.ProcyBin)
}

// Client update on a device with the deb replaces the package's rport and holds the package, so it has to
// update the package's procy too: nothing else would.
func TestClientUpdateUpdatesThePackagesProcy(t *testing.T) {
	e := newEnv(t)
	e.debDevice("0.31.0", "1.8.0")
	e.release("0.32.0", "good", "1.9.0")
	out := e.mustRunScript(e.update(), "-n -m")
	assert.Equal(t, "updated 0.31.0 to 0.32.0 (procy 1.8.0 to 1.9.0); the client is connected", e.status()["message"], out)
	want := testbox.SHA256(testbox.FakeProcy("1.9.0"))
	assert.Equal(t, packageProcy+" root:root 755 "+want, strings.TrimSpace(e.box.Snapshot(packageProcy)))
	assert.False(t, e.box.Exists(procyDest))
	p, _ := e.procyJSON()
	assert.Equal(t, packageProcy, p.ProcyBin)
	assert.Equal(t, want, p.ProcySHA256)
}

// The same with an rpm (a stand-in for rpm: only the question who owns the file differs).
func TestClientUpdateUpdatesTheRPMsProcy(t *testing.T) {
	e := newEnvOn(t, "rocky9")
	e.oldDevice()
	e.box.Put([]byte("#!/bin/sh\n[ \"$*\" = '-ql rport' ] && echo "+packageProcy+"\n"), "/usr/local/sbin/rpm", 0o755)
	e.box.Put(testbox.FakeProcy("1.8.0"), packageProcy, 0o755)
	e.release("0.31.0", "good", "1.9.0")
	out := e.mustRunScript(e.update(), "-n -m")
	assert.Equal(t, "success", e.status()["status"], out)
	assert.Contains(t, e.box.Snapshot(packageProcy), testbox.SHA256(testbox.FakeProcy("1.9.0")))
	assert.False(t, e.box.Exists(procyDest))
}

// A deb whose client doesn't connect: procy is again what it was, or not there.
func TestUpdateDebRollback(t *testing.T) {
	for name, before := range map[string]string{"with procy before": "1.8.0", "without": ""} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.debDevice("0.31.0", before)
			had := e.box.Snapshot(packageProcy)
			out, code := e.runScript(e.update(), "-n -m -z "+e.deb("0.32.0", "noconnect", "1.9.0"))
			assert.Equal(t, 1, code, out)
			assert.Equal(t, "rolled_back", e.status()["status"], out)
			assert.Equal(t, "version 0.31.0", e.version("/usr/bin/rport"))
			assert.True(t, e.running())
			assert.Equal(t, before != "", e.box.Exists(packageProcy))
			assert.Equal(t, had, e.box.Snapshot(packageProcy))
		})
	}
}

// An update interrupted (a reboot) after procy was put in place and before procy.json was written: the
// next update knows it as ours.
func TestUpdateAfterAnInterruptedOne(t *testing.T) {
	e := newEnv(t)
	e.newDevice("-x -s -r")
	e.box.Put(testbox.FakeProcy("1.9.0"), "/var/lib/rport-update/new/procy", 0o755)
	e.box.Put(testbox.FakeProcy("1.9.0"), procyDest, 0o755)
	e.box.Put([]byte(`{"status": "running"}`), "/var/lib/rport-update/status.json", 0o644)
	e.mustRunScript(e.update(), "-n -m") // nothing to do: the record is put right
	p, _ := e.procyJSON()
	assert.Equal(t, testbox.SHA256(testbox.FakeProcy("1.9.0")), p.ProcySHA256)

	// the same without that run in between
	e.box.Put(testbox.FakeProcy("1.9.1"), "/var/lib/rport-update/new/procy", 0o755)
	e.box.Put(testbox.FakeProcy("1.9.1"), procyDest, 0o755)
	e.release("0.33.0", "good", "1.10.0")
	out := e.mustRunScript(e.update(), "-n -m")
	assert.NotContains(t, out, "another program")
	assert.Equal(t, string(testbox.FakeProcy("1.10.0")), e.procyBytes(), out)
	p, _ = e.procyJSON()
	assert.Equal(t, testbox.SHA256(testbox.FakeProcy("1.10.0")), p.ProcySHA256)
}

func TestSwitchServerUnchanged(t *testing.T) {
	e := newEnv(t)
	e.newDevice("-x -s -r")
	before := e.box.Snapshot(procyDest)
	out := e.mustRunScript(e.update(), "-S")
	assert.Equal(t, "success", e.status()["status"], out)
	assert.Contains(t, e.status()["message"], "server to "+e.dl.URL())
	assert.Equal(t, before, e.box.Snapshot(procyDest))
	assert.Equal(t, "version 0.31.0", e.version("/usr/local/bin/rport"))
}

func TestNothingToDo(t *testing.T) {
	e := newEnv(t)
	e.newDevice("-x -s -r")
	files := append([]string{procyDest, "/usr/local/bin/rport"}, deviceFiles...)
	before := e.box.Snapshot(files...)
	out := e.mustRunScript(e.update(), "-n -m")
	assert.Contains(t, out, "Nothing to do. The Procy client is on the latest version 0.31.0.")
	assert.Equal(t, before, e.box.Snapshot(files...))
	assert.False(t, e.box.Exists("/var/lib/rport-update/status.json"))
}

// An old self-hosted server serving new archives: today's update script ignores procy.
func TestOldScriptNewArchive(t *testing.T) {
	e := newEnv(t)
	e.oldDevice()
	e.release("0.31.0", "good", "1.8.0")
	out := e.mustRunScript(e.baselineScript("rport-update.sh"), "-n -m")
	assert.Equal(t, "success", e.status()["status"], out)
	assert.Equal(t, "version 0.31.0", e.version("/usr/local/bin/rport"))
	assert.False(t, e.box.Exists(procyDest))
	// and today's installer with a new archive
	e2 := newEnv(t)
	e2.release("0.31.0", "good", "1.8.0")
	out = e2.mustRunScript(e2.baselineScript("rport-installer.sh"), "-x -s -r")
	assert.Regexp(t, "Installation of (rport|the Procy client) finished", out)
	assert.True(t, e2.running())
}

// I5: a device installed before this step learns its pairing URL from its first update.
func TestNothingToDoWritesProcyJSONForOldDevice(t *testing.T) {
	e := newEnv(t)
	e.oldDevice()
	files := append([]string{procyDest, "/usr/local/bin/rport"}, deviceFiles...)
	before := e.box.Snapshot(files...)
	out := e.mustRunScript(e.update(), "-n -m")
	assert.Contains(t, out, "Nothing to do.")
	p, ok := e.procyJSON()
	require.True(t, ok, out)
	assert.Equal(t, procyJSONFile{V: 1, PairingURL: e.pubURL, WrittenBy: "update"}, p)
	assert.Equal(t, before, e.box.Snapshot(files...), "nothing else changes")
}

func TestNothingToDoKeepsACurrentProcyJSON(t *testing.T) {
	e := newEnv(t)
	e.newDevice("-x -s -r")
	before := e.box.Snapshot("/etc/rport/procy.json")
	e.mustRunScript(e.update(), "-n -m")
	assert.Equal(t, before, e.box.Snapshot("/etc/rport/procy.json"))
}

func TestProcyJSONReplacedOnlyAfterSuccess(t *testing.T) {
	e := newEnv(t)
	e.newDevice("-x -s -r")
	e.box.MustRun(`sed -i 's|"pairing_url":"[^"]*"|"pairing_url":"https://other.example.com/pairing"|' /etc/rport/procy.json`)
	e.release("0.32.0", "noconnect", "1.9.0")
	_, code := e.runScript(e.update(), "-n -m")
	assert.Equal(t, 1, code)
	p, _ := e.procyJSON()
	assert.Equal(t, "https://other.example.com/pairing", p.PairingURL, "unchanged after a rollback")

	e.release("0.32.0", "good", "1.9.0")
	out := e.mustRunScript(e.update(), "-n -m")
	assert.Equal(t, "success", e.status()["status"], out)
	p, _ = e.procyJSON()
	assert.Equal(t, e.pubURL, p.PairingURL)
	assert.Equal(t, testbox.SHA256(testbox.FakeProcy("1.9.0")), p.ProcySHA256)
}

func TestSwitchServerWritesURLOnlyAfterSuccess(t *testing.T) {
	e := newEnv(t)
	e.newDevice("-x -s -r")
	e.box.MustRun(`sed -i 's|"pairing_url":"[^"]*"|"pairing_url":"https://other.example.com/pairing"|' /etc/rport/procy.json`)
	// a client that doesn't reconnect: the switch fails
	e.box.MustRun("service rport stop")
	e.box.Put(testbox.FakeClient(t, "0.31.0", "noconnect"), "/usr/local/bin/rport", 0o755)
	e.box.MustRun("service rport start")
	_, code := e.runScript(e.update(), "-S")
	assert.NotEqual(t, 0, code)
	p, _ := e.procyJSON()
	assert.Equal(t, "https://other.example.com/pairing", p.PairingURL)

	e.box.MustRun("service rport stop")
	e.box.Put(testbox.FakeClient(t, "0.31.0", "good"), "/usr/local/bin/rport", 0o755)
	e.box.MustRun("service rport start")
	out := e.mustRunScript(e.update(), "-S")
	assert.Equal(t, "success", e.status()["status"], out)
	p, _ = e.procyJSON()
	assert.Equal(t, e.pubURL, p.PairingURL)
}

// The rport package's /usr/bin/procy: the installer doesn't add /usr/local/bin/procy too.
func TestPackageProcyIsPreferred(t *testing.T) {
	e := newEnv(t)
	e.box.MustRun("dpkg -i " + e.deb("0.30.3", "good", "1.7.0"))
	out := e.newDevice("-x -s -r")
	assert.Contains(t, out, "procy is installed by the package (/usr/bin/procy)")
	assert.False(t, e.box.Exists(procyDest))
	p, _ := e.procyJSON()
	assert.Equal(t, packageProcy, p.ProcyBin)
	assert.Equal(t, testbox.SHA256(testbox.FakeProcy("1.7.0")), p.ProcySHA256)
}

// A /usr/bin/procy the rport package doesn't own is someone else's: left alone, not recorded, not hidden.
func TestForeignUsrBinProcy(t *testing.T) {
	e := newEnv(t)
	e.box.Put([]byte("#!/bin/sh\necho another program\n"), packageProcy, 0o755)
	before := e.box.Snapshot(packageProcy)
	out := e.newDevice("-x -s -r")
	assert.Contains(t, out, packageProcy+" is another program; not replaced.")
	e.release("0.32.0", "good", "1.9.0")
	out = e.mustRunScript(e.update(), "-n -m")
	assert.Equal(t, "success", e.status()["status"], out)
	assert.Equal(t, before, e.box.Snapshot(packageProcy))
	assert.False(t, e.box.Exists(procyDest))
	p, _ := e.procyJSON()
	assert.Equal(t, "", p.ProcyBin)
}

// The installer run over a paired install keeps rport.conf as it is: editing it again added its keys twice
// and the client didn't start any more.
func TestInstallOverPairedInstallKeepsConfig(t *testing.T) {
	e := newEnv(t)
	e.oldDevice()
	before := e.box.Snapshot("/etc/rport/rport.conf", "/etc/sudoers.d/rport-all-cmd", "/etc/sudoers.d/rport-update-status")
	e.release("0.31.0", "good", "1.8.0")
	out := e.mustRunScript(e.installer(), "-f -x -s -r")
	assert.Contains(t, out, "/etc/rport/rport.conf exists and is kept, with its credentials.")
	assert.Regexp(t, "Installation of (rport|the Procy client) finished", out)
	assert.Equal(t, before, e.box.Snapshot("/etc/rport/rport.conf", "/etc/sudoers.d/rport-all-cmd", "/etc/sudoers.d/rport-update-status"))
	assert.True(t, e.box.Exists(procyDest))
}

// busybox cp (Alpine) gives a file it overwrites to root: the rollback restored rport.conf as root:root,
// the rport user couldn't read it and the previous client didn't start again.
func TestRollbackKeepsConfigOwnerOnBusybox(t *testing.T) {
	e := newEnvOn(t, "alpine")
	e.oldDevice()
	before := e.box.Snapshot("/etc/rport/rport.conf")
	e.release("0.31.0", "noconnect", "1.8.0")
	out, code := e.runScript(e.update(), "-n -m")
	assert.Equal(t, 1, code, out)
	assert.Equal(t, "rolled_back", e.status()["status"], out)
	assert.Equal(t, before, e.box.Snapshot("/etc/rport/rport.conf"))
	assert.True(t, e.running())
}

// busybox cp (Alpine) gives a file it overwrites to root: the rollback restored rport.conf as root:root, the
// rport user couldn't read it and the previous client didn't start again (rollback_failed).
func TestRollbackKeepsConfigOwner(t *testing.T) {
	for _, distro := range []string{"debian12", "rocky9", "alpine"} {
		t.Run(distro, func(t *testing.T) {
			e := newEnvOn(t, distro)
			e.oldDevice()
			before := e.box.Snapshot("/etc/rport/rport.conf")
			e.release("0.31.0", "noconnect", "")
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
	e.release("0.31.0", "good", "")
	out := e.mustRunScript(e.installer(), "-x -s -r -z "+e.dl.Base()+"/"+name)
	assert.Contains(t, out, "Installing debian package", out)
	assert.Contains(t, e.box.Exec("dpkg -s rport"), "Version: 0.31.0")
}
