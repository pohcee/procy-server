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
	at := time.Date(2026, 12, 23, 10, 0, 0, 123e6, time.UTC)
	want := map[tenant.ID]recordings.ModeCopy{"a": {Mode: recordings.Required, ChangedAt: at}, "b": {Mode: recordings.On},
		"c": {Mode: recordings.Off, ChangedAt: at}}
	require.NoError(t, m.SetModes(want))
	modes, err = m.Modes()
	require.NoError(t, err)
	assert.Equal(t, want, modes, "with the times, off included")
	left, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".recording-modes-*"))
	require.NoError(t, err)
	assert.Empty(t, left, "no temporary file is left")

	require.NoError(t, os.WriteFile(path, []byte("{not json"), 0o600))
	_, err = recordings.NewFileMirror(path, true).Modes()
	assert.Error(t, err, "damaged: unknown, even where a missing file would be off")
	require.NoError(t, os.WriteFile(path, []byte(`{"modes":{"a":{"mode":"sometimes"}}}`), 0o600))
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
	assert.Equal(t, map[tenant.ID]recordings.Mode{repotest.TenantA: recordings.Required, repotest.TenantB: recordings.On},
		copiedModes(t, mirror), "each change is copied")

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
	assert.Len(t, copiedModes(t, mirror), 2)

	require.NoError(t, os.WriteFile(path, []byte("garbage"), 0o600))
	for _, ctx := range []context.Context{a, b, c} {
		mode, err := svc.Check(ctx)
		assert.Equal(t, recordings.Required, mode)
		require.ErrorAs(t, err, &unavailable, "the copy can't be read: every organization is refused")
	}
}

func copiedModes(t *testing.T, m recordings.ModeMirror) map[tenant.ID]recordings.Mode {
	t.Helper()
	copies, err := m.Modes()
	require.NoError(t, err)
	modes := map[tenant.ID]recordings.Mode{}
	for id, c := range copies {
		modes[id] = c.Mode
	}
	return modes
}

type restoredMode struct {
	tid      tenant.ID
	from, to recordings.Mode
}

