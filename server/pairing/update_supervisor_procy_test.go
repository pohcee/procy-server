package pairing

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/pairing/testbox"
)

type procySetup struct {
	newProcy, previousProcy, existing []byte // nil: no such file
	kind                              string
	dest                              string // default <dir>/bin/procy
}

// procyPrep stages procy as the update script does and returns the supervisor settings for it.
func procyPrep(t *testing.T, ps procySetup, dest *string, procyJSON *string) func(r supervisorRun) []string {
	return func(r supervisorRun) []string {
		*dest = ps.dest
		if *dest == "" {
			*dest = filepath.Join(r.dir, "bin", "procy")
		}
		*procyJSON = filepath.Join(r.dir, "procy.json")
		if ps.newProcy != nil {
			require.NoError(t, os.WriteFile(filepath.Join(r.stage, "new", "procy"), ps.newProcy, 0o755)) //nolint:gosec // an executable
		}
		was := "0"
		if ps.previousProcy != nil {
			require.NoError(t, os.WriteFile(filepath.Join(r.stage, "previous", "procy"), ps.previousProcy, 0o755)) //nolint:gosec // an executable
			was = "1"
		}
		if ps.existing != nil {
			require.NoError(t, os.WriteFile(*dest, ps.existing, 0o755)) //nolint:gosec // an executable
		}
		env := []string{"PROCY_BIN=" + *dest, "PROCY_WAS_THERE=" + was, "PROCY_JSON=" + *procyJSON, "PAIRING_URL=https://procy.example.com/pairing"}
		if ps.kind != "" {
			env = append(env, "PKG_KIND="+ps.kind)
		}
		return env
	}
}

func readProcyJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	m := map[string]any{}
	require.NoError(t, json.Unmarshal(b, &m), string(b))
	return m
}

func TestSupervisorInstallsProcyWithTheClient(t *testing.T) {
	var dest, pj string
	newP := testbox.FakeProcy("1.8.0")
	r := runSupervisorWith(t, "good", procyPrep(t, procySetup{newProcy: newP}, &dest, &pj))
	assert.Equal(t, "success", r.status["status"], r.output)
	got, err := os.ReadFile(dest)
	require.NoError(t, err)
	assert.Equal(t, newP, got)
	info, _ := os.Stat(dest)
	assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())
	m := readProcyJSON(t, pj)
	assert.Equal(t, map[string]any{"v": 1.0, "pairing_url": "https://procy.example.com/pairing", "procy_bin": dest,
		"procy_sha256": testbox.SHA256(newP), "written_by": "update"}, m)
	info, _ = os.Stat(pj)
	assert.Equal(t, os.FileMode(0o644), info.Mode().Perm())
}

func TestSupervisorRollbackRemovesAProcyThatWasNotThere(t *testing.T) {
	var dest, pj string
	r := runSupervisorWith(t, "noconnect", procyPrep(t, procySetup{newProcy: testbox.FakeProcy("1.8.0")}, &dest, &pj))
	assert.Equal(t, "rolled_back", r.status["status"], r.output)
	assert.NoFileExists(t, dest)
	assert.NoFileExists(t, pj, "procy.json is written only after a success")
}

func TestSupervisorRollbackRestoresProcy(t *testing.T) {
	var dest, pj string
	old := testbox.FakeProcy("1.6.0")
	r := runSupervisorWith(t, "nostart", procyPrep(t, procySetup{newProcy: testbox.FakeProcy("1.8.0"), previousProcy: old, existing: old}, &dest, &pj))
	assert.Equal(t, "rolled_back", r.status["status"], r.output)
	got, err := os.ReadFile(dest)
	require.NoError(t, err)
	assert.Equal(t, old, got)
}

func TestSupervisorWithoutStagedProcyLeavesItAlone(t *testing.T) {
	var dest, pj string
	old := testbox.FakeProcy("1.6.0")
	r := runSupervisorWith(t, "good", procyPrep(t, procySetup{previousProcy: old, existing: old}, &dest, &pj))
	assert.Equal(t, "success", r.status["status"], r.output)
	got, _ := os.ReadFile(dest)
	assert.Equal(t, old, got)
	assert.Equal(t, testbox.SHA256(old), readProcyJSON(t, pj)["procy_sha256"], "the procy kept is recorded")
}

