package chserver

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/remotedesktop"
)

func desktopStoreListener(t *testing.T, r chconfig.RecordingsConfig, guacd bool) *APIListener {
	al := &APIListener{apiServices: &apiServices{config: &chconfig.Config{Recordings: r}}, Logger: testLog}
	if guacd {
		al.guacd = remotedesktop.New(remotedesktop.Config{Address: "127.0.0.1:1"})
		t.Cleanup(al.guacd.Close)
	}
	return al
}

func checkedProblem(t *testing.T, d *desktopStore) error {
	var problem error
	require.Eventually(t, func() bool {
		var done bool
		problem, done = d.Problem()
		return done
	}, 30*time.Second, 10*time.Millisecond)
	return problem
}

func TestDesktopStoreCheckedAtStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := filepath.Join(t.TempDir(), "desktop")
	al := desktopStoreListener(t, chconfig.RecordingsConfig{DesktopStore: "directory", DesktopDirectory: dir}, true)
	al.initDesktopStore(ctx)
	require.NotNil(t, al.desktopStore)
	assert.NoError(t, checkedProblem(t, al.desktopStore))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries, "the check leaves nothing")
}

func TestDesktopStoreThatCantBeWritten(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix modes that bind the user")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := filepath.Join(t.TempDir(), "desktop")
	require.NoError(t, os.Mkdir(dir, 0o500))
	al := desktopStoreListener(t, chconfig.RecordingsConfig{DesktopStore: "directory", DesktopDirectory: dir}, true)
	al.initDesktopStore(ctx)
	assert.ErrorContains(t, checkedProblem(t, al.desktopStore), "can't write to the store")
}

func TestNoDesktopStore(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "desktop")
	// no remote desktops here
	al := desktopStoreListener(t, chconfig.RecordingsConfig{DesktopStore: "directory", DesktopDirectory: dir}, false)
	al.initDesktopStore(ctx)
	assert.Nil(t, al.desktopStore)
	assert.NoDirExists(t, dir)
	al = desktopStoreListener(t, chconfig.RecordingsConfig{DesktopStore: "none"}, true)
	al.initDesktopStore(ctx)
	assert.Nil(t, al.desktopStore)
}
