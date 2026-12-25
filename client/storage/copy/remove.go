package copy

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"

	"github.com/pohcee/procy-server/client/storage/copy/source"
)

// removeAsPlanned deletes the device item p only if it is still what the plan saw (planned reports that). A check
// followed by a removal would leave a moment in which a program could change or replace the item and have it deleted.
// So the item is first renamed to a hidden temporary name in its folder, which nobody else writes by name, then checked
// there, and removed only if it is still the planned one. Otherwise it gets its name back and errChanged is returned:
// the next run compares it again. A file made at the name meanwhile is never touched.
func removeAsPlanned(ctx context.Context, fsys source.FS, p string, planned func(source.Entry) bool) error {
	st, err := fsys.Stat(ctx, p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errChanged
	case err != nil:
		return err
	case !planned(st):
		return errChanged
	}
	tmp, err := freeTempName(ctx, fsys, p)
	if err != nil {
		return err
	}
	if err := fsys.Rename(ctx, p, tmp); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return errChanged
		}
		return err
	}
	st, err = fsys.Stat(ctx, tmp)
	if err == nil && planned(st) {
		if err = fsys.Remove(ctx, tmp); err == nil || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		// Not removed (open in another program, a folder that isn't empty...): it gets its name back.
		if rerr := restoreName(ctx, fsys, tmp, p); rerr != nil {
			return errors.Join(err, rerr)
		}
		return err
	}
	if err != nil && errors.Is(err, fs.ErrNotExist) {
		return errChanged // moved away meanwhile
	}
	if rerr := restoreName(ctx, fsys, tmp, p); rerr != nil {
		return rerr
	}
	if err != nil {
		return err
	}
	return errChanged
}

// freeTempName returns an unused temporary name in p's folder.
func freeTempName(ctx context.Context, fsys source.FS, p string) (string, error) {
	dir := path.Dir(p)
	if dir == "." {
		dir = ""
	}
	for range 10 {
		var b [8]byte
		_, _ = rand.Read(b[:])
		name := source.Join(dir, source.TempPrefix+hex.EncodeToString(b[:])+source.TempSuffix)
		if _, err := fsys.Stat(ctx, name); errors.Is(err, fs.ErrNotExist) {
			return name, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", errors.New("no free temporary name")
}

// restoreName renames tmp back to p. If something was made at p meanwhile, it is kept, and the item goes to
// "name (kept, changed while deleting).ext" (", 2" and up when taken) next to it instead: Rename would replace it.
func restoreName(ctx context.Context, fsys source.FS, tmp, p string) error {
	to := p
	for i := 1; ; i++ {
		_, err := fsys.Stat(ctx, to)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return err
		}
		if i > 20 {
			return fmt.Errorf("no free name to put back %s, which changed while it was deleted; it is %s", p, tmp)
		}
		to = taggedName(p, "kept, changed while deleting", i)
	}
	if err := fsys.Rename(ctx, tmp, to); err != nil {
		return fmt.Errorf("put back %s, which changed while it was deleted: %w", p, err)
	}
	return nil
}
