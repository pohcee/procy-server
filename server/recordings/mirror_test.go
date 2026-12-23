package recordings_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/tenant"
)

func TestFileMirror(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recording-modes.json")

	_, err := recordings.NewFileMirror(path, false).Modes()
	assert.Error(t, err, "missing, and recordings.db existed: unknown")
	modes, err := recordings.NewFileMirror(path, true).Modes()
	require.NoError(t, err, "missing, and recordings.db didn't exist: nobody chose")
	assert.Empty(t, modes)

	m := recordings.NewFileMirror(path, false)
	require.NoError(t, m.SetModes(map[tenant.ID]recordings.Mode{"a": recordings.Required, "b": recordings.On, "c": recordings.Off}))
	modes, err = m.Modes()
	require.NoError(t, err)
	assert.Equal(t, map[tenant.ID]recordings.Mode{"a": recordings.Required, "b": recordings.On}, modes)
	left, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".recording-modes-*"))
	require.NoError(t, err)
	assert.Empty(t, left, "no temporary file is left")

	require.NoError(t, os.WriteFile(path, []byte("{not json"), 0o600))
	_, err = recordings.NewFileMirror(path, true).Modes()
	assert.Error(t, err, "damaged: unknown, even where a missing file would be off")
	require.NoError(t, os.WriteFile(path, []byte(`{"modes":{"a":"sometimes"}}`), 0o600))
	_, err = m.Modes()
	assert.Error(t, err, "a mode that doesn't exist")
}

// With a recordings database that can't be opened, the server runs: only the terminals of the organizations that
// require recording, by the copy of the modes, are refused, and all of them when the copy can't be read.
func TestUnavailableStoreUsesTheMirror(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recording-modes.json")
	mirror := recordings.NewFileMirror(path, false)
	e := newEnv(t, recordings.Options{Mirror: mirror})
	a, b, c := e.ctx, repotest.Ctx(repotest.TenantB), repotest.Ctx("c")
	_, _, err := e.svc.PutSetting(a, "required", 30, "alice", false)
	require.NoError(t, err)
	_, _, err = e.svc.PutSetting(b, "on", 30, "bob", false)
	require.NoError(t, err)
	modes, err := mirror.Modes()
	require.NoError(t, err)
	assert.Equal(t, map[tenant.ID]recordings.Mode{repotest.TenantA: recordings.Required, repotest.TenantB: recordings.On}, modes,
		"each change is copied")

	svc := recordings.NewService(recordings.NewUnavailableStore(errors.New("file is not a database")), e.vault,
		recordings.Options{Mirror: mirror})
	require.Error(t, svc.Problem())
	var unavailable *recordings.Unavailable

	mode, err := svc.Check(a)
	assert.Equal(t, recordings.Required, mode)
	require.ErrorAs(t, err, &unavailable, "required: refused")
	assert.Contains(t, unavailable.Message, "can't open its recordings database")

	mode, err = svc.Check(b)
	require.NoError(t, err)
	assert.Equal(t, recordings.On, mode)
	_, err = svc.Start(b, recordings.Start{SessionID: "s"})
	require.ErrorAs(t, err, &unavailable, "on: the session goes on, unrecorded")

	mode, err = svc.Check(c)
	require.NoError(t, err)
	assert.Equal(t, recordings.Off, mode, "never chose")

	_, _, err = svc.PutSetting(b, "off", 30, "bob", true)
	assert.Error(t, err, "nothing can be changed")
	require.NoError(t, svc.SyncMirror(b), "the copy is kept as it is")
	modes, err = mirror.Modes()
	require.NoError(t, err)
	assert.Len(t, modes, 2)

	require.NoError(t, os.WriteFile(path, []byte("garbage"), 0o600))
	for _, ctx := range []context.Context{a, b, c} {
		mode, err := svc.Check(ctx)
		assert.Equal(t, recordings.Required, mode)
		require.ErrorAs(t, err, &unavailable, "the copy can't be read: every organization is refused")
	}
}

// A recordings.db that was moved away doesn't turn Required off: the copy gives the organizations their mode back.
func TestRestoreFromMirror(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recording-modes.json")
	mirror := recordings.NewFileMirror(path, false)
	require.NoError(t, mirror.SetModes(map[tenant.ID]recordings.Mode{repotest.TenantA: recordings.Required,
		repotest.TenantB: recordings.On}))
	e := newEnv(t, recordings.Options{Mirror: mirror, DefaultRetentionDays: 30, MaxRetentionDays: 100})
	b := repotest.Ctx(repotest.TenantB)
	require.NoError(t, e.store.PutSetting(b, recordings.Setting{Mode: recordings.Off, RetentionDays: 30, UpdatedAt: time.Now()}))

	n, err := e.svc.RestoreFromMirror(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, n, "only the organization without a setting")
	st, err := e.svc.Setting(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, recordings.Required, st.Mode)
	assert.Equal(t, 30, st.RetentionDays)
	st, err = e.svc.Setting(b)
	require.NoError(t, err)
	assert.Equal(t, recordings.Off, st.Mode, "a setting in the store wins")
}

// A change on a new recordings.db, before the first sweep, doesn't lose the modes of the others.
func TestChangeOnANewDatabaseKeepsTheOthers(t *testing.T) {
	mirror := recordings.NewFileMirror(filepath.Join(t.TempDir(), "recording-modes.json"), false)
	require.NoError(t, mirror.SetModes(map[tenant.ID]recordings.Mode{repotest.TenantA: recordings.Required}))
	e := newEnv(t, recordings.Options{Mirror: mirror, DefaultRetentionDays: 30, MaxRetentionDays: 100})
	_, _, err := e.svc.PutSetting(repotest.Ctx(repotest.TenantB), "on", 30, "bob", false)
	require.NoError(t, err)
	modes, err := mirror.Modes()
	require.NoError(t, err)
	assert.Equal(t, map[tenant.ID]recordings.Mode{repotest.TenantA: recordings.Required, repotest.TenantB: recordings.On}, modes)
	st, err := e.svc.Setting(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, recordings.Required, st.Mode)
}
