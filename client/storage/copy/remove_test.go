package copy

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/client/storage/copy/source"
	"github.com/pohcee/procy-server/share/storage"
)

// hookFS calls afterStat and afterRename (when set) after the device folder's Stat and Rename.
type hookFS struct {
	source.FS
	mu          sync.Mutex
	afterStat   func(name string)
	afterRename func(from, to string)
}

func (h *hookFS) Stat(ctx context.Context, name string) (source.Entry, error) {
	st, err := h.FS.Stat(ctx, name)
	h.mu.Lock()
	f := h.afterStat
	h.mu.Unlock()
	if f != nil {
		f(name)
	}
	return st, err
}

func (h *hookFS) Rename(ctx context.Context, from, to string) error {
	err := h.FS.Rename(ctx, from, to)
	h.mu.Lock()
	f := h.afterRename
	h.mu.Unlock()
	if err == nil && f != nil {
		f(from, to)
	}
	return err
}

func (h *hookFS) set(afterStat func(string), afterRename func(string, string)) {
	h.mu.Lock()
	h.afterStat, h.afterRename = afterStat, afterRename
	h.mu.Unlock()
}

// hooked makes the env's device folder a hookFS.
func (v *env) hooked() *hookFS {
	v.t.Helper()
	h := &hookFS{}
	local := v.cfg.Source
	v.cfg.Source = func(ctx context.Context, create bool) (source.FS, error) {
		f, err := local(ctx, create)
		if err != nil {
			return nil, err
		}
		h.FS = f
		return h, nil
	}
	require.NoError(v.t, v.e.Update(v.cfg))
	return h
}

// onDelete arms f for the delete of p on the device: v.armed runs it at its first call after that.
func (v *env) onDelete(p string, f func()) {
	var mu sync.Mutex
	armed := false
	v.e.beforeAction = func(a action) {
		if a.Op == opDeleteLocal && a.Path == p {
			mu.Lock()
			armed = true
			mu.Unlock()
		}
	}
	v.armed = func() bool {
		mu.Lock()
		defer mu.Unlock()
		if !armed {
			return false
		}
		armed = false
		f()
		return true
	}
}

// A file changed between the check and the removal is left alone, and the next run compares it again.
func TestDeleteOnDeviceChangedAtTheLastMoment(t *testing.T) {
	for _, mode := range []storage.Copy{
		{Direction: storage.Download, Deletions: storage.DeletionsMirror},
		{Direction: storage.BothWays},
	} {
		t.Run(mode.Direction, func(t *testing.T) {
			v := newEnv(t, mode)
			h := v.hooked()
			v.put("a", "bucket")
			v.put("b", "bucket")
			v.put("keep", "k") // a source with files left: no safety hold
			v.mustRun()
			v.del("a")
			v.del("b")
			v.onDelete("a", func() { v.write("a", "device, meanwhile") })
			h.set(func(name string) {
				if name == "a" {
					v.armed() // right after the check that the file is as planned
				}
			}, nil)
			v.mustRun()
			h.set(nil, nil)
			v.e.beforeAction = nil
			assert.Equal(t, map[string]string{"a": "device, meanwhile", "keep": "k"}, v.local(), "b deleted, a kept, no temporary file")
			assert.Empty(t, v.e.Status().Errors)

			v.mustRun()
			if mode.Direction == storage.BothWays {
				// changed on the device, deleted in the bucket: uploaded
				assert.Equal(t, map[string]string{"a": "device, meanwhile", "keep": "k"}, v.remote())
				assert.Equal(t, map[string]string{"a": "device, meanwhile", "keep": "k"}, v.local())
			} else {
				// Mirror: the bucket no longer has it, so the next run deletes it, as one that sees it changed would
				assert.Equal(t, map[string]string{"keep": "k"}, v.local())
			}
		})
	}
}

// A file made at the name while the planned one is being deleted is kept; the planned one goes.
func TestDeleteOnDeviceNewFileAtTheName(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.Download, Deletions: storage.DeletionsMirror})
	h := v.hooked()
	v.put("d/a.txt", "bucket")
	v.put("keep", "k")
	v.mustRun()
	v.del("d/a.txt")
	v.onDelete("d/a.txt", func() { v.write("d/a.txt", "new, meanwhile") })
	h.set(nil, func(from, _ string) {
		if from == "d/a.txt" {
			v.armed()
		}
	})
	v.mustRun()
	h.set(nil, nil)
	assert.Equal(t, map[string]string{"d/": "", "d/a.txt": "new, meanwhile", "keep": "k"}, v.local())
	assert.Empty(t, v.e.Status().Errors)
}

// A file changed while it was being deleted, with a new one made at its name too: both are kept.
func TestDeleteOnDeviceChangedAndNewFileAtTheName(t *testing.T) {
	v := newEnv(t, storage.Copy{Direction: storage.Download, Deletions: storage.DeletionsMirror})
	h := v.hooked()
	v.put("d/a.txt", "bucket")
	v.put("keep", "k")
	v.mustRun()
	v.del("d/a.txt")
	v.onDelete("d/a.txt", func() {})
	h.set(nil, func(from, to string) {
		if from == "d/a.txt" && v.armed() {
			// a program still writing to the file it had open, and another one saving a new file at the name
			full := filepath.Join(v.dir, filepath.FromSlash(to))
			require.NoError(t, os.WriteFile(full, []byte("changed, meanwhile"), 0o600))
			mt := time.Now()
			require.NoError(t, os.Chtimes(full, mt, mt))
			v.write("d/a.txt", "new, meanwhile")
		}
	})
	v.mustRun()
	h.set(nil, nil)
	assert.Equal(t, map[string]string{"d/": "", "d/a.txt": "new, meanwhile",
		"d/a (kept, changed while deleting).txt": "changed, meanwhile", "keep": "k"}, v.local())
	assert.Empty(t, v.e.Status().Errors)
}

// An object replaced between the listing and the delete isn't deleted: the delete is for the listed generation.
func TestDeleteInBucketChangedMeanwhile(t *testing.T) {
	v := newEnv(t, storage.Copy{Deletions: storage.DeletionsMirror})
	v.write("a", "device")
	v.write("b", "device")
	v.write("keep", "k")
	v.mustRun()
	v.remove("a")
	v.remove("b")
	v.e.beforeAction = func(a action) {
		if a.Op == opDeleteRemote && a.Path == "a" {
			v.put("a", "bucket, meanwhile")
		}
	}
	v.mustRun()
	v.e.beforeAction = nil
	assert.Equal(t, map[string]string{"a": "bucket, meanwhile", "keep": "k"}, v.remote())
	assert.Empty(t, v.e.Status().Errors)
}

func TestTaggedName(t *testing.T) {
	assert.Equal(t, "d/a (kept, changed while deleting).txt", taggedName("d/a.txt", "kept, changed while deleting", 1))
	assert.Equal(t, "a (x, 2)", taggedName("a", "x", 2))
}