// When the store and the copy disagree (recordings.db moved away, or restored from an older backup), the newer wins in
// either direction; on a tie or without a time, the stricter. Each mode given back is told.
func TestStoreAndCopyAgree(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	older, newer := t0, t0.Add(time.Hour)
	for _, c := range []struct {
		name      string
		store     *recordings.Setting // nil: none
		copy      *recordings.ModeCopy
		want      recordings.Mode
		restored  bool
		retention int
	}{
		{name: "moved away", copy: &recordings.ModeCopy{Mode: recordings.Required, ChangedAt: newer}, want: recordings.Required,
			restored: true, retention: 30},
		{name: "older backup that was off", store: &recordings.Setting{Mode: recordings.Off, RetentionDays: 7, UpdatedAt: older},
			copy: &recordings.ModeCopy{Mode: recordings.Required, ChangedAt: newer}, want: recordings.Required, restored: true, retention: 7},
		{name: "older backup that was on", store: &recordings.Setting{Mode: recordings.On, RetentionDays: 7, UpdatedAt: older},
			copy: &recordings.ModeCopy{Mode: recordings.Required, ChangedAt: newer}, want: recordings.Required, restored: true, retention: 7},
		{name: "turned off after the backup", store: &recordings.Setting{Mode: recordings.Required, RetentionDays: 7, UpdatedAt: older},
			copy: &recordings.ModeCopy{Mode: recordings.Off, ChangedAt: newer}, want: recordings.Off, restored: true, retention: 7},
		{name: "store newer: the copy is stale", store: &recordings.Setting{Mode: recordings.Off, RetentionDays: 7, UpdatedAt: newer},
			copy: &recordings.ModeCopy{Mode: recordings.Required, ChangedAt: older}, want: recordings.Off, retention: 7},
		{name: "tie: the stricter", store: &recordings.Setting{Mode: recordings.On, RetentionDays: 7, UpdatedAt: older},
			copy: &recordings.ModeCopy{Mode: recordings.Required, ChangedAt: older}, want: recordings.Required, restored: true, retention: 7},
		{name: "tie, the store stricter", store: &recordings.Setting{Mode: recordings.Required, RetentionDays: 7, UpdatedAt: older},
			copy: &recordings.ModeCopy{Mode: recordings.Off, ChangedAt: older}, want: recordings.Required, retention: 7},
		{name: "no time: the stricter", store: &recordings.Setting{Mode: recordings.Off, RetentionDays: 7, UpdatedAt: newer},
			copy: &recordings.ModeCopy{Mode: recordings.Required}, want: recordings.Required, restored: true, retention: 7},
		{name: "same mode", store: &recordings.Setting{Mode: recordings.Required, RetentionDays: 7, UpdatedAt: older},
			copy: &recordings.ModeCopy{Mode: recordings.Required, ChangedAt: newer}, want: recordings.Required, retention: 7},
		{name: "only in the store", store: &recordings.Setting{Mode: recordings.Required, RetentionDays: 7, UpdatedAt: older},
			want: recordings.Required, retention: 7},
		{name: "off in the copy, nothing in the store", copy: &recordings.ModeCopy{Mode: recordings.Off, ChangedAt: newer},
			want: recordings.Off, retention: 30},
	} {
		t.Run(c.name, func(t *testing.T) {
			mirror := recordings.NewFileMirror(filepath.Join(t.TempDir(), "recording-modes.json"), false)
			if c.copy != nil {
				require.NoError(t, mirror.SetModes(map[tenant.ID]recordings.ModeCopy{repotest.TenantA: *c.copy}))
			}
			var told []restoredMode
			e := newEnv(t, recordings.Options{Mirror: mirror, DefaultRetentionDays: 30, MaxRetentionDays: 100,
				Restored: func(ctx context.Context, from, to recordings.Mode) {
					tid, _ := tenant.FromContext(ctx)
					told = append(told, restoredMode{tid, from, to})
				}})
			if c.store != nil {
				require.NoError(t, e.store.PutSetting(e.ctx, *c.store))
			}
			require.NoError(t, e.svc.SyncMirror(context.Background()))
			st, err := e.svc.Setting(e.ctx)
			require.NoError(t, err)
			assert.Equal(t, c.want, st.Mode)
			assert.Equal(t, c.retention, st.RetentionDays)
			if c.restored {
				from := recordings.Mode("")
				if c.store != nil {
					from = c.store.Mode
				}
				assert.Equal(t, []restoredMode{{repotest.TenantA, from, c.want}}, told)
				assert.Equal(t, "_system", st.UpdatedBy)
			} else {
				assert.Empty(t, told)
			}
			copies, err := mirror.Modes()
			require.NoError(t, err)
			if c.store != nil || c.restored {
				assert.Equal(t, c.want, copies[repotest.TenantA].Mode, "the copy agrees")
				assert.True(t, copies[repotest.TenantA].ChangedAt.Equal(st.UpdatedAt), "with the store's time")
			}
			// a second round changes nothing
			told = nil
			require.NoError(t, e.svc.SyncMirror(context.Background()))
			assert.Empty(t, told)
		})
	}
}

// A clock that went back can't make an older backup win: a change is never older than the setting it replaces.
func TestClockThatWentBack(t *testing.T) {
	mirror := recordings.NewFileMirror(filepath.Join(t.TempDir(), "recording-modes.json"), false)
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	e := newEnv(t, recordings.Options{Mirror: mirror, Now: func() time.Time { return now }})
	_, _, err := e.svc.PutSetting(e.ctx, "off", 30, "alice", false)
	require.NoError(t, err)
	backup, _, err := e.store.Setting(e.ctx) // off, chosen at the 10th
	require.NoError(t, err)

	now = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) // the clock went back
	_, _, err = e.svc.PutSetting(e.ctx, "required", 30, "alice", false)
	require.NoError(t, err)
	st, err := e.svc.Setting(e.ctx)
	require.NoError(t, err)
	assert.True(t, st.UpdatedAt.After(backup.UpdatedAt), "%v", st.UpdatedAt)

	require.NoError(t, e.store.PutSetting(e.ctx, backup)) // the backup comes back
	require.NoError(t, e.svc.SyncMirror(context.Background()))
	st, err = e.svc.Setting(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, recordings.Required, st.Mode)
}

