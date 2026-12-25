//go:build one_program

package one_program

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/pairing/testbox"
)

const procyPath = "/usr/local/bin/procy"

// forEachDistro runs a row in each container of ONE_PROGRAM_DISTROS, with its own server.
func forEachDistro(t *testing.T, row func(t *testing.T, d *device)) {
	requireDocker(t)
	for _, distro := range distros() {
		t.Run(distro, func(t *testing.T) {
			s := startServer(t)
			row(t, newDevice(t, distro, s))
		})
	}
}

// oldDevice installs a released client with the installer of the server released before this step.
func oldDevice(t *testing.T, d *device, version string) {
	t.Helper()
	d.s.publish(version, released(t, version))
	out := d.installBaseline("-x -s -r")
	require.Regexp(t, "Installation of (rport|the Procy client) finished", out, out+d.diagnose())
	require.Equal(t, "version "+version, d.version())
	require.True(t, d.connectedSince(0), "the released client %s connects", version)
}

// Rows 1 and 2: a released client (the latest and the oldest still connected) gets Client update from the
// new server.
func updateReleased(t *testing.T, d *device, version string) {
	oldDevice(t, d, version)
	before := d.kept()
	d.s.publish(newVersion, newClientArchive(t))
	out, code := d.clientUpdate()
	require.Equal(t, 0, code, out)
	st := d.status()
	assert.Equal(t, "success", st["status"], out)
	assert.Equal(t, version, st["from"])
	assert.Equal(t, newVersion, st["to"])
	assert.Contains(t, st["message"], "(procy "+procyNew+")")
	assert.Contains(t, d.version(), newVersion)
	assert.Equal(t, string(testbox.FakeProcy(procyNew)), d.box.Exec("cat "+procyPath))
	assert.Contains(t, d.box.Snapshot(procyPath), "root:root 755")
	p, ok := d.procyJSON()
	require.True(t, ok)
	assert.Equal(t, procyJSON{V: 1, PairingURL: d.s.dl.URL() + "/pairing", ProcyBin: procyPath, ProcySHA256: testbox.SHA256(testbox.FakeProcy(procyNew)), WrittenBy: "update"}, p)
	assert.Equal(t, before, d.kept(), "user, sudoers and credentials unchanged")
}

func TestRow1LatestReleasedClientUpdates(t *testing.T) {
	forEachDistro(t, func(t *testing.T, d *device) { updateReleased(t, d, "0.30.3") })
}

func TestRow1bPreviousReleaseUpdates(t *testing.T) {
	forEachDistro(t, func(t *testing.T, d *device) { updateReleased(t, d, "0.29.0") })
}

func TestRow2OldestClientUpdates(t *testing.T) {
	forEachDistro(t, func(t *testing.T, d *device) { updateReleased(t, d, oldestClient()) })
}

// Row 3: a new client that never connects is rolled back; procy, which wasn't there, is gone again.
func TestRow3RollbackRemovesProcy(t *testing.T) {
	forEachDistro(t, func(t *testing.T, d *device) {
		oldDevice(t, d, "0.30.3")
		d.s.publish("0.99.1", brokenClientArchive(t, "0.99.1", procyNew))
		offset := d.logSize()
		out, code := d.clientUpdate()
		assert.Equal(t, 1, code, out)
		st := d.status()
		assert.Equal(t, "rolled_back", st["status"], out+d.diagnose())
		assert.Contains(t, st["message"], "which is connected")
		assert.Equal(t, "version 0.30.3", d.version())
		assert.False(t, d.box.Exists(procyPath))
		assert.True(t, d.connectedSince(offset), "connected again")
	})
}

// Row 4: a device that has procy from this step keeps its procy bytes when the next client fails.
func TestRow4RollbackRestoresProcy(t *testing.T) {
	forEachDistro(t, func(t *testing.T, d *device) {
		d.s.publish(newVersion, newClientArchive(t))
		d.installByLink("-x -s -r")
		require.True(t, d.connectedSince(0))
		before := d.box.Snapshot(procyPath)
		d.s.publish("0.99.1", brokenClientArchive(t, "0.99.1", "1.9.0"))
		out, code := d.clientUpdate()
		assert.Equal(t, 1, code, out)
		assert.Equal(t, "rolled_back", d.status()["status"], out)
		assert.Equal(t, before, d.box.Snapshot(procyPath))
		assert.Contains(t, d.version(), newVersion)
	})
}

