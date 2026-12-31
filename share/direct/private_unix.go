//go:build !windows

package direct

import (
	"os"
	"os/user"
	"strconv"
)

// DefaultDir is where procy-direct keeps its files.
const DefaultDir = "/var/lib/procy-direct"

func createPrivate(name, group string) (*os.File, error) {
	gid := -1
	if group != "" {
		g, err := user.LookupGroup(group)
		if err != nil {
			return nil, err
		}
		if gid, err = strconv.Atoi(g.Gid); err != nil {
			return nil, err
		}
	}
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil || gid < 0 {
		return f, err
	}
	if err = f.Chown(-1, gid); err == nil {
		err = f.Chmod(0o640)
	}
	if err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return nil, err
	}
	return f, nil
}