// A change on a new recordings.db, before the first sweep, doesn't lose the modes of the others.
func TestChangeOnANewDatabaseKeepsTheOthers(t *testing.T) {
	mirror := recordings.NewFileMirror(filepath.Join(t.TempDir(), "recording-modes.json"), false)
	require.NoError(t, mirror.SetModes(map[tenant.ID]recordings.ModeCopy{repotest.TenantA: {Mode: recordings.Required,
		ChangedAt: time.Now().Add(-time.Hour)}}))
	e := newEnv(t, recordings.Options{Mirror: mirror, DefaultRetentionDays: 30, MaxRetentionDays: 100})
	_, _, err := e.svc.PutSetting(repotest.Ctx(repotest.TenantB), "on", 30, "bob", false)
	require.NoError(t, err)
	assert.Equal(t, map[tenant.ID]recordings.Mode{repotest.TenantA: recordings.Required, repotest.TenantB: recordings.On},
		copiedModes(t, mirror))
	st, err := e.svc.Setting(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, recordings.Required, st.Mode)
}

// A copy that can't be written is a problem the settings show, tried again soon.
func TestCopyThatCantBeWritten(t *testing.T) {
	dir := t.TempDir()
	mirror := recordings.NewFileMirror(filepath.Join(dir, "sub", "recording-modes.json"), false)
	e := newEnv(t, recordings.Options{Mirror: mirror})
	_, _, err := e.svc.PutSetting(e.ctx, "required", 30, "alice", false)
	require.NoError(t, err, "the setting is saved")
	assert.Error(t, e.svc.MirrorProblem())
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o700))
	require.NoError(t, e.svc.SyncMirror(context.Background()))
	assert.NoError(t, e.svc.MirrorProblem())
	assert.Equal(t, map[tenant.ID]recordings.Mode{repotest.TenantA: recordings.Required}, copiedModes(t, mirror))
}

// The ender of unrecorded terminals reads the setting of an organization that doesn't require recording at most once
// a minute; one that requires it every time.
func TestEndUnrecordedBeforeIsCached(t *testing.T) {
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	e := newEnv(t, recordings.Options{Now: func() time.Time { return now }})
	_, _, err := e.svc.PutSetting(e.ctx, "on", 30, "alice", false)
	require.NoError(t, err)
	before, err := e.svc.EndUnrecordedBefore(e.ctx)
	require.NoError(t, err)
	assert.True(t, before.IsZero())
	reads := e.store.settingReads()
	for i := 0; i < 5; i++ {
		_, err = e.svc.EndUnrecordedBefore(e.ctx)
		require.NoError(t, err)
	}
	assert.Equal(t, reads, e.store.settingReads(), "cached")
	now = now.Add(recordings.ModeCacheFor)
	_, err = e.svc.EndUnrecordedBefore(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, reads+1, e.store.settingReads(), "read again after a minute")

	_, _, err = e.svc.PutSetting(e.ctx, "required", 30, "alice", false)
	require.NoError(t, err)
	at, err := e.svc.EndUnrecorded(e.ctx)
	require.NoError(t, err)
	before, err = e.svc.EndUnrecordedBefore(e.ctx)
	require.NoError(t, err)
	assert.True(t, before.Equal(at), "a change on this server is seen at once")
	reads = e.store.settingReads()
	_, err = e.svc.EndUnrecordedBefore(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, reads+1, e.store.settingReads(), "required: read every time")
}

// Desktops that aren't recorded are ended apart from terminals, only where desktops are required to be recorded.
func TestEndUnrecordedDesktops(t *testing.T) {
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	e := newEnv(t, recordings.Options{Now: func() time.Time { return now }})
	on, required := "on", "required"
	_, _, err := e.svc.PutSettings(e.ctx, recordings.SettingChange{Mode: "required", RetentionDays: 30, DesktopMode: &on, By: "alice"})
	require.NoError(t, err)
	_, err = e.svc.EndUnrecordedDesktops(e.ctx)
	assert.ErrorContains(t, err, "doesn't require remote desktops to be recorded")
	before, err := e.svc.EndUnrecordedDesktopsBefore(e.ctx)
	require.NoError(t, err)
	assert.True(t, before.IsZero())

	_, _, err = e.svc.PutSettings(e.ctx, recordings.SettingChange{Mode: "on", RetentionDays: 30, DesktopMode: &required, By: "alice"})
	require.NoError(t, err)
	_, err = e.svc.EndUnrecorded(e.ctx)
	assert.Error(t, err, "terminals aren't required")
	at, err := e.svc.EndUnrecordedDesktops(e.ctx)
	require.NoError(t, err)
	assert.True(t, at.Equal(now))
	// a standalone server ends them at once and keeps no time (Postgres keeps it for the other servers)
	terminals, err := e.svc.EndUnrecordedBefore(e.ctx)
	require.NoError(t, err)
	assert.True(t, terminals.IsZero(), "terminals aren't ended")
}
