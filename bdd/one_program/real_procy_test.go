//go:build one_program

package one_program

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/pairing/testbox"
)

// realProcy is the Linux program named by ONE_PROGRAM_PROCY; without it, the rows with the real procy are skipped.
func realProcy(t *testing.T) []byte {
	t.Helper()
	p := os.Getenv("ONE_PROGRAM_PROCY")
	if p == "" {
		t.Skip("ONE_PROGRAM_PROCY names no procy")
	}
	b, err := os.ReadFile(p) //nolint:gosec // the tester names it
	require.NoError(t, err)
	return b
}

// archiveWith is a client archive of this commit as version, with procy in it.
func archiveWith(t *testing.T, version string, procy []byte) []byte {
	t.Helper()
	rport, err := os.ReadFile(goBuild(t, "cmd/rport", "-s -w -X github.com/pohcee/procy-server/share.BuildVersion="+version, "CGO_ENABLED=0", "GOOS=linux"))
	require.NoError(t, err)
	return testbox.TarGz(testbox.File{Name: "rport", Content: rport, Mode: 0o755}, testbox.File{Name: "procy", Content: procy, Mode: 0o755},
		testbox.File{Name: "rport.example.conf", Content: testbox.ExampleConf(t)})
}

func (d *device) procy(args string) (string, int) {
	d.t.Helper()
	return d.box.Run(fast + "cd /root && procy service " + args)
}

type serviceState struct {
	Device  bool   `json:"device"`
	Service string `json:"service"`
	Client  struct {
		Version string `json:"version"`
	} `json:"client"`
	LastUpdate map[string]any `json:"last_update"`
}

func (d *device) serviceState() serviceState {
	d.t.Helper()
	out, code := d.procy("status --json")
	require.Equal(d.t, 0, code, out)
	var st serviceState
	i := strings.Index(out, "{")
	require.GreaterOrEqual(d.t, i, 0, out)
	require.NoError(d.t, json.Unmarshal([]byte(out[i:]), &st), out)
	return st
}

// Row 10: procy service, the real program, from pairing to removal on one device.
func TestRow10ProcyService(t *testing.T) {
	procy := realProcy(t)
	forEachDistro(t, func(t *testing.T, d *device) {
		d.s.publish(newVersion, archiveWith(t, newVersion, procy))
		d.box.Put(procy, "/opt/first/procy", 0o755)
		first := func(args string) (string, int) {
			return d.box.Run(fast + "cd /root && /opt/first/procy service " + args)
		}
		out, code := first("status")
		require.Equal(t, 0, code, out)
		assert.Contains(t, out, "isn't a device")

		out, code = first("install --pairing-code " + d.s.pairingCode() + " --server " + d.s.dl.URL() + " -- -x -s -r")
		require.Equal(t, 0, code, out+d.diagnose())
		require.True(t, d.connectedSince(0), out+d.diagnose())
		// the box has no service manager: an init script, as rport --service install writes, that calls the stand-in
		d.box.Put([]byte("#!/bin/sh\nexec /usr/local/sbin/service rport \"$1\"\n"), "/etc/init.d/rport", 0o755)
		p, ok := d.procyJSON()
		require.True(t, ok)
		assert.Equal(t, procyPath, p.ProcyBin)
		assert.Equal(t, testbox.SHA256(procy), p.ProcySHA256)
		st := d.serviceState()
		assert.True(t, st.Device)
		assert.Equal(t, "running", st.Service)
		assert.Contains(t, st.Client.Version, newVersion)

		offset := d.logSize()
		out, code = d.procy("restart")
		require.Equal(t, 0, code, out)
		assert.True(t, d.connectedSince(offset), out+d.diagnose())
		out, code = d.procy("stop --yes")
		require.Equal(t, 0, code, out)
		assert.Equal(t, "stopped", d.serviceState().Service)
		offset = d.logSize()
		out, code = d.procy("start")
		require.Equal(t, 0, code, out)
		assert.True(t, d.connectedSince(offset), out+d.diagnose())
		out, code = d.procy("logs -n 5")
		assert.Equal(t, 0, code, out)
		assert.NotContains(t, out, clientPass)

		out, code = d.procy("update --status")
		assert.Equal(t, 13, code, "no update yet: "+out)

		// a client that never connects is rolled back, and procy says so
		d.s.publish("0.99.1", brokenClientArchive(t, "0.99.1", "1.9.9"))
		before := d.box.Snapshot(procyPath)
		offset = d.logSize()
		out, code = d.procy("update --wait")
		assert.Equal(t, 11, code, out+d.diagnose())
		assert.True(t, d.connectedSince(offset), d.diagnose())
		assert.Equal(t, before, d.box.Snapshot(procyPath))
		assert.Contains(t, d.version(), newVersion)

		d.s.publish("0.99.2", archiveWith(t, "0.99.2", procy))
		out, code = d.procy("update --wait")
		assert.Equal(t, 0, code, out+d.diagnose())
		assert.Contains(t, d.version(), "0.99.2")
		st = d.serviceState()
		assert.Equal(t, "running", st.Service)
		assert.Equal(t, "success", st.LastUpdate["status"])
		out, code = d.procy("update --status")
		assert.Equal(t, 0, code, out)

		out, code = d.procy("uninstall --yes --server " + d.s.dl.URL())
		require.Equal(t, 0, code, out+d.diagnose())
		assert.False(t, d.box.Exists("/usr/local/bin/rport"), out)
		assert.False(t, d.box.Exists("/etc/rport/rport.conf"), out)
		assert.False(t, d.box.Exists(procyPath), "our procy goes with the client: "+out)
		out, code = first("status")
		require.Equal(t, 0, code, out)
		assert.Contains(t, out, "isn't a device")
	})
}

// Row 11: a device with a released client, updated by a procy that came another way: it needs the server once.
func TestRow11ProcyServiceUpdatesReleasedClient(t *testing.T) {
	procy := realProcy(t)
	forEachDistro(t, func(t *testing.T, d *device) {
		oldDevice(t, d, "0.30.3")
		before := d.kept()
		d.s.publish(newVersion, archiveWith(t, newVersion, procy))
		d.box.Put(procy, "/opt/first/procy", 0o755)
		out, code := d.box.Run(fast + "cd /root && /opt/first/procy service update --wait --server " + d.s.dl.URL())
		require.Equal(t, 0, code, out+d.diagnose())
		assert.Contains(t, d.version(), newVersion)
		assert.Equal(t, before, d.kept(), "user, sudoers and credentials unchanged")
		assert.Equal(t, testbox.SHA256(procy), testbox.SHA256([]byte(d.box.Exec("cat "+procyPath))))
		assert.Equal(t, "success", d.serviceState().LastUpdate["status"])
	})
}
