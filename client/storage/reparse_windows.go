//go:build windows

package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// noMountPoints refuses a path with a junction or another mount point in its existing part: since Go 1.23
// filepath.EvalSymlinks doesn't follow them, so resolve couldn't tell where they lead. Symbolic links are resolved.
func noMountPoints(p string) error {
	p = filepath.Clean(p)
	for cur := p; ; {
		fi, err := os.Lstat(cur)
		if err == nil && fi.Mode()&fs.ModeIrregular != 0 {
			return fmt.Errorf("%s is a junction or mount point: give the folder it leads to", cur)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s can't be checked: %v", cur, err)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return nil
		}
		cur = parent
	}
}
