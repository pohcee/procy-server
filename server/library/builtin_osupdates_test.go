package library

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runOSUpdates runs the Linux script of the built-in OS updates entry with only the given fake commands and a few
// harmless real ones in its PATH. It returns the output and the exit code.
func runOSUpdates(t *testing.T, fakes map[string]string) (string, int) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"awk", "cat", "cut", "date", "df", "env", "grep", "head", "mkdir", "mktemp", "od", "rm", "sed", "sh", "sort", "tail", "tr", "uname", "wc"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Skip("no " + name)
		}
		require.NoError(t, os.Symlink(path, filepath.Join(dir, name)))
	}
	all := map[string]string{"id": "echo 0", "hostname": "echo host", "sleep": `echo "slept $1" >>"$TEST_DIR/pauses"`, "needs-restarting": "exit 0"}
	for name, code := range fakes {
		all[name] = code
	}
	for name, code := range all {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+code+"\n"), 0700)) //nolint:gosec // G306: must be executable
	}
	bs, err := Builtins()
	require.NoError(t, err)
	require.Equal(t, "os-updates", bs[1].Key)
	cmd := exec.Command(filepath.Join(dir, "sh"), "-c", bs[1].Content.Implementations[OSLinux].Code)
	cmd.Env = []string{"PATH=" + dir, "TEST_DIR=" + dir, "STATE_DIR=" + dir + "/state", "LOCK_WAIT=20", "REBOOT=never"}
	out, err := cmd.CombinedOutput()
	if pauses, err := os.ReadFile(filepath.Join(dir, "pauses")); err == nil {
		out = append(out, pauses...)
	}
	if err != nil {
		ee := &exec.ExitError{}
		require.ErrorAs(t, err, &ee)
		return string(out), ee.ExitCode()
	}
	return string(out), 0
}

// failing prints a command that fails with the given output and exit code the first n times.
func failing(n, output, exit, then string) string {
	return `echo x >>"$TEST_DIR/count"; if [ "$(wc -l <"$TEST_DIR/count")" -le ` + n + ` ]; then echo "` + output + `" >&2; exit ` + exit + `; fi; ` + then
}

func TestOSUpdatesYum(t *testing.T) {
	const listing = `echo; echo 'bash.x86_64   5.1-1   updates'; echo 'curl.x86_64   7.9-1   updates'; exit 100`
	yum := func(check string) map[string]string {
		return map[string]string{"yum": `case "$*" in "-q check-update") ` + check + ` ;; "-y upgrade") echo upgraded >>"$TEST_DIR/upgrades"; echo Complete ;; esac`}
	}
	out, exit := runOSUpdates(t, yum("exit 0"))
	assert.Equal(t, 0, exit, out)
	assert.Contains(t, out, "RESULT: success - updated 0 package(s); ")

	out, exit = runOSUpdates(t, yum(listing))
	assert.Equal(t, 0, exit, out)
	assert.Contains(t, out, "RESULT: success - updated 2 package(s)")

	// Regression: a failed check-update used to count as "0 updates" and report success.
	out, exit = runOSUpdates(t, yum(`echo 'Could not resolve host' >&2; exit 1`))
	assert.Equal(t, 1, exit, out)
	assert.Contains(t, out, "Could not resolve host")
	assert.Contains(t, out, "RESULT: failed - yum check-update failed")
	assert.Equal(t, 2, strings.Count(out, "slept "), "3 tries")

	out, exit = runOSUpdates(t, yum(failing("1", "timeout", "1", listing)))
	assert.Equal(t, 0, exit, out)
	assert.Equal(t, 1, strings.Count(out, "slept "))
	assert.Contains(t, out, "RESULT: success - updated 2 package(s)")

	out, exit = runOSUpdates(t, yum(`echo 'http://mirror/repodata/repomd.xml: [Errno 14] HTTP Error 404 - Not Found' >&2; exit 1`))
	assert.Equal(t, 1, exit, out)
	assert.NotContains(t, out, "slept ", "a missing repository is not tried again")
}

func TestOSUpdatesZypper(t *testing.T) {
	zypper := func(refresh, list string) map[string]string {
		return map[string]string{"zypper": `case "$*" in *refresh) ` + refresh + ` ;; *list-updates) ` + list + ` ;; *) exit 0 ;; esac`}
	}
	out, exit := runOSUpdates(t, zypper(failing("2", "Curl error 56", "4", "exit 0"), `echo 'v | repo | bash | 1 | 2 | x86_64'`))
	assert.Equal(t, 0, exit, out)
	assert.Equal(t, 2, strings.Count(out, "slept "))
	assert.Contains(t, out, "RESULT: success - updated 1 package(s)")

	out, exit = runOSUpdates(t, zypper("exit 0", "exit 4"))
	assert.Equal(t, 1, exit, out)
	assert.Contains(t, out, "RESULT: failed - zypper list-updates failed")
}

func TestOSUpdatesApt(t *testing.T) {
	apt := func(update, upgrade string) map[string]string {
		return map[string]string{"dpkg": "exit 0", "apt-mark": "exit 0",
			"apt-get": `case "$*" in *update) ` + update + ` ;; "-s "*) echo 'Inst bash [1] (2 repo)' ;; *upgrade*) echo x >>"$TEST_DIR/upgrades"; ` + upgrade + ` ;; esac`}
	}
	const refreshed, upgraded = `echo 'Hit:1 http://mirror stable InRelease'`, `echo '1 upgraded, 0 newly installed.'`
	// apt-get update exits 0 although the lists could not be downloaded
	const incomplete = "W: Failed to fetch http://mirror/InRelease  Connection failed\nW: Some index files failed to download. They have been ignored, or old ones used instead."

	out, exit := runOSUpdates(t, apt(failing("2", incomplete, "0", refreshed), upgraded))
	assert.Equal(t, 0, exit, out)
	assert.Equal(t, 2, strings.Count(out, "slept "))
	assert.Contains(t, out, "RESULT: success - updated 1 package(s); ")
	assert.NotContains(t, out, "could not be refreshed")

	out, exit = runOSUpdates(t, apt(`echo "`+incomplete+`"`, upgraded))
	assert.Equal(t, 1, exit, out)
	assert.Contains(t, out, "RESULT: failed - apt-get update could not download any package list")

	// one repository is down, the others are fine
	out, exit = runOSUpdates(t, apt(refreshed+`; echo "`+incomplete+`"`, upgraded))
	assert.Equal(t, 0, exit, out)
	assert.Contains(t, out, "RESULT: success - updated 1 package(s); some package lists could not be refreshed")

	out, exit = runOSUpdates(t, apt(`echo "E: Failed to fetch http://mirror/Packages  404  Not Found"; exit 100`, upgraded))
	assert.Equal(t, 1, exit, out)
	assert.NotContains(t, out, "slept ")
	assert.Contains(t, out, "RESULT: failed - apt-get update failed")

	// installing is never repeated
	out, exit = runOSUpdates(t, apt(refreshed, `echo 'E: Sub-process /usr/bin/dpkg returned an error code (1)'; exit 100`))
	assert.Equal(t, 1, exit, out)
	assert.NotContains(t, out, "slept ")
	assert.Contains(t, out, "RESULT: failed - apt-get upgrade")
}