// Row 6: the new installer run over an old install keeps the config, user and sudoers and adds procy.
func TestRow6NewInstallerOverOldInstall(t *testing.T) {
	forEachDistro(t, func(t *testing.T, d *device) {
		oldDevice(t, d, "0.30.3")
		sudoers := d.box.Snapshot("/etc/sudoers.d/rport-all-cmd", "/etc/sudoers.d/rport-update-status")
		user := d.box.Exec("grep '^rport:' /etc/passwd")
		d.s.publish(newVersion, newClientArchive(t))
		offset := d.logSize()
		out := d.installByLink("-f -x -s -r")
		assert.Regexp(t, "Installation of (rport|the Procy client) finished", out)
		// as before this step, the installer doesn't restart a running client; the next start runs the new one
		d.box.MustRun("service rport restart")
		assert.True(t, d.connectedSince(offset), d.diagnose())
		assert.Contains(t, d.version(), newVersion)
		assert.Equal(t, sudoers, d.box.Snapshot("/etc/sudoers.d/rport-all-cmd", "/etc/sudoers.d/rport-update-status"))
		assert.Equal(t, user, d.box.Exec("grep '^rport:' /etc/passwd"))
		assert.True(t, d.box.Exists(procyPath))
		conf := d.box.Exec("cat /etc/rport/rport.conf")
		assert.Contains(t, conf, `auth = "`+clientAuthID+":"+clientPass+`"`)
		assert.Equal(t, 1, strings.Count(conf, "[remote-scripts]"))
	})
}

// Row 7: an old self-hosted server's scripts with the new archives install and update rport only.
func TestRow7OldServerScriptsNewArchives(t *testing.T) {
	forEachDistro(t, func(t *testing.T, d *device) {
		d.s.publish("0.30.3", released(t, "0.30.3"))
		d.installBaseline("-x -s -r")
		require.True(t, d.connectedSince(0))
		d.s.publish(newVersion, newClientArchive(t))
		d.box.Put([]byte(d.s.baseline("rport-update.sh")), "/root/old-update.sh", 0o700)
		out, code := d.box.Run(fast + "cd /root && sh old-update.sh -n -m")
		require.Equal(t, 0, code, out)
		assert.Equal(t, "success", d.status()["status"], out)
		assert.Contains(t, d.version(), newVersion)
		assert.False(t, d.box.Exists(procyPath), "the old script ignores procy")
		_, ok := d.procyJSON()
		assert.False(t, ok)
	})
}

// Row 7b: an old self-hosted server installs the new archive, with its example config, and updates that device.
func TestRow7bOldServerInstallsNewArchive(t *testing.T) {
	forEachDistro(t, func(t *testing.T, d *device) {
		d.s.publish(newVersion, newClientArchive(t))
		out := d.installBaseline("-x -s -r")
		require.True(t, d.connectedSince(0), out+d.diagnose())
		d.s.publish("0.99.2", archiveWith(t, "0.99.2", testbox.FakeProcy(procyNew)))
		d.box.Put([]byte(d.s.baseline("rport-update.sh")), "/root/old-update.sh", 0o700)
		out, code := d.box.Run(fast + "cd /root && sh old-update.sh -n -m")
		require.Equal(t, 0, code, out)
		assert.Equal(t, "success", d.status()["status"], out)
		assert.Contains(t, d.version(), "0.99.2")
	})
}

// Row 8: -z with an old archive (no procy) updates rport and leaves procy alone.
func TestRow8CustomOldArchive(t *testing.T) {
	forEachDistro(t, func(t *testing.T, d *device) {
		d.s.publish("0.29.0", released(t, "0.29.0"))
		d.installByLink("-x -s -r")
		require.True(t, d.connectedSince(0))
		// a procy of ours from an earlier update
		d.s.publish(newVersion, newClientArchive(t))
		out, code := d.clientUpdate()
		require.Equal(t, 0, code, out)
		before := d.box.Snapshot(procyPath)
		name := "/root/rport_0.30.3_linux_" + testbox.Arch() + ".tar.gz"
		d.box.Put(released(t, "0.30.3"), name, 0o644)
		d.box.Put([]byte(d.s.clientUpdateEntry()), "/root/client-update.sh", 0o700)
		// the Client update entry's script with -z, as an operator runs it
		out, code = d.box.Run(fast + "cd /root && curl -fsSL " + d.s.dl.URL() + "/pairing/update -o u.sh && sh u.sh -n -m -z " + name)
		require.Equal(t, 0, code, out)
		assert.Equal(t, "success", d.status()["status"], out)
		assert.Equal(t, "version 0.30.3", d.version())
		assert.Equal(t, before, d.box.Snapshot(procyPath))
	})
}