func TestSupervisorWithoutProcyBinDoesNotTouchProcy(t *testing.T) {
	// PROCY_BIN "" is what the update script passes for someone else's procy
	var dest, pj string
	foreign := []byte("#!/bin/sh\necho another program\n")
	r := runSupervisorWith(t, "good", func(r supervisorRun) []string {
		env := procyPrep(t, procySetup{newProcy: testbox.FakeProcy("1.8.0"), existing: foreign}, &dest, &pj)(r)
		return append(env, "PROCY_BIN=")
	})
	assert.Equal(t, "success", r.status["status"], r.output)
	got, _ := os.ReadFile(dest)
	assert.Equal(t, foreign, got)
	assert.Equal(t, "", readProcyJSON(t, pj)["procy_bin"])
}

func TestSupervisorUpdatesWhenProcyCannotBeWritten(t *testing.T) {
	var dest, pj string
	r := runSupervisorWith(t, "good", func(r supervisorRun) []string {
		blocked := filepath.Join(r.dir, "blocked")
		require.NoError(t, os.WriteFile(blocked, nil, 0o600))
		return procyPrep(t, procySetup{newProcy: testbox.FakeProcy("1.8.0"), dest: filepath.Join(blocked, "procy")}, &dest, &pj)(r)
	})
	assert.Equal(t, "success", r.status["status"], r.output)
	assert.Equal(t, "version 0.9.31", r.installedVersion(t))
	logData, _ := os.ReadFile(filepath.Join(r.stage, "update.log"))
	assert.Contains(t, string(logData), "procy could not be written")
	assert.Equal(t, "", readProcyJSON(t, pj)["procy_bin"])
}

// procy is copied only after the client is healthy, and a copy that goes wrong never replaces a procy that
// works, is cleaned up, and is reported without failing the update.
func TestSupervisorKeepsProcyWhenTheCopyFails(t *testing.T) {
	realCp, err := exec.LookPath("cp")
	if err != nil {
		t.Skip("no cp")
	}
	for name, rc := range map[string]string{"cp fails": "1", "cp says nothing": "0"} {
		t.Run(name, func(t *testing.T) {
			var dest, pj string
			old := testbox.FakeProcy("1.6.0")
			r := runSupervisorWith(t, "good", func(r supervisorRun) []string {
				shims := filepath.Join(r.dir, "shims")
				require.NoError(t, os.Mkdir(shims, 0o700))
				cp := "#!/bin/sh\ncase \"$2\" in */procy.new) head -c 20 \"$1\" >\"$2\"; exit " + rc + " ;; esac\nexec " + realCp + " \"$@\"\n"
				require.NoError(t, os.WriteFile(filepath.Join(shims, "cp"), []byte(cp), 0o700)) //nolint:gosec // an executable
				env := procyPrep(t, procySetup{newProcy: testbox.FakeProcy("1.8.0"), previousProcy: old, existing: old}, &dest, &pj)(r)
				return append(env, "PROCY_CHANGE= (procy 1.6.0 to 1.8.0)", "PATH="+shims+":"+os.Getenv("PATH"))
			})
			assert.Equal(t, "success", r.status["status"], r.output)
			assert.Contains(t, r.status["message"], "updated 0.9.14 to 0.9.31; the client is connected; procy was not updated")
			assert.Equal(t, "version 0.9.31", r.installedVersion(t))
			got, _ := os.ReadFile(dest)
			assert.Equal(t, string(old), string(got))
			assert.NoFileExists(t, dest+".new")
			assert.Equal(t, testbox.SHA256(old), readProcyJSON(t, pj)["procy_sha256"])
		})
	}
}

// Someone put a program at procy's place while the update waited for the client.
func TestSupervisorLeavesAProcyThatAppeared(t *testing.T) {
	var dest, pj string
	foreign := []byte("#!/bin/sh\necho another program\n")
	r := runSupervisorWith(t, "good", procyPrep(t, procySetup{newProcy: testbox.FakeProcy("1.8.0"), existing: foreign}, &dest, &pj))
	assert.Equal(t, "success", r.status["status"], r.output)
	got, _ := os.ReadFile(dest)
	assert.Equal(t, foreign, got)
	assert.Equal(t, "", readProcyJSON(t, pj)["procy_bin"])
}

func TestSupervisorOldSettingsStillWork(t *testing.T) {
	// an env file without the procy settings (the supervisor and the update script come together, but
	// the supervisor must not depend on them)
	r := runSupervisor(t, "good")
	assert.Equal(t, "success", r.status["status"], r.output)
}
