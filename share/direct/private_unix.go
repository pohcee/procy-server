//go:build !windows

package direct

import (
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
)

// DefaultDir is where procy-direct keeps its files.
const DefaultDir = "/var/lib/procy-direct"

// broad are groups that accounts are in without anybody meaning this one: every ordinary user of some systems.
var broad = []string{"users", "nogroup", "nobody", "everyone", "staff", "guest", "guests", "domain users"}

func narrow(g *user.Group) error {
	if slices.Contains(broad, g.Name) || g.Gid == "65534" || g.Gid == "65533" {
		return fmt.Errorf("%s: %w", g.Name, ErrBroadGroup)
	}
	return nil
}

// groupFor is the ID of the group that may read a file in dir: the named one, or that of dir itself; -1: none.
func groupFor(dir, group string) (int, error) {
	if group != "" {
		g, err := user.LookupGroup(group)
		if err != nil {
			return -1, err
		}
		if err = narrow(g); err != nil {
			return -1, err
		}
		return strconv.Atoi(g.Gid)
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return -1, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || int(st.Gid) == os.Getegid() {
		return -1, nil
	}
	g, err := user.LookupGroupId(strconv.Itoa(int(st.Gid)))
	if err != nil || narrow(g) != nil {
		return -1, nil // nobody named it: the file stays private
	}
	return int(st.Gid), nil
}

// sharedWith says whether the file's group is the one that createPrivate would give it.
func sharedWith(name, group string) bool {
	gid, err := groupFor(filepath.Dir(name), group)
	if err != nil {
		return true // writing it would fail too
	}
	fi, err := os.Stat(name)
	if err != nil {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || gid < 0 {
		return !ok || fi.Mode().Perm()&0o040 == 0
	}
	return int(st.Gid) == gid && fi.Mode().Perm()&0o040 != 0
}

func createPrivate(name, group string) (*os.File, error) {
	gid := -1
	if group != noGroup {
		var err error
		if gid, err = groupFor(filepath.Dir(name), group); err != nil {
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

// checkDir refuses a folder that anybody but this user and root can change.
func checkDir(path string, fi fs.FileInfo) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	if int(st.Uid) != os.Geteuid() && st.Uid != 0 {
		return fmt.Errorf("%s belongs to another user: make this program's user or root its owner", path)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%s can be changed by other users: take their right to write away", path)
	}
	return nil
}
