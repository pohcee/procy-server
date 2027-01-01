package direct

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DefaultDir is where procy-direct keeps its files. Ordinary users can't write there, unlike in ProgramData.
const DefaultDir = `C:\Program Files\procy-direct`

// broad are well-known groups that every account, or every one of a kind, is in.
var broad = []string{
	"S-1-0-0", "S-1-1-0", "S-1-2-0", "S-1-2-1", "S-1-5-2", "S-1-5-3", "S-1-5-4", "S-1-5-6", "S-1-5-7", "S-1-5-11", "S-1-5-13",
	"S-1-5-14", "S-1-5-15", "S-1-5-32-545", "S-1-5-32-546", "S-1-5-32-547", "S-1-5-32-555", "S-1-5-80-0", "S-1-5-113", "S-1-5-1000",
	"S-1-15-2-1", "S-1-15-2-2",
}

// narrow refuses broad groups, also a domain's: all its users, guests and computers.
func narrow(sid string) error {
	for _, b := range broad {
		if sid == b {
			return ErrBroadGroup
		}
	}
	if strings.HasPrefix(sid, "S-1-5-21-") {
		for _, rid := range []string{"-513", "-514", "-515"} {
			if strings.HasSuffix(sid, rid) {
				return ErrBroadGroup
			}
		}
	}
	return nil
}

// own are SYSTEM, administrators and the owner, who have every right anyway, and Windows' own installer.
func own(sid string) bool {
	switch sid {
	case "S-1-5-18", "S-1-5-32-544", "S-1-3-0", "S-1-3-1", "S-1-3-4", "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464":
		return true
	}
	return false
}

// allowed calls f with every right that the folder gives on itself.
func allowed(dir string, f func(sid string, mask windows.ACCESS_MASK, inherited bool)) error {
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if acl == nil { // everybody may do everything
		f("S-1-1-0", windows.GENERIC_ALL, false)
		return nil
	}
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return err
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			continue
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart)) // #nosec G103 -- where an ACE has it
		f(sid.String(), ace.Mask, ace.Header.AceFlags&windows.INHERITED_ACE != 0)
	}
	return nil
}

const (
	readData = 0x1
	// writing: add files or folders, delete children, delete, change rights or owner, all, write
	writeAny = 0x2 | 0x4 | 0x40 | 0x10000 | 0x40000 | 0x80000 | windows.GENERIC_ALL | windows.GENERIC_WRITE
)

func createPrivate(name, group string) (*os.File, error) {
	// nothing inherited; all for SYSTEM, administrators and the owner
	sddl := "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;OW)"
	switch group {
	case noGroup:
	case "":
		// those whom somebody let read the folder itself, by name
		err := allowed(filepath.Dir(name), func(sid string, mask windows.ACCESS_MASK, inherited bool) {
			if !inherited && mask&(readData|windows.GENERIC_READ|windows.GENERIC_ALL) != 0 && !own(sid) && narrow(sid) == nil {
				sddl += "(A;;FR;;;" + sid + ")"
			}
		})
		if err != nil {
			return nil, &os.PathError{Op: "read the rights of", Path: filepath.Dir(name), Err: err}
		}
	default:
		sid, _, _, err := windows.LookupSID("", group)
		if err != nil {
			return nil, &os.PathError{Op: "look up", Path: group, Err: err}
		}
		if err = narrow(sid.String()); err != nil {
			return nil, fmt.Errorf("%s: %w", group, err)
		}
		sddl += "(A;;FR;;;" + sid.String() + ")"
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, err
	}
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE, 0, sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "create", Path: name, Err: err}
	}
	return os.NewFile(uintptr(h), name), nil
}

// checkDir refuses a folder that ordinary accounts can change.
func checkDir(path string, _ fs.FileInfo) error {
	var who string
	err := allowed(path, func(sid string, mask windows.ACCESS_MASK, _ bool) {
		if mask&writeAny != 0 && !own(sid) {
			who = sid
		}
	})
	if err != nil {
		return fmt.Errorf("the rights of %s can't be read: %w", path, err)
	}
	if who != "" {
		return fmt.Errorf("%s can be changed by %s: only administrators may", path, who)
	}
	return nil
}

// sharedWith says no: to write the file again is as quick as to compare who may read it.
func sharedWith(string, string) bool { return false }