// Row 9: someone else's procy (a link to the Bash procy) is left alone by install and update.
func TestRow9ForeignProcy(t *testing.T) {
	forEachDistro(t, func(t *testing.T, d *device) {
		d.box.MustRun("mkdir -p /opt/procy-cli && printf '#!/bin/sh\\necho bash procy\\n' >/opt/procy-cli/procy.sh && chmod 755 /opt/procy-cli/procy.sh && ln -s /opt/procy-cli/procy.sh " + procyPath)
		before := d.box.Snapshot(procyPath)
		d.s.publish("0.30.3", released(t, "0.30.3"))
		out := d.installByLink("-x -s -r")
		assert.Contains(t, out, "is another program; not replaced")
		require.True(t, d.connectedSince(0))
		d.s.publish(newVersion, newClientArchive(t))
		out, code := d.clientUpdate()
		require.Equal(t, 0, code, out)
		assert.Equal(t, "success", d.status()["status"], out)
		assert.Equal(t, before, d.box.Snapshot(procyPath))
		p, _ := d.procyJSON()
		assert.Equal(t, "", p.ProcyBin)
	})
}

// Row 5 (Debian family): the released deb, then a deb update: /usr/bin/procy from the package, config kept.
func TestRow5DebPackage(t *testing.T) {
	requireDocker(t)
	for _, distro := range distros() {
		if distro != "debian12" && distro != "ubuntu2404" {
			continue
		}
		t.Run(distro, func(t *testing.T) {
			s := startServer(t)
			d := newDevice(t, distro, s)
			// the released deb, installed by the pairing installer with -z, as the docs say for packages
			d.s.dl.Put("pkg/rport_0.30.3_linux_"+testbox.Arch()+".deb", releasedAsset(t, "0.30.3", "rport_0.30.3_amd64.deb"))
			out := d.installByLink("-x -s -r -z " + d.s.dl.Base() + "/pkg/rport_0.30.3_linux_" + testbox.Arch() + ".deb")
			require.Contains(t, d.box.Exec("dpkg -s rport"), "Version: 0.30.3", out)
			p, _ := d.procyJSON()
			assert.Equal(t, "package", p.WrittenBy)
			require.True(t, d.connectedSince(0), out+d.diagnose())
			keys := "grep -E '^\\s*(auth|server|id|fingerprint) =' /etc/rport/rport.conf; stat -c '%U:%G %a' /etc/rport/rport.conf"
			conf := d.box.Exec(keys)

			newRport := archiveMember(t, newClientArchive(t), "rport")
			d.box.Put(newRport, "/root/pkg/usr/bin/rport", 0o755)
			d.box.Put(testbox.FakeProcy(procyNew), "/root/pkg/usr/bin/procy", 0o755)
			d.box.Put([]byte("Package: rport\nVersion: "+newVersion+"\nArchitecture: amd64\nMaintainer: test <test@example.com>\nDescription: test\n"), "/root/pkg/DEBIAN/control", 0o644)
			name := "/root/rport_" + newVersion + "_linux_" + testbox.Arch() + ".deb"
			d.box.MustRun("dpkg-deb --build /root/pkg " + name + " >/dev/null")
			out, code := d.box.Run(fast + "cd /root && curl -fsSL " + d.s.dl.URL() + "/pairing/update -o u.sh && sh u.sh -n -m -z " + name)
			require.Equal(t, 0, code, out)
			assert.Equal(t, "success", d.status()["status"], out)
			assert.Equal(t, conf, d.box.Exec(keys), "config kept")
			p, _ = d.procyJSON()
			assert.Equal(t, "/usr/bin/procy", p.ProcyBin)
			assert.False(t, d.box.Exists(procyPath), "no second procy")
		})
	}
}
