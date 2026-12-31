package direct

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DefaultDir is where procy-direct keeps its files. Ordinary users can't write there, unlike in ProgramData.
const DefaultDir = `C:\Program Files\procy-direct`

func createPrivate(name, group string) (*os.File, error) {
	// nothing inherited; all for SYSTEM, administrators and the owner
	sddl := "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;OW)"
	if group != "" {
		sid, _, _, err := windows.LookupSID("", group)
		if err != nil {
			return nil, &os.PathError{Op: "look up", Path: group, Err: err}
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
